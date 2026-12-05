param([Parameter(Mandatory)][string]$MakeNSIS)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$version = & node (Join-Path $repo 'packaging\version.mjs')
if ($LASTEXITCODE -ne 0) { throw 'Could not read version.' }
$key = 'DirSyncSmoke-' + [Guid]::NewGuid().ToString('N')
$fixture = Join-Path $repo "dist\$key"
$install = Join-Path $fixture 'installation'
$profile = Join-Path $fixture 'profile'
$registry = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$key"
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) "$key.lnk"
New-Item -ItemType Directory -Force $fixture, $profile | Out-Null
Set-Content (Join-Path $profile 'directory-pairs.json') 'profile sentinel'
& (Join-Path $PSScriptRoot 'package.ps1') -MakeNSIS $MakeNSIS -TestKey $key -TestDirectory $install
$setup = Join-Path $fixture 'setup.exe'
Move-Item (Join-Path $repo "dist\DirSync_${version}_windows_x64_setup-smoke.exe") $setup

function Install-TestPackage {
    $p = Start-Process -FilePath $setup -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
    if ($p.ExitCode -ne 0) { throw "Test install failed with exit code $($p.ExitCode)." }
}

function Wait-TestBinaryUnlocked([string]$Path, [switch]$Replace) {
    if (!(Test-Path -LiteralPath $Path)) { return }
    for ($attempt = 0; $attempt -lt 30; $attempt++) {
        try {
            $file = [IO.File]::Open($Path, [IO.FileMode]::Open, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)
            try {
                if ($Replace) {
                    $fixture = [Text.Encoding]::ASCII.GetBytes('older-version binary surrogate')
                    $file.SetLength(0)
                    $file.Write($fixture, 0, $fixture.Length)
                }
            } finally {
                $file.Dispose()
            }
            return
        } catch {
            $cause = $_.Exception.GetBaseException()
            if ($cause -isnot [IO.IOException] -or ($cause.HResult -band 0xffff) -notin 32,33 -or $attempt -eq 29) {
                throw
            }
            Start-Sleep -Milliseconds 200
        }
    }
}

$binary = Join-Path $install 'DirSync.exe'
try {
    Install-TestPackage
    $original = (Get-FileHash $binary).Hash
    $notices = (Get-FileHash (Join-Path $install 'third-party-notices.txt')).Hash
    if ($notices -ne (Get-FileHash (Join-Path $repo 'ui\public\third-party-notices.txt')).Hash) {
        throw 'The installed third-party notices do not match the repository copy.'
    }
    if (!(Test-Path $shortcut) -or (Get-ItemPropertyValue $registry 'DisplayVersion') -ne $version) {
        throw 'The installed app is missing its shortcut or registration.'
    }
    $stdout = Join-Path $fixture 'version.txt'
    $p = Start-Process -FilePath $binary -ArgumentList '--version' -WindowStyle Hidden -Wait -PassThru -RedirectStandardOutput $stdout
    if ($p.ExitCode -ne 0 -or (Get-Content $stdout -Raw).Trim() -ne $version) { throw 'Installed binary version check failed.' }
    Wait-TestBinaryUnlocked $binary
    Install-TestPackage
    Set-ItemProperty $registry 'DisplayVersion' '0.0.0'
    Wait-TestBinaryUnlocked $binary -Replace
    Set-Content (Join-Path $install 'user-file.txt') 'unmanaged sentinel'
    Wait-TestBinaryUnlocked $binary
    Install-TestPackage
    if ((Get-FileHash $binary).Hash -ne $original -or (Get-ItemPropertyValue $registry 'DisplayVersion') -ne $version) {
        throw 'The upgrade did not restore the new binary and registered version.'
    }
    if (Test-Path (Join-Path $install 'DirSync.previous.exe')) { throw 'The upgrade left an obsolete binary.' }
} finally {
    $uninstaller = Join-Path $install 'Uninstall.exe'
    if (Test-Path $uninstaller) {
        Wait-TestBinaryUnlocked $binary
        $p = Start-Process -FilePath $uninstaller -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
        if ($p.ExitCode -ne 0) { throw "Test uninstall failed with exit code $($p.ExitCode)." }
    }
}
if ((Test-Path $binary) -or (Test-Path $registry) -or (Test-Path $shortcut)) { throw 'Uninstall left the application registered.' }
if ((Get-Content (Join-Path $install 'user-file.txt') -Raw).Trim() -ne 'unmanaged sentinel' -or
    (Get-Content (Join-Path $profile 'directory-pairs.json') -Raw).Trim() -ne 'profile sentinel') {
    throw 'Uninstall disturbed an unmanaged file.'
}
Write-Output 'Windows install, reinstall, replacement, registration and uninstall passed.'
