#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$Root)
$ErrorActionPreference='Stop'
$registration=Get-Content -LiteralPath (Join-Path $Root 'runtime.json') -Raw -Encoding UTF8 | ConvertFrom-Json
$data=$registration.data
$processFile=Join-Path $data 'managed-processes.json'
if (Test-Path -LiteralPath $processFile) {
    [array]$records=Get-Content -LiteralPath $processFile -Raw -Encoding UTF8 | ConvertFrom-Json
    [array]::Reverse($records)
    foreach ($record in $records) {
        $process=Get-Process -Id $record.id -ErrorAction SilentlyContinue
        $belongs=$false
        if($process -and $process.Path){
            $prefix=[IO.Path]::GetFullPath($registration.release).TrimEnd('\')+'\'
            $belongs=$process.Path.StartsWith($prefix,[StringComparison]::OrdinalIgnoreCase)
            if(!$belongs -and (Split-Path $process.Path -Leaf) -ieq 'cmd.exe'){
                $command=(Get-CimInstance Win32_Process -Filter ('ProcessId='+$process.Id)).CommandLine
                $belongs=$command -and $command.Contains((Join-Path $data 'keycloak-runtime')+'\')
            }
        }
        if ($belongs -and $process.Path -eq $record.path -and $process.StartTime.ToUniversalTime().Ticks -eq ([DateTimeOffset]::Parse($record.started)).UtcDateTime.Ticks) {
            & taskkill.exe /PID $process.Id /T /F | Out-Null
        }
    }
}
$pgData=Join-Path $data 'postgres'
if (Test-Path -LiteralPath (Join-Path $pgData 'postmaster.pid')) {
    & (Join-Path $registration.release 'runtime/postgres/bin/pg_ctl.exe') -D $pgData -m fast -t 60 stop | Out-Null
}
