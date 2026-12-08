#Requires -Version 5.1
param([Parameter(Mandatory=$true)][string]$Redistributable,[switch]$ProbeOnly)
$ErrorActionPreference='Stop'
try{
 if(!(Test-Path -LiteralPath $Redistributable -PathType Leaf)){throw 'The offline Visual C++ redistributable is missing.'}
 $required=[version](Get-Item -LiteralPath $Redistributable).VersionInfo.ProductVersion
 $runtime=Get-ItemProperty 'HKLM:/SOFTWARE/Microsoft/VisualStudio/14.0/VC/Runtimes/x64' -ErrorAction SilentlyContinue
 if($ProbeOnly){@{required=$required.ToString();installed=$(if($runtime){$runtime.Version}else{''});ready=[bool]($runtime -and $runtime.Installed -eq 1 -and [version]$runtime.Version.TrimStart('v') -ge $required)}|ConvertTo-Json;exit 0}
 if($runtime -and $runtime.Installed -eq 1 -and [version]$runtime.Version.TrimStart('v') -ge $required){Write-Output 'Microsoft Visual C++ runtime is available.';exit 0}
 $signature=Get-AuthenticodeSignature -LiteralPath $Redistributable
 if($signature.Status -ne 'Valid' -or $signature.SignerCertificate.Subject -notmatch '(^|,\s*)CN=Microsoft Corporation(,|$)'){throw 'The Windows prerequisite does not have a valid Microsoft signature.'}
 $principal=[Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())
 if(!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)){throw 'Restart Cryol Setup using Run as administrator to install its Windows prerequisite.'}
 $process=Start-Process -FilePath $Redistributable -ArgumentList @('/install','/quiet','/norestart') -WindowStyle Hidden -Wait -PassThru
 if($process.ExitCode -eq 3010){exit 3010}
 if($process.ExitCode -notin @(0,1638)){throw ('Microsoft runtime setup failed with exit code '+$process.ExitCode)}
 $runtime=Get-ItemProperty 'HKLM:/SOFTWARE/Microsoft/VisualStudio/14.0/VC/Runtimes/x64' -ErrorAction Stop
 if($runtime.Installed -ne 1 -or [version]$runtime.Version.TrimStart('v') -lt $required){throw 'The required Microsoft runtime is not ready.'}
 exit 0
}catch{Write-Error $_.Exception.Message;exit 1}
