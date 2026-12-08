#Requires -Version 5.1
param([string]$FixtureDirectory)
$ErrorActionPreference='Stop'
$project=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
if(!$FixtureDirectory){$FixtureDirectory=(Get-Content (Join-Path $project '.cryol-local/native-test-path.local.txt') -Raw).Trim()}
$credentials=Get-Content (Join-Path $FixtureDirectory 'data/credentials.private.json') -Raw -Encoding UTF8 | ConvertFrom-Json
. (Join-Path $PSScriptRoot 'Update-Cryol.ps1') -ProjectPath $project -NoBrowser
$testId=[guid]::NewGuid().ToString('N')
$testRoot=Join-Path $project ('.cryol-local/updater-role-test-'+$testId)
New-Item -ItemType Directory -Path $testRoot -Force | Out-Null
$database='cryol_role_'+$testId
$bin=Join-Path $project 'dist/Cryol-0.2.0-windows-x64/payload/runtime/postgres/bin'
$admin=Get-UpdateDatabase ('postgres://cryol_admin:'+$credentials.postgresPassword+'@127.0.0.1:15432/postgres?sslmode=disable')
$created=$false;$role=$null
try{
 Invoke-UpdateSql $admin $bin "CREATE DATABASE $database" | Out-Null;$created=$true
 $env:CRYOL_DATABASE_URL='postgres://cryol_admin:'+$credentials.postgresPassword+'@127.0.0.1:15432/'+$database+'?sslmode=disable'
 $db=Get-UpdateDatabase $env:CRYOL_DATABASE_URL
 Invoke-Native (Join-Path $project 'dist/Cryol-0.2.0-windows-x64/payload/bin/cryol-cli.exe') @('migrate') | Out-Null
 $installation=Invoke-UpdateSql $db $bin 'SELECT id FROM installation_info'
 $runtime=Set-UpdateRuntimeRole $db $bin $testRoot $installation
 $runtimeDb=Get-UpdateDatabase $runtime;$role=$runtimeDb.User
 if((Invoke-UpdateSql $runtimeDb $bin 'SELECT rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname=current_user') -ne 'f'){throw 'Runtime role can bypass tenant boundaries.'}
 if((Set-UpdateRuntimeRole $db $bin $testRoot $installation) -cne $runtime){throw 'Repair changed the runtime credentials.'}
 if((Invoke-UpdateSql $runtimeDb $bin "SELECT has_table_privilege(current_user,'asset','SELECT') AND has_table_privilege(current_user,'asset','UPDATE')") -ne 't'){throw 'Runtime asset privileges missing.'}
 Write-Output 'PASS: legacy updater creates a restricted runtime role, grants application access and preserves credentials on repair.'
}finally{
 if($created){Invoke-UpdateSql $admin $bin "DROP DATABASE $database WITH (FORCE)" | Out-Null}
 if($role){if($role -notmatch '^cryol_runtime_[0-9a-f]{12}$'){throw 'Unexpected test role.'};Invoke-UpdateSql $admin $bin "DROP ROLE $role" | Out-Null}
 Remove-Item Env:CRYOL_DATABASE_URL -ErrorAction SilentlyContinue
}
