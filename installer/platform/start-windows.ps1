#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$Root)
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$registration=Get-Content -LiteralPath (Join-Path $Root 'runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$release=$registration.release; $data=$registration.data
$config=Get-Content -LiteralPath (Join-Path $data 'configuration.json') -Raw -Encoding UTF8 | ConvertFrom-Json
function Native([string]$File,[string[]]$Arguments) { & $File @Arguments; if ($LASTEXITCODE -ne 0) {throw ('Required operation failed: '+[IO.Path]::GetFileName($File))} }
function Save([string]$Path,$Value) { [IO.File]::WriteAllText($Path,($Value | ConvertTo-Json -Depth 12),[Text.UTF8Encoding]::new($false)) }
function Phase([string]$Value) {Save (Join-Path $data 'startup-status.json') @{phase=$Value;release=$release;time=[DateTime]::UtcNow.ToString('o')}}
function Secret { $bytes=New-Object byte[] 32; $rng=[Security.Cryptography.RandomNumberGenerator]::Create();$rng.GetBytes($bytes);$rng.Dispose();return ([BitConverter]::ToString($bytes)).Replace('-','').ToLowerInvariant() }
function Wait-Http([string]$Address) { for ($i=0;$i -lt 120;$i++){try {if ((Invoke-WebRequest -UseBasicParsing $Address -TimeoutSec 2).StatusCode -eq 200){return}} catch {};Start-Sleep -Seconds 1};throw 'A required service did not become ready.' }
function Sql([string]$Database,[string]$Username,[string]$Password,[string]$Query) {
    $env:PGPASSWORD=$Password
    $Query | & $pg -X -w -h 127.0.0.1 -p 15432 -U $Username -d $Database -v ON_ERROR_STOP=1 -f - | Out-Null
    if ($LASTEXITCODE -ne 0){throw 'Database provisioning failed.'}
}
$children=@()
try {
    Phase 'starting'
    $secretsPath=Join-Path $data 'credentials.private.json'
    if (!(Test-Path -LiteralPath $secretsPath)) {Save $secretsPath @{postgresPassword=(Secret);migrationPassword=(Secret);runtimePassword=(Secret);keycloakPassword=(Secret);keycloakAdminPassword=(Secret);userPassword=(Secret);recoveryPassword=(Secret);subject=[guid]::NewGuid().ToString()}}
    $secrets=Get-Content -LiteralPath $secretsPath -Raw -Encoding UTF8 | ConvertFrom-Json
    $cli=Join-Path $release 'bin/cryol-cli.exe'
    $pgBin=Join-Path $release 'runtime/postgres/bin'
    $pg=Join-Path $pgBin 'psql.exe'
    if (!$config.databaseUrl) {
        $pgData=Join-Path $data 'postgres'
        if (!(Test-Path -LiteralPath (Join-Path $pgData 'PG_VERSION'))) {
            $pw=Join-Path $data 'postgres-initial-password.tmp'
            try {[IO.File]::WriteAllText($pw,$secrets.postgresPassword);Native (Join-Path $pgBin 'initdb.exe') @('-D',$pgData,'-U','cryol_admin','--pwfile',$pw,'--auth','scram-sha-256','--encoding','UTF8','--locale','C') | Out-Null} finally {Remove-Item -LiteralPath $pw -Force -ErrorAction SilentlyContinue}
        }
        $major=(Get-Content -LiteralPath (Join-Path $pgData 'PG_VERSION')).Trim()
        $version=& (Join-Path $pgBin 'pg_ctl.exe') --version
        if ($version -notmatch ('\) '+[regex]::Escape($major)+'\.')) {throw 'PostgreSQL major-version upgrades require an explicit data migration.'}
        & (Join-Path $pgBin 'pg_isready.exe') -h 127.0.0.1 -p 15432 | Out-Null
        if ($LASTEXITCODE -ne 0) {
            # Wait only for pg_ctl, not its long-lived postgres descendants or
            # an inherited PowerShell output pipeline.
            $start=[Diagnostics.ProcessStartInfo]::new()
            $start.FileName=Join-Path $pgBin 'pg_ctl.exe'
            $start.UseShellExecute=$false;$start.CreateNoWindow=$true
            $start.Arguments='-D "'+$pgData+'" -l "'+(Join-Path $data 'postgres.log')+'" -o "-h 127.0.0.1 -p 15432" -t 120 start'
            $controller=[Diagnostics.Process]::Start($start)
            if (!$controller.WaitForExit(130000) -or $controller.ExitCode -ne 0) {throw 'Managed PostgreSQL startup failed. Inspect the database control log.'}
        }
        Phase 'database-ready'
        $env:PGPASSWORD=$secrets.postgresPassword
        $exists=& $pg -X -w -h 127.0.0.1 -p 15432 -U cryol_admin -d postgres -At -c "SELECT count(*) FROM pg_database WHERE datname='cryol'"
        if ($LASTEXITCODE -ne 0){throw 'Cannot validate the managed database service.'}
        if ($exists -eq '0') {
            Sql 'postgres' 'cryol_admin' $secrets.postgresPassword ("CREATE ROLE cryol_migrator LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE BYPASSRLS PASSWORD '"+$secrets.migrationPassword+"'; CREATE ROLE cryol LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '"+$secrets.runtimePassword+"'; CREATE ROLE cryol_keycloak LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '"+$secrets.keycloakPassword+"';")
            Sql 'postgres' 'cryol_admin' $secrets.postgresPassword 'CREATE DATABASE cryol OWNER cryol_migrator;'
            Sql 'postgres' 'cryol_admin' $secrets.postgresPassword 'CREATE DATABASE keycloak OWNER cryol_keycloak;'
        }
        $migrationUrl='postgres://cryol_migrator:'+$secrets.migrationPassword+'@127.0.0.1:15432/cryol?sslmode=disable'
        $runtimeUrl='postgres://cryol:'+$secrets.runtimePassword+'@127.0.0.1:15432/cryol?sslmode=disable'
    } else {
        $runtimeUrl=$config.databaseUrl
        $migrationUrl=if ($config.migrationDatabaseUrl){$config.migrationDatabaseUrl}else{$runtimeUrl}
    }
    Phase 'backup'
    $env:CRYOL_DATABASE_URL=$migrationUrl
    $uri=[Uri]$migrationUrl;$login=$uri.UserInfo -split ':',2
    $env:PGPASSWORD=[Uri]::UnescapeDataString($login[1]);$env:PGSSLMODE=if ($uri.IsLoopback){'disable'}else{'verify-full'}
    $backupDir=Join-Path $data 'backups';New-Item -ItemType Directory -Path $backupDir -Force | Out-Null
    $dump=Join-Path $backupDir ('before-'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,6)+'.dump')
    Native (Join-Path $pgBin 'pg_dump.exe') @('-w','-h',$uri.Host,'-p',"$($uri.Port)",'-U',[Uri]::UnescapeDataString($login[0]),'-d',$uri.AbsolutePath.TrimStart('/'),'-Fc','-f',$dump) | Out-Null
    Native (Join-Path $pgBin 'pg_restore.exe') @('--list',$dump) | Out-Null
    if(!$config.keycloakIssuer){
        $identityDump=Join-Path $backupDir ('keycloak-before-'+(Get-Date -Format 'yyyyMMdd-HHmmss')+'-'+[guid]::NewGuid().ToString('N').Substring(0,6)+'.dump')
        $env:PGPASSWORD=$secrets.keycloakPassword
        Native (Join-Path $pgBin 'pg_dump.exe') @('-w','-h','127.0.0.1','-p','15432','-U','cryol_keycloak','-d','keycloak','-Fc','-f',$identityDump) | Out-Null
        Native (Join-Path $pgBin 'pg_restore.exe') @('--list',$identityDump) | Out-Null
    }
    Phase 'migrating'
    Native $cli @('migrate')
    Native $cli @('schema-check')
    if (!$config.databaseUrl) {
        Sql 'cryol' 'cryol_migrator' $secrets.migrationPassword 'GRANT USAGE ON SCHEMA public TO cryol; GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO cryol; GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO cryol; ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT,INSERT,UPDATE,DELETE ON TABLES TO cryol; ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE,SELECT ON SEQUENCES TO cryol;'
    }
    $origin=$config.publicUrl.TrimEnd('/')
    $issuer=if ($config.keycloakIssuer){$config.keycloakIssuer}else{'http://127.0.0.1:18180/realms/cryol'}
    $env:CRYOL_DATABASE_URL=$runtimeUrl
    $env:CRYOL_HTTP_ADDR='127.0.0.1:'+$config.port
    $env:CRYOL_WEB_DIR=Join-Path $release 'web'
    $env:CRYOL_AGENT_DOWNLOAD_DIR=Join-Path $release 'agents'
    $env:CRYOL_AGENT_LOCAL_HTTP=if (([Uri]$origin).IsLoopback -and ([Uri]$origin).Scheme -eq 'http') {'1'} else {'0'}
    $env:CRYOL_REDIS_URL=$config.cacheUrl
    $env:CRYOL_RABBITMQ_URL=$config.rabbitMqUrl
    $env:CRYOL_OPENSEARCH_URL=$config.openSearchUrl
    $env:CRYOL_OIDC_ISSUER=$issuer
    $env:CRYOL_OIDC_CLIENT_ID=$config.keycloakClientId
    $env:CRYOL_OIDC_REDIRECT_URL=$origin+'/api/v1/auth/oidc/callback'
    Native $cli @('configure-installation',(Join-Path $data 'configuration.json'))
    $env:PGPASSWORD=$secrets.runtimePassword
    if (!$config.databaseUrl) {
        $installation=& $pg -X -w -h 127.0.0.1 -p 15432 -U cryol -d cryol -At -c 'SELECT id::text FROM installation_info WHERE singleton'
        if ($LASTEXITCODE -ne 0) {throw 'Cannot load the installation identity.'}
        $env:PGOPTIONS='-c cryol.organization_id='+$installation.Trim()
    }
    $userCount=if (!$config.databaseUrl){& $pg -X -w -h 127.0.0.1 -p 15432 -U cryol -d cryol -At -c 'SELECT count(*) FROM app_user'}else{'1'}
    if ($userCount -eq '0') {
        $passwordFile=Join-Path $data 'bootstrap-password.tmp'
        try {[IO.File]::WriteAllText($passwordFile,$secrets.recoveryPassword);Native $cli @('bootstrap-admin-file','admin',$passwordFile)} finally {Remove-Item -LiteralPath $passwordFile -Force -ErrorAction SilentlyContinue}
        Native $cli @('link-oidc','admin',$issuer,$secrets.subject)
        [IO.File]::WriteAllText((Join-Path $data 'access.local.txt'),"Cryol: $origin`r`nKeycloak username: admin`r`nKeycloak password: $($secrets.userPassword)`r`n")
    }
    if (!$config.keycloakIssuer) {
        $releaseHash=[Security.Cryptography.SHA256]::Create()
        try{$runtimeId=[BitConverter]::ToString($releaseHash.ComputeHash([Text.Encoding]::UTF8.GetBytes([IO.Path]::GetFullPath($release)))).Replace('-','').Substring(0,12).ToLowerInvariant()}finally{$releaseHash.Dispose()}
        $kc=Join-Path (Join-Path $data 'keycloak-runtime') $runtimeId
        New-Item -ItemType Directory -Path $kc -Force | Out-Null
        foreach($folder in @('bin','lib','providers','conf','themes')) {
            Copy-Item -LiteralPath (Join-Path $release ('runtime/keycloak/'+$folder)) -Destination $kc -Recurse -Force
        }
        $import=Join-Path $kc 'data/import';New-Item -ItemType Directory -Path $import -Force | Out-Null
        Save (Join-Path $import 'cryol-realm.json') @{realm='cryol';enabled=$true;registrationAllowed=$false;loginTheme='cryol';clients=@(@{clientId=$config.keycloakClientId;enabled=$true;publicClient=$true;standardFlowEnabled=$true;directAccessGrantsEnabled=$false;redirectUris=@($origin+'/api/v1/auth/oidc/callback');webOrigins=@($origin);attributes=@{'pkce.code.challenge.method'='S256'}});users=@(@{id=$secrets.subject;username='admin';firstName='Cryol';lastName='Administrator';email='admin@cryol.invalid';enabled=$true;credentials=@(@{type='password';value=$secrets.userPassword;temporary=$false})})}
        $env:JAVA_HOME=Join-Path $release 'runtime/jdk'
        $env:KC_DB='postgres';$env:KC_DB_URL='jdbc:postgresql://127.0.0.1:15432/keycloak';$env:KC_DB_USERNAME='cryol_keycloak';$env:KC_DB_PASSWORD=$secrets.keycloakPassword
        $env:KC_BOOTSTRAP_ADMIN_USERNAME='cryol-operator';$env:KC_BOOTSTRAP_ADMIN_PASSWORD=$secrets.keycloakAdminPassword
        $process=Start-Process -FilePath (Join-Path $kc 'bin/kc.bat') -ArgumentList @('start-dev','--http-host=127.0.0.1','--http-port=18180','--hostname=http://127.0.0.1:18180','--import-realm') -WorkingDirectory $kc -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $data 'keycloak.log') -RedirectStandardError (Join-Path $data 'keycloak-error.log')
        $children+=@{id=$process.Id;path=$process.Path;started=$process.StartTime.ToUniversalTime().ToString('o')}
    }
    Save (Join-Path $data 'managed-processes.json') $children
    Wait-Http ($issuer+'/.well-known/openid-configuration')
    if (!$config.keycloakIssuer) {
        # Realm imports deliberately do not overwrite existing accounts. Update
        # the managed client's allowed origins separately when the host changes.
        $identity='http://127.0.0.1:18180'
        $token=Invoke-RestMethod -Method Post -Uri ($identity+'/realms/master/protocol/openid-connect/token') -Body @{grant_type='password';client_id='admin-cli';username='cryol-operator';password=$secrets.keycloakAdminPassword}
        $headers=@{Authorization=('Bearer '+$token.access_token)}
        $clientUrl=$identity+'/admin/realms/cryol/clients'
        $clients=Invoke-RestMethod -Uri ($clientUrl+'?clientId='+[Uri]::EscapeDataString($config.keycloakClientId)) -Headers $headers
        if ($clients.Count -ne 1) {throw 'Cannot identify the managed Keycloak client.'}
        $client=$clients[0];$client.redirectUris=@($origin+'/api/v1/auth/oidc/callback');$client.webOrigins=@($origin)
        Invoke-RestMethod -Method Put -Uri ($clientUrl+'/'+$client.id) -Headers $headers -ContentType 'application/json' -Body ($client | ConvertTo-Json -Depth 20) | Out-Null
        $token=$null;$headers=$null
    }
    Phase 'starting-application'
    $server=Start-Process -FilePath (Join-Path $release 'bin/cryol-server.exe') -WorkingDirectory $data -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $data 'server.log') -RedirectStandardError (Join-Path $data 'server-error.log')
    $children+=@{id=$server.Id;path=$server.Path;started=$server.StartTime.ToUniversalTime().ToString('o')};Save (Join-Path $data 'managed-processes.json') $children
    Wait-Http ($origin+'/api/v1/system/readiness')
    Phase 'ready'
    Wait-Process -Id $server.Id
    throw 'The application server stopped unexpectedly.'
} catch {
    Phase 'failed'
    [IO.File]::WriteAllText((Join-Path $data 'startup-error.log'),($_.Exception.Message+[Environment]::NewLine))
    exit 1
}
