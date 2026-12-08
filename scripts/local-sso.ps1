param([ValidateSet('Start', 'Stop', 'Status')][string]$Action = 'Start')
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$runtime = Join-Path $root '.cryol-local'
$pg = 'C:\Program Files\PostgreSQL\18\bin\pg_ctl.exe'

function Get-Listener([int]$Port) {
    Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue | Select-Object -First 1
}

function Wait-Ready([string]$Url) {
    for ($i = 0; $i -lt 60; $i++) {
        try { if ((Invoke-WebRequest -UseBasicParsing $Url -TimeoutSec 2).StatusCode -eq 200) { return } } catch { }
        Start-Sleep -Seconds 1
    }
    throw "Service did not become ready: $Url. Check logs in $runtime."
}

if ($Action -eq 'Status') {
    foreach ($port in @(55432, 8180, 8080)) {
        $listener = Get-Listener $port
        Write-Output "Port ${port}: listening=$([bool]$listener) PID=$($listener.OwningProcess)"
    }
    exit
}

if ($Action -eq 'Stop') {
    $agentPidFile = Join-Path $runtime 'agent.pid'
    if (Test-Path $agentPidFile) {
        $agentProcess = Get-Process -Id ([int](Get-Content $agentPidFile)) -ErrorAction SilentlyContinue
        if ($agentProcess -and $agentProcess.Path -eq (Join-Path $runtime 'agent-downloads/cryol-agent.exe')) {
            Stop-Process -Id $agentProcess.Id
        }
    }
    foreach ($port in @(8080, 8180)) {
        $listener = Get-Listener $port
        if ($listener) {
            $process = Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
            if (!$process.ExecutablePath -or !$process.ExecutablePath.StartsWith($runtime, [StringComparison]::OrdinalIgnoreCase)) {
                throw "Refusing to stop port ${port}: the process is outside $runtime."
            }
            Stop-Process -Id $listener.OwningProcess
        }
    }
    if (Get-Listener 55432) {
        & $pg -D (Join-Path $runtime 'postgres') -m fast stop
        if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL stop failed.' }
    }
    exit
}

if (!(Test-Path (Join-Path $runtime 'credentials.local.txt'))) {
    throw 'Local SSO has not been provisioned. See docs/operations/keycloak-sso.md.'
}
Get-Content (Join-Path $root '.env') | ForEach-Object {
    if ($_ -match '^([A-Z][A-Z0-9_]*)=(.*)$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2], 'Process')
    }
}
if (!(Get-Listener 55432)) {
    & $pg -D (Join-Path $runtime 'postgres') -l (Join-Path $runtime 'postgres.log') -o '-h 127.0.0.1 -p 55432' start
    if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL startup failed.' }
}
if (!(Get-Listener 8180)) {
    $env:JAVA_HOME = (Get-ChildItem $runtime -Directory -Filter 'jdk-*' | Select-Object -First 1).FullName
    $keycloak = (Get-ChildItem $runtime -Directory -Filter 'keycloak-*' | Select-Object -First 1).FullName
    Start-Process -FilePath (Join-Path $keycloak 'bin/kc.bat') -ArgumentList @('start-dev', '--http-host=127.0.0.1', '--http-port=8180', '--hostname=http://127.0.0.1:8180', '--import-realm') -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $runtime 'keycloak.log') -RedirectStandardError (Join-Path $runtime 'keycloak-error.log') | Out-Null
}
Wait-Ready 'http://127.0.0.1:8180/realms/cryol/.well-known/openid-configuration'
if (!(Get-Listener 8080)) {
    $runtimeDatabase=Join-Path $runtime 'runtime-database.private.json'
    if(Test-Path -LiteralPath $runtimeDatabase){$env:CRYOL_DATABASE_URL=(Get-Content -LiteralPath $runtimeDatabase -Raw -Encoding UTF8 | ConvertFrom-Json).databaseUrl}
    Start-Process -FilePath (Join-Path $runtime 'cryol-server.exe') -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $runtime 'cryol.log') -RedirectStandardError (Join-Path $runtime 'cryol-error.log') | Out-Null
}
Wait-Ready 'http://127.0.0.1:8080/api/v1/system/readiness'
$agentIdentity = Join-Path $runtime 'agent-state/identity.json'
if (Test-Path $agentIdentity) {
    $agentProcess = $null
    $agentPidFile = Join-Path $runtime 'agent.pid'
    if (Test-Path $agentPidFile) { $agentProcess = Get-Process -Id ([int](Get-Content $agentPidFile)) -ErrorAction SilentlyContinue }
    $agentExecutable = Join-Path $runtime 'agent-downloads/cryol-agent.exe'
    if (!$agentProcess -or $agentProcess.Path -ne $agentExecutable) {
        $agentState = Join-Path $runtime 'agent-state'
        $agentProcess = Start-Process -FilePath $agentExecutable -ArgumentList @('run','-server','http://127.0.0.1:8080','-local-http','-interval','15m','-peripheral-interval','5s','-state-dir',('"' + $agentState + '"')) -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $runtime 'agent.log') -RedirectStandardError (Join-Path $runtime 'agent-error.log') -PassThru
        Set-Content $agentPidFile $agentProcess.Id
    }
    Write-Output "Local peripheral agent PID: $($agentProcess.Id)"
}
Write-Output "Cryol: http://127.0.0.1:8080"
Write-Output "Keycloak: http://127.0.0.1:8180/admin"
Write-Output "Credentials: $runtime\access.local.txt"
