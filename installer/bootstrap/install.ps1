#Requires -Version 5.1
param([Parameter(Mandatory=$true)][Uri]$ReleaseUrl,[Parameter(Mandatory=$true)][ValidatePattern('^[0-9a-fA-F]{64}$')][string]$Sha256,[string]$ConfigPath)
$ErrorActionPreference='Stop'
if ($ReleaseUrl.Scheme -ne 'https' -or $ReleaseUrl.UserInfo) {throw 'Use an HTTPS release URL without embedded credentials.'}
$folder=Join-Path ([IO.Path]::GetTempPath()) ('CryolSetup-'+[guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $folder | Out-Null
try {
 $exe=Join-Path $folder 'CryolSetup.exe'
 Invoke-WebRequest -UseBasicParsing -Uri $ReleaseUrl -OutFile $exe
 if ((Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash -ne $Sha256) {throw 'Release checksum mismatch.'}
 $arguments=@()
 if($ConfigPath){$resolved=(Resolve-Path -LiteralPath $ConfigPath).Path;if($resolved.Contains('"')){throw 'Invalid configuration path.'};$arguments=@('--silent',('"'+$resolved+'"'))}
 $process=Start-Process -FilePath $exe -ArgumentList $arguments -Verb RunAs -PassThru -Wait
 if($process.ExitCode -notin @(0,3010)){throw ('Setup failed with exit code '+$process.ExitCode)}
}finally{
 $full=[IO.Path]::GetFullPath($folder)
 $allowed=[IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd('\')+'\'
 if(!$full.StartsWith($allowed,[StringComparison]::OrdinalIgnoreCase) -or (Split-Path $full -Leaf) -notmatch '^CryolSetup-[0-9a-f]{32}$'){throw 'Invalid temporary cleanup path.'}
 Remove-Item -LiteralPath $full -Recurse -Force
}
