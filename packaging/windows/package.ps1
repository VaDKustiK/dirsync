param(
    [string]$MakeNSIS = "${env:ProgramFiles(x86)}\NSIS\makensis.exe",
    [string]$TestKey = '',
    [string]$TestDirectory = ''
)
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path (Join-Path $PSScriptRoot '..\..')).Path
$version = & node (Join-Path $repo 'packaging\version.mjs')
if ($LASTEXITCODE -ne 0) { throw 'Could not read the package version.' }
New-Item -ItemType Directory -Force (Join-Path $repo 'dist') | Out-Null
$defines = @("/DREPO=$repo", "/DVERSION=$version")
if ($TestKey -and $TestDirectory) {
    if ($TestKey -notmatch '^DirSyncSmoke-[0-9a-f]{32}$') { throw 'Invalid smoke-test key.' }
    $dir = [IO.Path]::GetFullPath($TestDirectory)
    $prefix = (Join-Path $repo 'dist') + [IO.Path]::DirectorySeparatorChar
    if (!$dir.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase)) { throw 'Smoke location must be under dist.' }
    $defines += @("/DAPP_KEY=$TestKey", "/DAPP_DIR=$dir", "/DOUTPUT_SUFFIX=-smoke")
} elseif ($TestKey -or $TestDirectory) {
    throw 'Supply both smoke-test parameters.'
}
& $MakeNSIS @defines (Join-Path $PSScriptRoot 'DirSync.nsi')
if ($LASTEXITCODE -ne 0) { throw 'NSIS packaging failed.' }
