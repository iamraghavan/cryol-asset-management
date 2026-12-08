#Requires -Version 5.1
param([switch]$SkipBuild,[switch]$IncludeNativeRuntime)
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
Set-Location -LiteralPath $root
$dotnet=Join-Path $root '.cryol-local/dotnet/dotnet.exe'
if (!(Test-Path -LiteralPath $dotnet)) {$dotnet=(Get-Command dotnet.exe).Source}
function Native([string]$File,[string[]]$Arguments) { & $File @Arguments; if ($LASTEXITCODE -ne 0) {throw ('Build failed: '+$File)} }
$version=(Get-Content -Raw -Encoding UTF8 VERSION).Trim()
$artifact=Join-Path $root ('dist/Cryol-'+$version+'-windows-x64')
if (@(Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith(($artifact.TrimEnd('\')+'\'),[StringComparison]::OrdinalIgnoreCase) }).Count) {throw 'Stop processes using this generated release before rebuilding it.'}
if (Test-Path -LiteralPath $artifact) {
    $full=[IO.Path]::GetFullPath($artifact)
    $allowed=[IO.Path]::GetFullPath((Join-Path $root 'dist')).TrimEnd('\')+'\'
    if (!$full.StartsWith($allowed,[StringComparison]::OrdinalIgnoreCase) -or (Get-Item -LiteralPath $full).Attributes -band [IO.FileAttributes]::ReparsePoint) {throw 'Unsafe generated release cleanup path.'}
    Remove-Item -LiteralPath $full -Recurse -Force
}
$payload=Join-Path $artifact 'payload'
foreach ($folder in @($artifact,$payload,(Join-Path $payload 'bin'),(Join-Path $payload 'install'),(Join-Path $payload 'branding'))) {New-Item -ItemType Directory -Path $folder -Force | Out-Null}
if (!$SkipBuild) {
    Native 'corepack.cmd' @('pnpm','install','--frozen-lockfile')
    Native 'corepack.cmd' @('pnpm','build')
    Push-Location apps/server
    try {
        Native 'go.exe' @('build','-trimpath','-ldflags',('-X main.version='+$version),'-o',(Join-Path $payload 'bin/cryol-server.exe'),'./cmd/cryol-server')
        Native 'go.exe' @('build','-trimpath','-o',(Join-Path $payload 'bin/cryol-cli.exe'),'./cmd/cryol-cli')
    } finally {Pop-Location}
    . (Join-Path $root 'installer/windows/server/Setup-Cryol.ps1')
    Build-CryolAgentDownloads $root (Join-Path $payload 'agents')
    Native $dotnet @('publish','installer/windows/wizard/CryolSetupWizard.csproj','-c','Release','-r','win-x64','-p:Platform=x64','-o',(Join-Path $root 'dist/CryolSetupWizard-win-x64'))
    Native $dotnet @('publish','installer/cli/CryolSetup.Cli.csproj','-c','Release','-r','win-x64','--self-contained','true','-o',(Join-Path $root 'dist/CryolSetupEngine-win-x64'))
}
Copy-Item -Path 'apps/web/dist/*' -Destination (New-Item -ItemType Directory -Path (Join-Path $payload 'web') -Force).FullName -Recurse -Force
Copy-Item -Path 'dist/CryolSetupEngine-win-x64/*' -Destination (New-Item -ItemType Directory -Path (Join-Path $payload 'service') -Force).FullName -Recurse -Force
Copy-Item -Path 'installer/platform/*' -Destination (Join-Path $payload 'install') -Recurse -Force
Copy-Item -Path 'installer/windows/wizard/assets/*' -Destination (Join-Path $payload 'branding') -Force
Copy-Item -LiteralPath LICENSES.md -Destination $payload
Copy-Item -LiteralPath deploy -Destination $payload -Recurse -Force
$redistributable=Join-Path $root '.cryol-local/prerequisites/vc_redist.x64.exe'
if(!(Test-Path -LiteralPath $redistributable)){
    New-Item -ItemType Directory -Path (Split-Path $redistributable) -Force | Out-Null
    Invoke-WebRequest -UseBasicParsing -Uri 'https://aka.ms/vc14/vc_redist.x64.exe' -OutFile $redistributable
}
$signature=Get-AuthenticodeSignature -LiteralPath $redistributable
if($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch '(^|,\s*)CN=Microsoft Corporation(,|$)'){throw 'The Windows runtime prerequisite must have a valid Microsoft signature.'}
Copy-Item -LiteralPath $redistributable -Destination (New-Item -ItemType Directory -Path (Join-Path $payload 'prerequisites') -Force).FullName
$components='client,server'
if ($IncludeNativeRuntime) {
    $runtime=New-Item -ItemType Directory -Path (Join-Path $payload 'runtime') -Force
    $pg=Get-ChildItem 'C:/Program Files/PostgreSQL' -Directory | Sort-Object {[int]$_.Name} -Descending | Select-Object -First 1
    if (!$pg) {throw 'A verified PostgreSQL distribution is required for the offline server package.'}
    $pgTarget=New-Item -ItemType Directory -Path (Join-Path $runtime.FullName 'postgres') -Force
    foreach ($folder in @('bin','lib','share')) {Copy-Item -LiteralPath (Join-Path $pg.FullName $folder) -Destination $pgTarget.FullName -Recurse -Force}
    foreach ($notice in @('server_license.txt','commandlinetools_3rd_party_licenses.txt')) {if(Test-Path -LiteralPath (Join-Path $pg.FullName $notice)){Copy-Item -LiteralPath (Join-Path $pg.FullName $notice) -Destination $pgTarget.FullName}}
    $jdk=Get-ChildItem .cryol-local -Directory -Filter 'jdk-*' | Sort-Object Name -Descending | Select-Object -First 1
    $kc=Get-ChildItem .cryol-local -Directory -Filter 'keycloak-*' | Sort-Object Name -Descending | Select-Object -First 1
    if (!$jdk -or !$kc) {throw 'Verified JDK and Keycloak distributions are required for the offline server package.'}
    Copy-Item -LiteralPath $jdk.FullName -Destination (Join-Path $runtime.FullName 'jdk') -Recurse -Force
    $kcTarget=New-Item -ItemType Directory -Path (Join-Path $runtime.FullName 'keycloak') -Force
    foreach ($folder in @('bin','lib','providers')) {Copy-Item -LiteralPath (Join-Path $kc.FullName $folder) -Destination $kcTarget.FullName -Recurse -Force}
    foreach ($notice in @('LICENSE.txt','LICENSE','README.md')) {if(Test-Path -LiteralPath (Join-Path $kc.FullName $notice)){Copy-Item -LiteralPath (Join-Path $kc.FullName $notice) -Destination $kcTarget.FullName}}
    $conf=New-Item -ItemType Directory -Path (Join-Path $kcTarget.FullName 'conf') -Force
    [IO.File]::WriteAllText((Join-Path $conf.FullName 'keycloak.conf'),'# Runtime configuration is supplied by the protected Cryol service environment.')
    Copy-Item -LiteralPath (Join-Path $kc.FullName 'conf/cache-ispn.xml') -Destination $conf.FullName
    Copy-Item -LiteralPath deploy/keycloak/themes -Destination $kcTarget.FullName -Recurse -Force
    $components+=',postgres,keycloak'
}
Native 'node.exe' @('scripts/sign-release.cjs',$payload,'windows-x64',$components)
$onlineZip=Join-Path $root ('dist/CryolRelease-'+$version+'-windows-x64.zip')
if(Test-Path -LiteralPath $onlineZip){Remove-Item -LiteralPath $onlineZip -Force}
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::CreateFromDirectory($payload,$onlineZip,[IO.Compression.CompressionLevel]::Optimal,$false)
$wizard=Join-Path $root 'dist/CryolSetupWizard-win-x64'
if (Test-Path -LiteralPath (Join-Path $wizard 'payload')) {
    $oldPayload=[IO.Path]::GetFullPath((Join-Path $wizard 'payload'))
    if (!$oldPayload.StartsWith(([IO.Path]::GetFullPath((Join-Path $root 'dist')).TrimEnd('\')+'\'),[StringComparison]::OrdinalIgnoreCase) -or (Get-Item -LiteralPath $oldPayload).Attributes -band [IO.FileAttributes]::ReparsePoint) {throw 'Unsafe wizard payload cleanup path.'}
    Remove-Item -LiteralPath $oldPayload -Recurse -Force
}
Copy-Item -LiteralPath $payload -Destination $wizard -Recurse -Force
Copy-Item -Path 'dist/CryolSetupEngine-win-x64/*' -Destination (New-Item -ItemType Directory -Path (Join-Path $wizard 'engine') -Force).FullName -Recurse -Force
Copy-Item -LiteralPath installer/EULA.txt -Destination $wizard -Force
$zip=Join-Path $root ('dist/CryolSetup-'+$version+'-windows-x64.zip')
if (Test-Path -LiteralPath $zip) {Remove-Item -LiteralPath $zip -Force}
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::CreateFromDirectory($wizard,$zip,[IO.Compression.CompressionLevel]::Optimal,$false)
$compiler=Join-Path $env:WINDIR 'Microsoft.NET/Framework64/v4.0.30319/csc.exe'
$exe=Join-Path $root ('dist/CryolSetup-'+$version+'-windows-x64.exe')
Native $compiler @('/nologo','/target:winexe','/platform:x64','/optimize+',('/out:'+$exe),('/win32manifest:'+(Join-Path $root 'installer/windows/wizard/app.manifest')),('/win32icon:'+(Join-Path $root 'installer/windows/wizard/assets/cryol.ico')),('/resource:'+$zip+',wizard.zip'),'/reference:System.IO.Compression.dll','/reference:System.IO.Compression.FileSystem.dll','/reference:System.Windows.Forms.dll','/reference:System.Drawing.dll',(Join-Path $root 'installer/windows/wizard/Bootstrap.cs'))
Get-FileHash -LiteralPath $exe -Algorithm SHA256 | Select-Object Hash,Path
Write-Output "Built installer: $exe"
