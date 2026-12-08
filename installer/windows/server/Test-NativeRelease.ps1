#Requires -Version 5.1
param([string]$PayloadDirectory=(Join-Path $PSScriptRoot '../../../dist/Cryol-0.2.0-windows-x64/payload'),[switch]$KeepRunning)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
$root=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
$payload=[IO.Path]::GetFullPath($PayloadDirectory)
foreach ($port in @(15432,18180,18083)) {if (Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue){throw "Test port $port is occupied. No running process was stopped."}}
$fixture=Join-Path $root ('.cryol-local/native-release-test-'+[guid]::NewGuid().ToString('N').Substring(0,10))
$data=Join-Path $fixture 'data'
New-Item -ItemType Directory -Path $data -Force | Out-Null
$config=@{schemaVersion=1;action='install';mode='custom';profile='standard';directory=$fixture;dataDirectory=$data;publicUrl='http://127.0.0.1:18083';hostname='127.0.0.1';port=18083;desktopShortcut=$false;startMenuShortcut=$false;autoStart=$false;acceptLicense=$true;offline=$true;packageDirectory=$payload;releaseUrl='';databaseUrl='';migrationDatabaseUrl='';keycloakIssuer='';keycloakClientId='cryol';organizationName='Installer validation';cacheUrl='';rabbitMqUrl='';openSearchUrl='';components=@('client','server','postgres','keycloak')}
[IO.File]::WriteAllText((Join-Path $data 'configuration.json'),($config|ConvertTo-Json -Depth 6),[Text.UTF8Encoding]::new($false))
[IO.File]::WriteAllText((Join-Path $fixture 'runtime.json'),(@{release=$payload;data=$data;service='isolated-native-test'}|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
$argumentList=@('-NoProfile','-ExecutionPolicy','Bypass','-File',('"'+(Join-Path $payload 'install/start-windows.ps1')+'"'),'-Root',('"'+$fixture+'"'))
$process=Start-Process -FilePath 'powershell.exe' -ArgumentList $argumentList -WorkingDirectory $root -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $fixture 'startup.out.log') -RedirectStandardError (Join-Path $fixture 'startup.err.log')
$ready=$false
try {
    for ($i=0;$i -lt 240;$i++) {
        $statusPath=Join-Path $data 'startup-status.json'
        if (Test-Path -LiteralPath $statusPath) {
            $status=Get-Content -LiteralPath $statusPath -Raw -Encoding UTF8 | ConvertFrom-Json
            if ($status.phase -eq 'failed') {throw ('Native provisioning failed: '+(Get-Content -LiteralPath (Join-Path $data 'startup-error.log') -Raw -Encoding UTF8))}
            if ($status.phase -eq 'ready') {$ready=$true;break}
        }
        $process.Refresh();if ($process.HasExited){throw "Provisioner exited; inspect $fixture"}
        Start-Sleep -Seconds 1
    }
    if (!$ready){throw 'Native provisioning timed out.'}
    if ((Invoke-RestMethod http://127.0.0.1:18083/api/v1/system/readiness).status -ne 'ready'){throw 'Application not ready.'}
    $issuer=Invoke-RestMethod http://127.0.0.1:18180/realms/cryol/.well-known/openid-configuration
    if ($issuer.issuer -ne 'http://127.0.0.1:18180/realms/cryol'){throw 'Managed Keycloak realm is incorrect.'}
    [IO.File]::WriteAllText((Join-Path $root '.cryol-local/native-test-path.local.txt'),$fixture)
    Write-Output "PASS: managed PostgreSQL, forward migrations, runtime role, organization, Keycloak realm and application readiness. Fixture: $fixture"
} finally {
    if (!$KeepRunning -or !$ready) {
        powershell.exe -NoProfile -ExecutionPolicy Bypass -File (Join-Path $payload 'install/stop-windows.ps1') -Root $fixture
        if (!$process.HasExited){Stop-Process -Id $process.Id -ErrorAction SilentlyContinue}
    }
}
