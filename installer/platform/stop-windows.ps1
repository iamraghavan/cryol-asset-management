#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$Root)
$ErrorActionPreference='Stop'
$registration=Get-Content -LiteralPath (Join-Path $Root 'runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$data=$registration.data
$processFile=Join-Path $data 'managed-processes.json'
if (Test-Path -LiteralPath $processFile) {
    $records=@(Get-Content -LiteralPath $processFile -Raw -Encoding UTF8 | ConvertFrom-Json)
    [array]::Reverse($records)
    foreach ($record in $records) {
        $process=Get-Process -Id $record.id -ErrorAction SilentlyContinue
        if ($process -and $process.Path -eq $record.path -and $process.StartTime.ToUniversalTime().ToString('o') -eq $record.started) {
            & taskkill.exe /PID $process.Id /T /F | Out-Null
        }
    }
}
$pgData=Join-Path $data 'postgres'
if (Test-Path -LiteralPath (Join-Path $pgData 'postmaster.pid')) {
    & (Join-Path $registration.release 'runtime/postgres/bin/pg_ctl.exe') -D $pgData -m fast -t 60 stop | Out-Null
}
