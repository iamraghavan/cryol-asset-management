#Requires -Version 5.1
#Requires -RunAsAdministrator
param([Parameter(Mandatory=$true)][string]$ServiceEngineDirectory)
$ErrorActionPreference='Stop'
$project=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
$test=Join-Path ([IO.Path]::GetTempPath()) ('Cryol service test '+[guid]::NewGuid().ToString('N'))
$release=Join-Path $test 'releases/0.2.0-test'
$data=Join-Path $test 'data'
foreach($folder in @($release,$data,(Join-Path $release 'bin'),(Join-Path $release 'install'))){New-Item -ItemType Directory -Path $folder -Force|Out-Null}
Copy-Item -LiteralPath ([IO.Path]::GetFullPath($ServiceEngineDirectory)) -Destination (Join-Path $release 'service') -Recurse
foreach($file in @('cryol-server.exe','cryol-cli.exe')){[IO.File]::WriteAllText((Join-Path $release ('bin/'+$file)),'test fixture; never executed')}
# Only the service controller is under test here. PostgreSQL, Keycloak and the
# real application are exercised separately by Test-NativeRelease.ps1.
[IO.File]::WriteAllText((Join-Path $release 'install/Install-Prerequisites.ps1'),'exit 0')
[IO.File]::WriteAllText((Join-Path $release 'install/start-windows.ps1'),@'
param([string]$Root)
$runtime=Get-Content (Join-Path $Root 'runtime.json') -Raw | ConvertFrom-Json
[IO.File]::WriteAllText((Join-Path $runtime.data 'startup-status.json'),(@{phase='ready';release=$runtime.release}|ConvertTo-Json))
while($true){Start-Sleep -Seconds 1}
'@)
[IO.File]::WriteAllText((Join-Path $release 'install/stop-windows.ps1'),@'
param([string]$Root)
$runtime=Get-Content (Join-Path $Root 'runtime.json') -Raw | ConvertFrom-Json
[IO.File]::WriteAllText((Join-Path $runtime.data 'stopped.marker'),'stopped')
'@)
$config=Join-Path $test 'setup.json'
$settings=@{directory=$test;dataDirectory=$data;profile='standard';autoStart=$false}
$settings|ConvertTo-Json|Set-Content -LiteralPath $config -Encoding UTF8
$service=$null
try{
 & (Join-Path $project 'installer/platform/windows.ps1') -ConfigPath $config -ReleaseDirectory $release
 if($LASTEXITCODE -ne 0){throw 'Managed service provisioning failed.'}
 $registration=Get-Content (Join-Path $test 'runtime.json') -Raw|ConvertFrom-Json
 $service=$registration.service
 $state=Get-CimInstance Win32_Service -Filter ("Name='"+$service+"'")
 if($state.State -ne 'Running' -or $state.StartName -ine 'NT AUTHORITY\LocalService' -or $state.StartMode -ne 'Manual'){throw 'Service identity, status or manual-start preference is incorrect.'}
 if(!$state.PathName.StartsWith('"')){throw 'Service executable path is not quoted.'}
 [IO.File]::WriteAllText((Join-Path $data 'business-record.keep'),'retained')
 $settings.autoStart=$true;$settings|ConvertTo-Json|Set-Content -LiteralPath $config -Encoding UTF8
 & (Join-Path $project 'installer/platform/windows.ps1') -ConfigPath $config -ReleaseDirectory $release
 if($LASTEXITCODE -ne 0){throw 'Managed service repair failed.'}
 $state=Get-CimInstance Win32_Service -Filter ("Name='"+$service+"'")
 if($state.StartMode -ne 'Auto' -or !(Test-Path (Join-Path $data 'business-record.keep')) -or !(Test-Path (Join-Path $data 'stopped.marker'))){throw 'Repair did not preserve data, stop the prior runtime or update boot startup.'}
 Write-Output 'PASS: real Windows SCM provisioning, quoted paths containing spaces, LocalService identity, readiness, shutdown, repair, preserved data and boot-start preference.'
}finally{
 if(!$service -and (Test-Path (Join-Path $test 'runtime.json'))){$service=(Get-Content (Join-Path $test 'runtime.json') -Raw|ConvertFrom-Json).service}
 if($service){$current=Get-Service $service -ErrorAction SilentlyContinue;if($current -and $current.Status -ne 'Stopped'){Stop-Service $service;$current.WaitForStatus('Stopped',[TimeSpan]::FromSeconds(45))};& sc.exe delete $service|Out-Null}
 $resolved=[IO.Path]::GetFullPath($test);$prefix=[IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\')+'\'
 if(!$resolved.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase) -or (Split-Path $resolved -Leaf) -notmatch '^Cryol service test [0-9a-f]{32}$'){throw 'Unsafe service-test cleanup path.'}
 Start-Sleep -Seconds 1
 Remove-Item -LiteralPath $resolved -Recurse -Force
}
