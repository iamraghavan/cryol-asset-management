#Requires -Version 5.1
param([string]$OutputDirectory = (Join-Path $PSScriptRoot '../../../dist/CryolUpdate-win-x64'))
$ErrorActionPreference = 'Stop'
$compiler = Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319/csc.exe'
if (!(Test-Path -LiteralPath $compiler)) { throw 'Enable .NET Framework 4.8 (included with supported Windows 10/11) to build this launcher.' }
$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Path $output -Force | Out-Null
$exe = Join-Path $output 'CryolUpdate.exe'
$arguments = @('/nologo','/target:exe','/platform:x64','/optimize+',('/out:'+$exe),
    ('/win32manifest:'+(Join-Path $PSScriptRoot 'app.manifest')),
    ('/resource:'+(Join-Path $PSScriptRoot 'Update-Cryol.ps1')+',Update-Cryol.ps1'),
    ('/resource:'+(Join-Path $PSScriptRoot 'Setup-Cryol.ps1')+',Setup-Cryol.ps1'),
    ('/resource:'+(Join-Path $PSScriptRoot 'Start-UpdatedCryol.ps1')+',Start-UpdatedCryol.ps1'),
    (Join-Path $PSScriptRoot 'UpdateLauncher.cs'))
& $compiler @arguments
if ($LASTEXITCODE -ne 0) { throw 'Updater compilation failed.' }
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'UPDATER.md') -Destination (Join-Path $output 'README.md') -Force
(Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash + '  CryolUpdate.exe' | Set-Content -LiteralPath (Join-Path $output 'SHA256SUMS.txt') -Encoding ASCII
Write-Host "Built single-file updater: $exe"
