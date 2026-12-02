# Integration flow with real Git, PostgreSQL and server processes; prebuilt artifacts replace network builds.
#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$PostgresBin,
    [Parameter(Mandatory=$true)][int]$Port, [int]$AppPort=18083,
    [string]$User='cryol', [string]$ArtifactDirectory)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
$repository=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
if (!$ArtifactDirectory) { $ArtifactDirectory=Join-Path $repository '.cryol-local' }
$flowAppPort=$AppPort
. (Join-Path $PSScriptRoot 'Update-Cryol.ps1') -PostgresBin $PostgresBin -NoBrowser
$AppPort=$flowAppPort
$password=$env:CRYOL_UPDATE_TEST_PASSWORD
if (!$password) { throw 'Set CRYOL_UPDATE_TEST_PASSWORD for the explicitly selected test PostgreSQL instance.' }
if (Get-NetTCPConnection -LocalPort $AppPort -State Listen -ErrorAction SilentlyContinue) { throw 'Test application port is occupied.' }
$tag=[guid]::NewGuid().ToString('N').Substring(0,12)
$test=Join-Path $repository ".cryol-local/updater-flow-test-$tag"
New-Item -ItemType Directory -Path $test | Out-Null
$author=Join-Path $test 'author'; $installed=Join-Path $test 'installed'; $remote=Join-Path $test 'remote.git'
$dbName='cryol_update_flow_'+$tag
$db=[pscustomobject]@{Host='127.0.0.1'; Port=$Port; User=$User; Password=$password; Database=$dbName}
$oldPassword=$env:PGPASSWORD
$gitEnvironment=@{}
foreach ($key in @('GIT_CONFIG_COUNT','GIT_CONFIG_KEY_0','GIT_CONFIG_VALUE_0')) { $gitEnvironment[$key]=[Environment]::GetEnvironmentVariable($key,'Process') }
$madeDatabase=$false
$native=(Get-Command Invoke-Native).ScriptBlock
$backupCommand=(Get-Command Backup-UpdateDatabase).ScriptBlock
function Assert-UpdateAdministrator { } # Fixture paths and test databases are owned by this test user.
function Ensure-Tools { } # Flow test reuses verified artifacts; prerequisite installation is interactive.
function Build-CryolAgentDownloads {
    param($Root,$Directory)
    New-Item -ItemType Directory -Path $Directory -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $ArtifactDirectory 'agent-downloads/cryol-agent.exe') -Destination $Directory
}
$script:failure='build'
function Invoke-Native {
    param([string]$File,[string[]]$Arguments)
    if ($File -eq 'corepack.cmd') {
        if ($script:failure -eq 'build') { throw 'Simulated dependency/build failure' }
        if ($Arguments -contains 'build') {
            $web=Join-Path (Get-Location).Path 'apps/web/dist'
            New-Item -ItemType Directory -Path $web -Force | Out-Null
            Set-Content -LiteralPath (Join-Path $web 'index.html') -Value '<html><body>Updated test console</body></html>'
        }
        return
    }
    if ($File -eq 'go.exe') {
        if ($Arguments[0] -eq 'build') {
            $output=$Arguments[[array]::IndexOf($Arguments,'-o')+1]
            Copy-Item -LiteralPath (Join-Path $ArtifactDirectory (Split-Path $output -Leaf)) -Destination $output
        }
        return
    }
    if ($script:failure -eq 'migrate' -and $Arguments[0] -eq 'migrate') { throw 'Simulated migration failure' }
    & $native $File $Arguments
}
function Backup-UpdateDatabase {
    param($Db,$Bin,$Path)
    if ($script:failure -eq 'backup') { throw 'Simulated backup failure' }
    & $backupCommand $Db $Bin $Path
}
function Expect-FlowFailure([string]$Message) {
    $failed=$false
    try { Start-CryolUpdate } catch { Write-Host "Expected failure: $($_.Exception.Message)"; $failed=$true }
    if (!$failed) { throw $Message }
}
try {
    $env:PGPASSWORD=$password
    & $native (Join-Path $PostgresBin 'createdb.exe') @('-w','-h','127.0.0.1','-p',"$Port",'-U',$User,$dbName)
    $madeDatabase=$true
    $url='postgres://'+[Uri]::EscapeDataString($User)+':'+[Uri]::EscapeDataString($password)+"@127.0.0.1:$Port/${dbName}?sslmode=disable"
    $env:CRYOL_DATABASE_URL=$url
    & $native (Join-Path $ArtifactDirectory 'cryol-cli.exe') @('migrate')
    Invoke-Native 'git.exe' @('init','--quiet','--initial-branch=main',$author)
    Invoke-UpdateGit $author @('config','user.name','Updater flow test') | Out-Null
    Invoke-UpdateGit $author @('config','user.email','updater-flow@example.invalid') | Out-Null
    New-Item -ItemType Directory -Path (Join-Path $author 'apps/server/migrations') -Force | Out-Null
    Copy-Item -Path (Join-Path $repository 'apps/server/migrations/*.sql') -Destination (Join-Path $author 'apps/server/migrations')
    [IO.File]::WriteAllText((Join-Path $author '.gitignore'),".env`n.cryol-local/`ndist/`n")
    Set-Content -LiteralPath (Join-Path $author 'version.txt') -Value 'old'
    Invoke-UpdateGit $author @('add','.') | Out-Null
    Invoke-UpdateGit $author @('commit','--quiet','-m','old fixture') | Out-Null
    Invoke-Native 'git.exe' @('clone','--bare',$author,$remote)
    Invoke-Native 'git.exe' @('clone',$remote,$installed)
    Set-Content -LiteralPath (Join-Path $author 'version.txt') -Value 'new'
    Invoke-UpdateGit $author @('commit','--quiet','-am','new fixture') | Out-Null
    Invoke-UpdateGit $author @('push',$remote,'main') | Out-Null
    $expected='https://github.com/iamraghavan/cryol-asset-management.git'
    Invoke-UpdateGit $installed @('remote','set-url','origin',$expected) | Out-Null
    $env:GIT_CONFIG_COUNT='1'
    $env:GIT_CONFIG_KEY_0='url.'+([Uri]$remote).AbsoluteUri+'.insteadOf'
    $env:GIT_CONFIG_VALUE_0=$expected
    $runtime=Join-Path $installed '.cryol-local'
    New-Item -ItemType Directory -Path $runtime | Out-Null
    foreach ($file in @('cryol-server.exe','cryol-cli.exe')) { Copy-Item -LiteralPath (Join-Path $ArtifactDirectory $file) -Destination $runtime }
    $environment=Join-Path $installed '.env'
    [IO.File]::WriteAllText($environment,"CRYOL_DATABASE_URL=$url`r`nCRYOL_HTTP_ADDR=127.0.0.1:$AppPort`r`n")
    $originalHash=(Get-FileHash $environment).Hash
    $env:CRYOL_HTTP_ADDR="127.0.0.1:$AppPort"; $env:CRYOL_WEB_DIR=''
    foreach ($key in @('CRYOL_OIDC_ISSUER','CRYOL_OIDC_CLIENT_ID','CRYOL_OIDC_CLIENT_SECRET','CRYOL_OIDC_REDIRECT_URL')) { [Environment]::SetEnvironmentVariable($key,'','Process') }
    $process=Start-Process -FilePath (Join-Path $runtime 'cryol-server.exe') -WorkingDirectory $installed -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $test 'old.out.log') -RedirectStandardError (Join-Path $test 'old.err.log')
    Wait-UpdateReady $process "http://127.0.0.1:$AppPort"
    $ProjectPath=$installed; $Branch='main'; $CheckOnly=$false; $NoBrowser=$true
    Expect-FlowFailure 'Build failure did not stop the update.'
    if ($process.HasExited) { throw 'Build failure stopped the old server.' }
    $script:failure='backup'
    Expect-FlowFailure 'Backup failure did not stop the update.'
    $restarted=Get-Process | Where-Object { $_.Path -eq (Join-Path $runtime 'cryol-server.exe') } | Select-Object -First 1
    Wait-UpdateReady $restarted "http://127.0.0.1:$AppPort"
    if ((Invoke-RestMethod "http://127.0.0.1:$AppPort/api/v1/system/readiness").status -ne 'ready') { throw 'Old server was not restarted after backup failure.' }
    $script:failure='migrate'
    Expect-FlowFailure 'Migration failure did not stop the update.'
    if (Get-NetTCPConnection -LocalPort $AppPort -State Listen -ErrorAction SilentlyContinue) { throw 'Server was running after migration failure.' }
    $script:failure=''
    Start-CryolUpdate
    if ((Get-FileHash $environment).Hash -ne $originalHash) { throw '.env was changed.' }
    if ((Get-Content -LiteralPath (Join-Path $installed 'version.txt')).Trim() -ne 'new') { throw 'Source did not fast-forward.' }
    $state=Get-Content -LiteralPath (Join-Path $runtime 'installed-version.json') -Raw | ConvertFrom-Json
    if ($state.phase -ne 'ready' -or !(Test-Path -LiteralPath (Join-Path $state.backup 'database.dump'))) { throw 'Successful update metadata or backup missing.' }
    if ((Invoke-WebRequest -UseBasicParsing "http://127.0.0.1:$AppPort/").Content -notlike '*Updated test console*') { throw 'Updated frontend was not deployed.' }
    Write-Host 'PASS: real fetch/fast-forward, build failure keeps old server, backup failure restarts old server, migration failure stops server, repair rerun deploys and becomes ready, .env unchanged.'
} finally {
    foreach ($listener in @(Get-NetTCPConnection -LocalPort $AppPort -State Listen -ErrorAction SilentlyContinue)) {
        $owned=Get-Process -Id $listener.OwningProcess
        if ($owned.Path -eq (Join-Path $installed '.cryol-local/cryol-server.exe')) { Stop-Process -Id $owned.Id }
    }
    if ($madeDatabase -and $dbName -match '^cryol_update_flow_[0-9a-f]{12}$') {
        $env:PGPASSWORD=$password
        & (Join-Path $PostgresBin 'dropdb.exe') -w -h 127.0.0.1 -p $Port -U $User --force $dbName
    }
    $env:PGPASSWORD=$oldPassword
    foreach ($key in $gitEnvironment.Keys) { [Environment]::SetEnvironmentVariable($key,$gitEnvironment[$key],'Process') }
    # Retain fixture and logs inside ignored .cryol-local for inspection, never touch the real checkout or database.
    Write-Host "Fixture logs: $test"
}
