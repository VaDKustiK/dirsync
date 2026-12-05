param([Parameter(Mandatory)][string]$MakeNSIS)
$ErrorActionPreference = 'Stop'
foreach ($name in 'WINDOWS_CERTIFICATE', 'WINDOWS_CERTIFICATE_PASSWORD') {
    if (![Environment]::GetEnvironmentVariable($name)) { throw "Missing signing secret $name." }
}
$sdkRoot = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits\10\bin'
$sdk = Get-ChildItem $sdkRoot -Directory | Where-Object { $_.Name -match '^\d+\.\d+\.\d+\.\d+$' -and (Test-Path (Join-Path $_.FullName 'x64\signtool.exe')) } |
    Sort-Object { [version]$_.Name } -Descending | Select-Object -First 1
if (!$sdk) { throw 'SignTool was not found in the Windows SDK.' }
$tool = Join-Path $sdk.FullName 'x64\signtool.exe'
$pfx = Join-Path $env:RUNNER_TEMP ("dirsync-" + [Guid]::NewGuid().ToString('N') + '.pfx')
$certs = @()
try {
    [IO.File]::WriteAllBytes($pfx, [Convert]::FromBase64String($env:WINDOWS_CERTIFICATE))
    $password = ConvertTo-SecureString -String $env:WINDOWS_CERTIFICATE_PASSWORD -AsPlainText -Force
    $certs = @(Import-PfxCertificate -FilePath $pfx -CertStoreLocation Cert:\CurrentUser\My -Password $password)
    $signer = @($certs | Where-Object HasPrivateKey)
    if ($signer.Count -ne 1) { throw 'The PFX must provide exactly one signing identity.' }
    $thumbprint = $signer[0].Thumbprint
    & $tool sign /fd SHA256 /td SHA256 /tr http://timestamp.digicert.com /sha1 $thumbprint bin/dirsync.exe
    if ($LASTEXITCODE -ne 0) { throw 'Signing DirSync.exe failed.' }
    & (Join-Path $PSScriptRoot 'package.ps1') -MakeNSIS $MakeNSIS -SignTool $tool -Thumbprint $thumbprint
    $installers = @(Get-ChildItem dist -Filter '*_setup.exe' -File)
    if ($installers.Count -ne 1) { throw 'Expected one Windows installer.' }
    & $tool sign /fd SHA256 /td SHA256 /tr http://timestamp.digicert.com /sha1 $thumbprint $installers[0].FullName
    if ($LASTEXITCODE -ne 0) { throw 'Signing the installer failed.' }
    foreach ($file in 'bin/dirsync.exe', $installers[0].FullName) {
        & $tool verify /pa /tw $file
        if ($LASTEXITCODE -ne 0) { throw "Signature or timestamp verification failed for $file." }
    }
    $installed = Join-Path $env:LOCALAPPDATA 'Programs\DirSync'
    if (Test-Path -LiteralPath $installed) { throw 'The signed installer smoke test requires a fresh runner.' }
    try {
        $setup = Start-Process -FilePath $installers[0].FullName -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
        if ($setup.ExitCode -ne 0) { throw "Signed installer smoke test failed with exit code $($setup.ExitCode)." }
        foreach ($name in 'DirSync.exe', 'Uninstall.exe') {
            & $tool verify /pa /tw (Join-Path $installed $name)
            if ($LASTEXITCODE -ne 0) { throw "The installed $name did not pass signature verification." }
        }
    } finally {
        $uninstaller = Join-Path $installed 'Uninstall.exe'
        if (Test-Path -LiteralPath $uninstaller) {
            $uninstall = Start-Process -FilePath $uninstaller -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
            if ($uninstall.ExitCode -ne 0) { throw "Signed uninstall smoke test failed with exit code $($uninstall.ExitCode)." }
        }
    }
} finally {
    if (Test-Path -LiteralPath $pfx) { Remove-Item -LiteralPath $pfx -Force }
    foreach ($cert in $certs) {
        if ($cert.HasPrivateKey) { Remove-Item -LiteralPath "Cert:\CurrentUser\My\$($cert.Thumbprint)" }
    }
}
