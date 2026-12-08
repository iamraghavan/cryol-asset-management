# Generated-runtime launcher; .env and the database are owned by the installation.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
foreach ($line in [IO.File]::ReadAllLines((Join-Path $root '.env'))) {
    if ($line -match '^\s*(CRYOL_[A-Z0-9_]+)\s*=(.*)$') {
        $key = $Matches[1]; $value = $Matches[2].Trim()
        if ($value.Length -ge 2 -and (($value.StartsWith("'") -and $value.EndsWith("'")) -or ($value.StartsWith('"') -and $value.EndsWith('"')))) { $value = $value.Substring(1,$value.Length-2) }
        [Environment]::SetEnvironmentVariable($key,$value,'Process')
    }
}
$paths = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'runtime-paths.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$env:CRYOL_WEB_DIR = $paths.web
$env:CRYOL_AGENT_DOWNLOAD_DIR = $paths.downloads
$runtimeDatabase=Join-Path $PSScriptRoot 'runtime-database.private.json'
if(Test-Path -LiteralPath $runtimeDatabase){$env:CRYOL_DATABASE_URL=(Get-Content -LiteralPath $runtimeDatabase -Raw -Encoding UTF8 | ConvertFrom-Json).databaseUrl}
Set-Location -LiteralPath $root
& (Join-Path $PSScriptRoot 'cryol-server.exe')
exit $LASTEXITCODE
