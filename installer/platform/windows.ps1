#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$ConfigPath,[Parameter(Mandatory=$true)][string]$ReleaseDirectory)
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$config=Get-Content -LiteralPath $ConfigPath -Raw -Encoding UTF8 | ConvertFrom-Json
$root=[IO.Path]::GetFullPath($config.directory).TrimEnd('\')
$release=[IO.Path]::GetFullPath($ReleaseDirectory)
if (!$release.StartsWith(($root.TrimEnd('\')+'\'),[StringComparison]::OrdinalIgnoreCase)) {throw 'Release directory must belong to this installation.'}
$data=if ($config.dataDirectory) {[IO.Path]::GetFullPath($config.dataDirectory)} else {Join-Path $root 'data'}
if ($data -eq [IO.Path]::GetPathRoot($data)) {throw 'Data directory cannot be a drive root.'}
& powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $release 'install/Install-Prerequisites.ps1') -Redistributable (Join-Path $release 'prerequisites/vc_redist.x64.exe')
if($LASTEXITCODE -eq 3010){exit 3010}
if($LASTEXITCODE -ne 0){throw 'The Microsoft Windows runtime prerequisite is not ready.'}
if ($config.profile -eq 'enterprise') {
    if (!(Get-Command docker.exe -ErrorAction SilentlyContinue)) {throw 'Enterprise profile requires a supported Linux container engine. Install the runtime component or configure external services first.'}
    & docker.exe info --format '{{.OSType}}' | Out-Null
    if ($LASTEXITCODE -ne 0) {throw 'The container engine is not ready.'}
    throw 'Use the enterprise deployment provisioner for the container profile; this provisioner handles native standard installations.'
}
foreach ($file in @('bin/cryol-server.exe','bin/cryol-cli.exe','service/cryol-setup.exe')) {
    if (!(Test-Path -LiteralPath (Join-Path $release $file))) {throw "Required release component is missing: $file"}
}
foreach ($folder in @($root,$data)) {New-Item -ItemType Directory -Path $folder -Force | Out-Null}
& icacls.exe $root /grant '*S-1-5-19:(OI)(CI)RX' | Out-Null
if ($LASTEXITCODE -ne 0) {throw 'Cannot grant the service account access to the application files.'}
$sid=[Security.Principal.WindowsIdentity]::GetCurrent().User.Value
& icacls.exe $data /inheritance:r /grant:r ("*$($sid):(OI)(CI)F") '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' '*S-1-5-19:(OI)(CI)F' | Out-Null
if ($LASTEXITCODE -ne 0) {throw 'Cannot protect the persistent data directory.'}
$hash=[Security.Cryptography.SHA256]::Create()
$serviceName='Cryol-'+([BitConverter]::ToString($hash.ComputeHash([Text.Encoding]::UTF8.GetBytes($root.ToLowerInvariant()))).Replace('-','').Substring(0,12))
$hash.Dispose()
$existing=Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($existing -and $existing.Status -ne 'Stopped') {Stop-Service -Name $serviceName; $existing.WaitForStatus('Stopped',[TimeSpan]::FromSeconds(60))}
$registration=Join-Path $root 'runtime.json'
if (Test-Path -LiteralPath $registration) {Copy-Item -LiteralPath $registration -Destination (Join-Path (Split-Path $ConfigPath) 'previous-runtime.json')}
[IO.File]::WriteAllText((Join-Path $data 'configuration.json'),($config | ConvertTo-Json -Depth 8),[Text.UTF8Encoding]::new($false))
[IO.File]::WriteAllText($registration,(@{release=$release;data=$data;service=$serviceName} | ConvertTo-Json),[Text.UTF8Encoding]::new($false))
$runner=Join-Path $release 'service/cryol-setup.exe'
$command='"'+$runner+'" service "'+$root+'"'
if (!$existing) {
    & sc.exe create $serviceName binPath= $command start= $(if ($config.autoStart) {'auto'} else {'demand'}) obj= 'NT AUTHORITY\LocalService' DisplayName= 'Cryol Asset Management'
} else {
    & sc.exe config $serviceName binPath= $command start= $(if ($config.autoStart) {'auto'} else {'demand'})
}
if ($LASTEXITCODE -ne 0) {throw 'Cannot register the Cryol Windows service.'}
& sc.exe description $serviceName 'Cryol application, managed database and Keycloak runtime. Business data is stored separately from versioned releases.' | Out-Null
Start-Service -Name $serviceName
$statusPath=Join-Path $data 'startup-status.json'
for ($attempt=0;$attempt -lt 360;$attempt++) {
    if (Test-Path -LiteralPath $statusPath) {
        $status=Get-Content -LiteralPath $statusPath -Raw -Encoding UTF8 | ConvertFrom-Json
        if ($status.release -eq $release -and $status.phase -eq 'ready') {Write-Output 'Services and database readiness passed.';exit 0}
        if ($status.release -eq $release -and $status.phase -eq 'failed') {throw 'Cryol service startup failed. Review data/startup-error.log and the preserved database backups.'}
    }
    Start-Sleep -Seconds 1
}
throw 'Service startup timed out. Configuration and backups are retained for repair.'
