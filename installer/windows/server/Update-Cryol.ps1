#Requires -Version 5.1
[CmdletBinding()]
param([string]$ProjectPath, [string]$Branch, [string]$PostgresBin,
    [switch]$CheckOnly, [switch]$NoBrowser)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'Setup-Cryol.ps1') -ProjectPath $ProjectPath -NoBrowser:$NoBrowser

function Invoke-UpdateGit {
    param([string]$Root, [string[]]$Arguments)
    $result = @(& git.exe -c "safe.directory=$Root" -C $Root @Arguments)
    if ($LASTEXITCODE -ne 0) { throw 'Git command failed. Verify GitHub access and the selected branch.' }
    return ($result -join "`n").Trim()
}
function Copy-UpdateCheckout {
    param([string]$Root, [string]$Destination)
    # Local clone's upload-pack checks the .git directory, rather than only the
    # working tree. Trust these two exact paths for this invocation and children.
    # Never add a global exception or safe.directory=*.
    $gitDirectory = Invoke-UpdateGit $Root @('rev-parse','--absolute-git-dir')
    Invoke-Native 'git.exe' @('-c',"safe.directory=$Root",'-c',"safe.directory=$gitDirectory",
        'clone','--no-hardlinks','--no-checkout','--',$Root,$Destination)
}
function Assert-ManagedPath {
    param([string]$Root, [string]$Path)
    $prefix = [IO.Path]::GetFullPath($Root).TrimEnd('\') + '\'
    $full = [IO.Path]::GetFullPath($Path)
    if (!$full.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase)) { throw "Path must be inside $Root : $Path" }
    # Junctions and symbolic links must not redirect privileged file operations.
    $item = $full
    while ($item -and $item.Length -ge $prefix.TrimEnd('\').Length) {
        if (Test-Path -LiteralPath $item) {
            if ((Get-Item -LiteralPath $item -Force).Attributes -band [IO.FileAttributes]::ReparsePoint) { throw "Linked paths are unsupported: $item" }
        }
        $item = Split-Path $item -Parent
    }
    return $full
}
function Get-UpdateDatabase {
    param([string]$Url)
    $uri = $null
    if (![Uri]::TryCreate($Url, [UriKind]::Absolute, [ref]$uri) -or $uri.Scheme -notin @('postgres','postgresql')) { throw 'Invalid database URL in .env.' }
    if ($uri.Host -notin @('127.0.0.1','localhost') -or $uri.Query -ne '?sslmode=disable') { throw 'This Windows updater supports local PostgreSQL with sslmode=disable. Use your deployment procedure for remote/TLS databases.' }
    $parts = $uri.UserInfo -split ':',2
    $database = [Uri]::UnescapeDataString($uri.AbsolutePath.TrimStart('/'))
    if ($parts.Count -ne 2 -or $database -notmatch '^[a-zA-Z0-9_]+$' -or $uri.Port -lt 1) { throw 'Database URL requires a login, password, explicit port, and simple database name.' }
    return [pscustomobject]@{ Host=$uri.Host; Port=$uri.Port; User=[Uri]::UnescapeDataString($parts[0]); Password=[Uri]::UnescapeDataString($parts[1]); Database=$database }
}
function Invoke-UpdateSql {
    param($Db, [string]$Bin, [string]$Sql)
    $old = $env:PGPASSWORD
    try {
        $env:PGPASSWORD = $Db.Password
        $output = @(& (Join-Path $Bin 'psql.exe') -X -w -h $Db.Host -p $Db.Port -U $Db.User -d $Db.Database -v ON_ERROR_STOP=1 -At -c $Sql)
        if ($LASTEXITCODE -ne 0) { throw 'Database verification failed. Check the existing credentials and PostgreSQL service.' }
        return ($output -join "`n").Trim()
    } finally { $env:PGPASSWORD = $old }
}
function Backup-UpdateDatabase {
    param($Db, [string]$Bin, [string]$Path)
    $old = $env:PGPASSWORD
    try {
        $env:PGPASSWORD = $Db.Password
        Invoke-Native (Join-Path $Bin 'pg_dump.exe') @('-w','-h',$Db.Host,'-p',"$($Db.Port)",'-U',$Db.User,'-d',$Db.Database,'-Fc','-f',$Path)
        if (!(Test-Path -LiteralPath $Path) -or (Get-Item -LiteralPath $Path).Length -eq 0) { throw 'Database backup is empty.' }
        Invoke-Native (Join-Path $Bin 'pg_restore.exe') @('--list',$Path) | Out-Null
    } finally { $env:PGPASSWORD = $old }
}
function Assert-MigrationUpgrade {
    param([string]$OldRoot, [string]$NewRoot, [int]$Version)
    $old = Join-Path $OldRoot 'apps/server/migrations'
    $new = Join-Path $NewRoot 'apps/server/migrations'
    $files = @(Get-ChildItem -LiteralPath $new -Filter '*.sql')
    $versions = @($files | ForEach-Object { if ($_.Name -match '^(\d+)_') { [int]$Matches[1] } })
    if (!$versions.Count -or ($versions | Measure-Object -Maximum).Maximum -lt $Version) { throw 'The selected code is older than the installed database. Downgrades are blocked.' }
    foreach ($file in @(Get-ChildItem -LiteralPath $old -Filter '*.sql')) {
        if ($file.Name -match '^(\d+)_' -and [int]$Matches[1] -le $Version) {
            $target = Join-Path $new $file.Name
            if (!(Test-Path -LiteralPath $target) -and (Test-Path -LiteralPath (Join-Path $new '00013_unified_endpoint_platform.sql'))) {
                $archived = Join-Path $new ('lineages/peripherals/'+$file.Name)
                if (Test-Path -LiteralPath $archived) {$target=$archived}
            }
            if (!(Test-Path -LiteralPath $target) -or [IO.File]::ReadAllText($file.FullName).Replace("`r`n","`n") -cne [IO.File]::ReadAllText($target).Replace("`r`n","`n")) { throw "Published migration changed or disappeared: $($file.Name). Update blocked." }
        }
    }
}
function Set-UpdateRuntimeRole {
    param($Db,[string]$Bin,[string]$Local,[string]$Installation)
    $path=Join-Path $Local 'runtime-database.private.json'
    $unsafe=Invoke-UpdateSql $Db $Bin 'SELECT rolsuper OR rolbypassrls OR rolcreatedb OR rolcreaterole FROM pg_roles WHERE rolname=current_user;'
    if ($unsafe -ne 't' -and !(Test-Path -LiteralPath $path)) {return $env:CRYOL_DATABASE_URL}
    if (Test-Path -LiteralPath $path) {
        $runtime=(Get-Content -LiteralPath $path -Raw -Encoding UTF8 | ConvertFrom-Json).databaseUrl
        $runtimeDb=Get-UpdateDatabase $runtime
        if($runtimeDb.Host -ne $Db.Host -or $runtimeDb.Port -ne $Db.Port -or $runtimeDb.Database -ne $Db.Database -or $runtimeDb.User -notmatch '^cryol_runtime_[0-9a-f]{12}$'){throw 'Runtime role registration does not match this database.'}
        $role=$runtimeDb.User
        $create=''
    }else{
        $identifier=$Installation.Replace('-','').ToLowerInvariant()
        if($identifier -notmatch '^[0-9a-f]{32}$'){throw 'Invalid installation identity.'}
        $role='cryol_runtime_'+$identifier.Substring(0,12)
        $bytes=New-Object byte[] 32;$rng=[Security.Cryptography.RandomNumberGenerator]::Create();$rng.GetBytes($bytes);$rng.Dispose()
        $password=[BitConverter]::ToString($bytes).Replace('-','').ToLowerInvariant()
        $create="CREATE ROLE $role LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB PASSWORD '$password';"
        $runtime='postgres://'+$role+':'+$password+'@'+$Db.Host+':'+$Db.Port+'/'+$Db.Database+'?sslmode=disable'
    }
    $old=$env:PGPASSWORD
    try{
        $env:PGPASSWORD=$Db.Password
        ($create+" GRANT USAGE ON SCHEMA public TO $role; GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO $role; GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public TO $role;") | & (Join-Path $Bin 'psql.exe') -X -w -h $Db.Host -p $Db.Port -U $Db.User -d $Db.Database -v ON_ERROR_STOP=1 -f - | Out-Null
        if($LASTEXITCODE -ne 0){throw 'Cannot provision the restricted application role. Use a migration account with role and schema privileges.'}
    }finally{$env:PGPASSWORD=$old}
    [IO.File]::WriteAllText($path,(@{databaseUrl=$runtime}|ConvertTo-Json),[Text.UTF8Encoding]::new($false))
    Protect-LocalPath $path
    return $runtime
}
function Wait-UpdateReady {
    param($Process, [string]$Url)
    for ($attempt=0; $attempt -lt 60; $attempt++) {
        $Process.Refresh()
        if ($Process.HasExited) { throw 'New server exited. Check the update server error log.' }
        try { if ((Invoke-RestMethod "$Url/api/v1/system/readiness" -TimeoutSec 2).status -eq 'ready') { return } } catch { }
        Start-Sleep -Seconds 1
    }
    throw 'Updated server did not become ready within 60 seconds.'
}
function Get-LocalUpdateAgent {
    param([string]$Executable)
    $processes = @(Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -eq $Executable })
    foreach ($process in $processes) {
        $pattern = '^(?:"' + [regex]::Escape($Executable) + '"|' + [regex]::Escape($Executable) + ')(?:\s+(.*))?$'
        if ($process.CommandLine -notmatch $pattern) { throw 'Cannot safely preserve the running local agent arguments. Stop that agent before updating.' }
        [pscustomobject]@{ Id=$process.ProcessId; Executable=$Executable; Arguments=$Matches[1] }
    }
}
function Restart-LocalUpdateAgents {
    param([object[]]$Agents, [string]$Root, [string]$Work)
    foreach ($agent in $Agents) {
        $options = @{FilePath=$agent.Executable; WorkingDirectory=$Root; WindowStyle='Hidden'; PassThru=$true;
            RedirectStandardOutput=(Join-Path $Work "agent-$($agent.Id).out.log"); RedirectStandardError=(Join-Path $Work "agent-$($agent.Id).err.log")}
        if ($agent.Arguments) { $options.ArgumentList=$agent.Arguments }
        $started = Start-Process @options
        $started.Id | Set-Content -LiteralPath (Join-Path $Root '.cryol-local/agent.pid')
    }
}
function Assert-UpdateAdministrator {
    $principal = [Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
    if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'Run CryolUpdate.exe and accept the Windows administrator prompt.' }
}
function Start-CryolUpdate {
    Assert-UpdateAdministrator
    if (!$ProjectPath) { $ProjectPath = (Read-Host 'Existing Cryol project folder').Trim().Trim('"') }
    if (!$ProjectPath) { throw 'An existing Cryol folder is required. For a new installation use CryolSetup.exe.' }
    $root = [IO.Path]::GetFullPath($ProjectPath).TrimEnd('\')
    if (!(Test-Path -LiteralPath (Join-Path $root '.env')) -or !(Test-Path -LiteralPath (Join-Path $root '.git'))) { throw 'Choose the existing Cryol Git checkout containing .env. No database was created or changed.' }
    Assert-ManagedPath $root (Join-Path $root '.env') | Out-Null
    if (!(Get-Command git.exe -ErrorAction SilentlyContinue)) { Install-Package 'Git.Git' }
    $remote = Invoke-UpdateGit $root @('config','--get','remote.origin.url')
    if ($remote -notmatch '^(https://github\.com/|git@github\.com:)iamraghavan/cryol-asset-management(?:\.git)?$') { throw 'Origin is not the expected Cryol GitHub repository.' }
    $dirty = Invoke-UpdateGit $root @('status','--porcelain','--untracked-files=all')
    if ($dirty) { throw 'Local source changes or untracked files exist. Commit and push your work, or use a clean installed checkout before updating. Nothing was discarded.' }
    $currentBranch = Invoke-UpdateGit $root @('symbolic-ref','--short','HEAD')
    if (!$Branch) { $Branch = $currentBranch }
    if ($Branch -ne $currentBranch) { throw 'Update the currently checked-out branch. Switching deployment branches is unsupported.' }
    Invoke-UpdateGit $root @('check-ref-format',"refs/heads/$Branch") | Out-Null
    $local = Assert-ManagedPath $root (Join-Path $root '.cryol-local')
    New-Item -ItemType Directory -Path $local -Force | Out-Null
    Protect-LocalPath $local
    $lock = $null
    $stopped = $false; $migrationStarted = $false; $newProcess = $null; $oldRunning = $false
    $agents = @(); $stoppedAgents = @(); $transcribing = $false
    $id = (Get-Date -Format 'yyyyMMdd-HHmmss') + '-' + [guid]::NewGuid().ToString('N').Substring(0,8)
    $work = Assert-ManagedPath $root (Join-Path $local "updates/$id")
    try {
        $lock = [IO.File]::Open((Join-Path $local 'update.lock'),[IO.FileMode]::OpenOrCreate,[IO.FileAccess]::ReadWrite,[IO.FileShare]::None)
        New-Item -ItemType Directory -Path $work -Force | Out-Null
        Start-Transcript -LiteralPath (Join-Path $work 'update.log') | Out-Null
        $transcribing = $true
        $journal = Join-Path $work 'status.json'
        $oldCommit = Invoke-UpdateGit $root @('rev-parse','HEAD')
        Write-Host 'Checking GitHub for updates (GitHub authentication may be requested)...'
        Invoke-UpdateGit $root @('fetch','--no-tags','origin',"refs/heads/${Branch}:refs/remotes/origin/$Branch") | Out-Null
        $target = Invoke-UpdateGit $root @('rev-parse',"refs/remotes/origin/$Branch")
        Invoke-UpdateGit $root @('merge-base','--is-ancestor',$oldCommit,$target) | Out-Null
        Write-Host "Installed: $oldCommit`nAvailable: $target"
        if ($CheckOnly) { Write-Host $(if ($oldCommit -eq $target) {'Already current.'} else {'Update available. Rerun without -CheckOnly to install.'}); return }
        if ($oldCommit -eq $target) { Write-Host 'Source is current. Rebuilding and verifying this version to repair the installation.' }
        Ensure-Tools
        # A separate checkout builds without changing the installed frontend or binaries.
        $stage = Join-Path $work 'source'
        Copy-UpdateCheckout $root $stage
        Invoke-UpdateGit $stage @('checkout','--detach',$target) | Out-Null
        Import-CryolEnvironment (Join-Path $root '.env')
        $environmentHash = (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash
        $db = Get-UpdateDatabase $env:CRYOL_DATABASE_URL
        if ($env:CRYOL_TLS_CERT -or $env:CRYOL_TLS_KEY -or $env:CRYOL_HTTP_ADDR -notmatch '^127\.0\.0\.1:(\d+)$') { throw 'This launcher supports loopback HTTP deployments. TLS/services require your deployment procedure.' }
        $port = [int]$Matches[1]; $url = "http://127.0.0.1:$port"
        if (!$PostgresBin) {
            $bins = @(Get-ChildItem 'C:/Program Files/PostgreSQL' -Directory -ErrorAction SilentlyContinue | Sort-Object { [int]$_.Name } -Descending | ForEach-Object { Join-Path $_.FullName 'bin' })
            if (!$bins.Count) { throw 'PostgreSQL client tools not found. Install matching tools or pass -PostgresBin.' }
            $PostgresBin = $bins[0]
        }
        foreach ($tool in @('psql.exe','pg_dump.exe','pg_restore.exe')) { if (!(Test-Path -LiteralPath (Join-Path $PostgresBin $tool))) { throw "Missing PostgreSQL tool: $tool" } }
        $recognized = Invoke-UpdateSql $db $PostgresBin "SELECT to_regclass('public.installation_info') IS NOT NULL AND to_regclass('public.goose_db_version') IS NOT NULL;"
        if ($recognized -ne 't') { throw 'The configured database is not an existing Cryol installation. It was not changed.' }
        $identity = Invoke-UpdateSql $db $PostgresBin 'SELECT id FROM installation_info WHERE singleton;'
        if (!$identity) { throw 'Database installation identity is missing.' }
        $version = [int](Invoke-UpdateSql $db $PostgresBin 'SELECT COALESCE(max(version_id),0) FROM goose_db_version;')
        Assert-MigrationUpgrade $root $stage $version
        $web = $env:CRYOL_WEB_DIR
        if (!$web) { $web = Join-Path $root 'apps/web/dist' }
        if (![IO.Path]::IsPathRooted($web)) { $web = Join-Path $root $web }
        $web = Assert-ManagedPath $root $web
        # Only known generated directories can be replaced; never accept an arbitrary .env path.
        if ($web -notin @((Join-Path $root 'apps/web/dist'),(Join-Path $local 'web'))) { throw 'Custom web directory detected. Use apps/web/dist or .cryol-local/web for automatic updates.' }
        $downloads = $env:CRYOL_AGENT_DOWNLOAD_DIR
        if (!$downloads) { $downloads = Join-Path $local 'agent-binaries' }
        if (![IO.Path]::IsPathRooted($downloads)) { $downloads = Join-Path $root $downloads }
        $downloads = Assert-ManagedPath $root $downloads
        if ($downloads -notin @((Join-Path $local 'agent-binaries'),(Join-Path $local 'agent-downloads'))) { throw 'Custom agent directory detected. Stage it manually or use a standard .cryol-local agent directory.' }
        $server = Join-Path $local 'cryol-server.exe'; $cli = Join-Path $local 'cryol-cli.exe'
        # Services need their own service controller and must not be treated as child processes.
        if (@(Get-CimInstance Win32_Service | Where-Object { $_.PathName -and $_.PathName.IndexOf($server,[StringComparison]::OrdinalIgnoreCase) -ge 0 -and $_.State -eq 'Running' }).Count) { throw 'Cryol runs as a Windows service. Stop it using its service deployment procedure before updating.' }
        $agents = @(Get-LocalUpdateAgent (Join-Path $downloads 'cryol-agent.exe'))
        if ($agents.Count -and @(Get-CimInstance Win32_Service | Where-Object { $_.PathName -and $_.PathName.IndexOf((Join-Path $downloads 'cryol-agent.exe'),[StringComparison]::OrdinalIgnoreCase) -ge 0 -and $_.State -eq 'Running' }).Count) { throw 'A running agent service uses the download directory. Stop the service through its service controller first.' }
        $listeners = @(Get-NetTCPConnection -LocalPort $port -State Listen -ErrorAction SilentlyContinue)
        $owner = $null
        if ($listeners.Count) {
            $owner = Get-Process -Id $listeners[0].OwningProcess
            if ($owner.Path -ne $server) { throw "Port $port belongs to a different program. It was not stopped." }
            $oldRunning = $true
        }
        Push-Location $stage
        try {
            Invoke-Native 'corepack.cmd' @('pnpm','install','--frozen-lockfile')
            Invoke-Native 'corepack.cmd' @('pnpm','build')
            Push-Location 'apps/server'
            try {
                Invoke-Native 'go.exe' @('mod','download')
                Invoke-Native 'go.exe' @('build','-buildvcs=false','-trimpath','-o',(Join-Path $work 'cryol-cli.exe'),'./cmd/cryol-cli')
                Invoke-Native 'go.exe' @('build','-buildvcs=false','-trimpath','-o',(Join-Path $work 'cryol-server.exe'),'./cmd/cryol-server')
            } finally { Pop-Location }
            Build-CryolAgentDownloads $stage (Join-Path $work 'agents')
        } finally { Pop-Location }
        if (!(Test-Path -LiteralPath (Join-Path $stage 'apps/web/dist/index.html'))) { throw 'Built frontend is missing.' }
        # Detect edits made while builds were running; never stash or reset user work.
        if ((Invoke-UpdateGit $root @('status','--porcelain','--untracked-files=all')) -or (Invoke-UpdateGit $root @('rev-parse','HEAD')) -ne $oldCommit -or (Get-FileHash -LiteralPath (Join-Path $root '.env')).Hash -ne $environmentHash) { throw 'The installation source or configuration changed during build. Update cancelled before stopping Cryol.' }
        $backup = Join-Path $work 'backup'
        New-Item -ItemType Directory -Path $backup | Out-Null
        Copy-Item -LiteralPath (Join-Path $root '.env') -Destination (Join-Path $backup '.env')
        foreach ($file in @('cryol-server.exe','cryol-cli.exe','Start-Cryol.ps1','runtime-paths.json','installed-version.json')) { if (Test-Path -LiteralPath (Join-Path $local $file)) { Copy-Item -LiteralPath (Join-Path $local $file) -Destination $backup } }
        if (Test-Path -LiteralPath $web) { Copy-Item -LiteralPath $web -Destination (Join-Path $backup 'web') -Recurse }
        if (Test-Path -LiteralPath $downloads) { Copy-Item -LiteralPath $downloads -Destination (Join-Path $backup 'agents') -Recurse }
        $state = [ordered]@{ phase='prepared'; oldCommit=$oldCommit; newCommit=$target; databaseVersion=$version; installationId=$identity; backup=$backup; web=$web; downloads=$downloads }
        $state | ConvertTo-Json | Set-Content -LiteralPath $journal -Encoding UTF8
        if ($oldRunning) {
            $owner.Refresh()
            if ($owner.HasExited -or (Get-Process -Id $owner.Id).Path -ne $server) { throw 'The server process changed during the update. No replacement process was stopped.' }
            Write-Host 'Builds passed. Stopping this installation for backup and migration...'
            Stop-Process -Id $owner.Id
            Wait-Process -Id $owner.Id -Timeout 20 -ErrorAction SilentlyContinue
            if (Get-Process -Id $owner.Id -ErrorAction SilentlyContinue) { throw 'Existing server did not stop.' }
            $stopped = $true
        }
        foreach ($agent in $agents) {
            if ((Get-Process -Id $agent.Id).Path -ne $agent.Executable) { throw 'Local agent process changed during build.' }
            Stop-Process -Id $agent.Id
            $stoppedAgents += $agent
            Wait-Process -Id $agent.Id -Timeout 20 -ErrorAction SilentlyContinue
            if (Get-Process -Id $agent.Id -ErrorAction SilentlyContinue) { throw 'Local agent did not stop.' }
        }
        Backup-UpdateDatabase $db $PostgresBin (Join-Path $backup 'database.dump')
        $state.phase='backed-up'; $state | ConvertTo-Json | Set-Content -LiteralPath $journal -Encoding UTF8
        Write-Host "Verified database backup: $backup"
        # Fast-forward only. Never reset, force checkout, merge divergent work, or pull secrets.
        Invoke-UpdateGit $root @('merge','--ff-only',$target) | Out-Null
        $migrationStarted = $true
        $state.phase='migrating'; $state | ConvertTo-Json | Set-Content -LiteralPath $journal -Encoding UTF8
        Invoke-Native (Join-Path $work 'cryol-cli.exe') @('migrate')
        Invoke-Native (Join-Path $work 'cryol-cli.exe') @('schema-check')
        if ((Invoke-UpdateSql $db $PostgresBin 'SELECT id FROM installation_info WHERE singleton;') -ne $identity) { throw 'Database installation identity changed unexpectedly.' }
        $env:CRYOL_DATABASE_URL=Set-UpdateRuntimeRole $db $PostgresBin $local $identity
        $state.phase='deploying'; $state | ConvertTo-Json | Set-Content -LiteralPath $journal -Encoding UTF8
        Copy-Item -LiteralPath (Join-Path $work 'cryol-server.exe') -Destination $server -Force
        Copy-Item -LiteralPath (Join-Path $work 'cryol-cli.exe') -Destination $cli -Force
        # Replace complete generated trees so obsolete hashed assets are not retained.
        foreach ($pair in @(@{Source=(Join-Path $stage 'apps/web/dist'); Target=$web},@{Source=(Join-Path $work 'agents'); Target=$downloads})) {
            Assert-ManagedPath $root $pair.Target | Out-Null
            if (Test-Path -LiteralPath $pair.Target) { Remove-Item -LiteralPath $pair.Target -Recurse -Force }
            Copy-Item -LiteralPath $pair.Source -Destination $pair.Target -Recurse
        }
        $env:CRYOL_WEB_DIR = $web
        $env:CRYOL_AGENT_DOWNLOAD_DIR = $downloads
        # Keep the original environment file byte-for-byte; persist only generated paths separately.
        @{web=$web; downloads=$downloads} | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $local 'runtime-paths.json') -Encoding UTF8
        Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'Start-UpdatedCryol.ps1') -Destination (Join-Path $local 'Start-Cryol.ps1') -Force
        $newProcess = Start-Process -FilePath $server -WorkingDirectory $root -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $work 'server.out.log') -RedirectStandardError (Join-Path $work 'server.err.log')
        Wait-UpdateReady $newProcess $url
        Restart-LocalUpdateAgents $stoppedAgents $root $work
        $stoppedAgents = @()
        $state.phase='ready'; $state | ConvertTo-Json | Set-Content -LiteralPath $journal -Encoding UTF8
        $state | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $local 'installed-version.json') -Encoding UTF8
        Write-Host "UPDATE COMPLETE: $url`nVersion: $target`nBackup and logs: $work`nExisting accounts, assignments, tags, history, and SSO configuration preserved."
        if (!$NoBrowser) { Start-Process $url; Read-Host 'Press Enter to close' | Out-Null }
    } catch {
        if ($newProcess -and !$newProcess.HasExited) { Stop-Process -Id $newProcess.Id -ErrorAction SilentlyContinue }
        if ($migrationStarted) {
            Write-Warning "Update did not finish after migration began. Server left stopped to prevent an incompatible old binary using a newer schema. Backup, status.json and logs: $work . Resolve and rerun; database restoration is an explicit operator action."
        } elseif ($stopped -and $oldRunning) {
            Start-Process -FilePath $server -WorkingDirectory $root -WindowStyle Hidden -RedirectStandardOutput (Join-Path $work 'previous.out.log') -RedirectStandardError (Join-Path $work 'previous.err.log') | Out-Null
            Write-Warning 'Update failed before migration; the previous server was restarted.'
        }
        if (!$migrationStarted -and $stoppedAgents.Count) { Restart-LocalUpdateAgents $stoppedAgents $root $work }
        throw
    } finally { if ($transcribing) { Stop-Transcript | Out-Null }; if ($lock) { $lock.Dispose() } }
}
if ($MyInvocation.InvocationName -ne '.') {
    try { Start-CryolUpdate } catch { Write-Error $_; exit 1 }
}
