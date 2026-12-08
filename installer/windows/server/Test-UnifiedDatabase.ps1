#Requires -Version 5.1
param([string]$FixtureDirectory)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
$root=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
if (!$FixtureDirectory) {$FixtureDirectory=(Get-Content (Join-Path $root '.cryol-local/native-test-path.local.txt') -Raw).Trim()}
$credentials=Get-Content (Join-Path $FixtureDirectory 'data/credentials.private.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$pg=Join-Path $root 'dist/Cryol-0.2.0-windows-x64/payload/runtime/postgres/bin'
$suffix=[guid]::NewGuid().ToString('N').Substring(0,12)
$role='cryol_test_'+$suffix
$password=[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')
$cases=@(
 @('CRYOL_TEST_DATABASE_URL','./internal/database','TestInstallationMigration'),
 @('CRYOL_IDENTITY_TEST_DATABASE_URL','./internal/app','TestIdentityAndOrganization'),
 @('CRYOL_OIDC_TEST_DATABASE_URL','./internal/auth','TestOIDCAccountMapping'),
 @('CRYOL_PERIPHERAL_UPGRADE_TEST_DATABASE_URL','./internal/database','TestPeripheralLineageUpgradePreservesRecords'),
 @('CRYOL_UPGRADE_TEST_DATABASE_URL','./internal/database','TestOrganizationUpgradePreservesLegacyData'),
 @('CRYOL_OPERATIONS_TEST_DATABASE_URL','./internal/app','TestAssetOperationsAndPeripheralHistory'),
 @('CRYOL_CONTEXT_TEST_DATABASE_URL','./internal/app','TestEndpointContextAndLiveAlerts'),
 @('CRYOL_TENANCY_TEST_DATABASE_URL','./internal/app','TestOrganizationIsolation')
)
function Admin([string]$query) {
 $env:PGPASSWORD=$credentials.postgresPassword
 $query | & (Join-Path $pg 'psql.exe') -X -w -h 127.0.0.1 -p 15432 -U cryol_admin -d postgres -v ON_ERROR_STOP=1 -f - | Out-Null
 if ($LASTEXITCODE -ne 0){throw 'Disposable database administration failed.'}
}
$databases=@()
Push-Location (Join-Path $root 'apps/server')
try {
 Admin "CREATE ROLE $role LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS PASSWORD '$password';"
 for($i=0;$i -lt $cases.Count;$i++) {
  $case=$cases[$i];$db='cryol_test_'+$suffix+'_'+$i;$databases+=$db
  Admin "CREATE DATABASE $db OWNER $role;"
  [Environment]::SetEnvironmentVariable($case[0],('postgres://'+$role+':'+$password+'@127.0.0.1:15432/'+$db+'?sslmode=disable'),'Process')
  try {
   & go test $case[1] -run ('^'+$case[2]+'$') -count=1 -v
   if ($LASTEXITCODE -ne 0){throw ('Integration check failed: '+$case[2])}
  }finally{[Environment]::SetEnvironmentVariable($case[0],$null,'Process')}
 }
 Write-Output 'PASS: both upgrade lineages, restricted database roles, custody, endpoint history and tenant isolation.'
}finally {
 foreach($db in $databases) {if($db -notmatch '^cryol_test_[0-9a-f]{12}_[0-9]+$'){throw 'Unsafe test cleanup target.'};Admin "DROP DATABASE IF EXISTS $db WITH (FORCE);"}
 Admin "DROP ROLE IF EXISTS $role;"
 Remove-Item Env:PGPASSWORD -ErrorAction SilentlyContinue
 Pop-Location
}
