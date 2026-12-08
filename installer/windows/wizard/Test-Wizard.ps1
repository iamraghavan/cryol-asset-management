#Requires -Version 5.1
param([string]$Dotnet)
$ErrorActionPreference='Stop'
$root=[IO.Path]::GetFullPath((Join-Path $PSScriptRoot '../../..'))
if(!$Dotnet){$Dotnet=Join-Path $root '.cryol-local/dotnet/dotnet.exe';if(!(Test-Path -LiteralPath $Dotnet)){$Dotnet=(Get-Command dotnet.exe).Source}}
$preview=Join-Path $root '.cryol-local/wizard-accessibility-test'
New-Item -ItemType Directory -Path $preview -Force | Out-Null
# Only this test build runs without elevation. Production retains the original
# requireAdministrator manifest and is built by scripts/build-release.ps1.
$manifest=Join-Path $preview 'test.manifest'
[IO.File]::WriteAllText($manifest,([IO.File]::ReadAllText((Join-Path $PSScriptRoot 'app.manifest')).Replace('requireAdministrator','asInvoker')))
& $Dotnet publish (Join-Path $PSScriptRoot 'CryolSetupWizard.csproj') -c Release -r win-x64 -p:Platform=x64 ('-p:ApplicationManifest='+$manifest) -o (Join-Path $preview 'app')
if($LASTEXITCODE -ne 0){throw 'Wizard accessibility test build failed.'}
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes
function Find-Name($parent,[string]$name){for($attempt=0;$attempt -lt 30;$attempt++){$found=$parent.FindFirst([System.Windows.Automation.TreeScope]::Descendants,[System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::NameProperty,$name));if($found){return $found};Start-Sleep -Milliseconds 100}}
function Invoke-Button($element){if(!$element){throw 'Expected accessible button missing.'};$element.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()}
$process=Start-Process -FilePath (Join-Path $preview 'app/CryolSetupWizard.exe') -WindowStyle Hidden -PassThru
try{
 $window=$null
 for($i=0;$i -lt 45;$i++){
  $process.Refresh();if($process.HasExited){throw ('Wizard exited with code '+$process.ExitCode)}
  if($process.MainWindowHandle -ne 0){$window=[System.Windows.Automation.AutomationElement]::FromHandle($process.MainWindowHandle);break}
  Start-Sleep -Seconds 1
 }
 if(!$window){throw 'No interactive UI Automation window was available.'}
 $transform=$null
 if($window.TryGetCurrentPattern([System.Windows.Automation.TransformPattern]::Pattern,[ref]$transform) -and $transform.Current.CanResize){$transform.Resize(700,800);Start-Sleep -Milliseconds 300}
 if(!(Find-Name $window 'Organization name')){throw 'Organization field lacks an accessible name.'}
 $profile=Find-Name $window 'Install for'
 $profile.GetCurrentPattern([System.Windows.Automation.ExpandCollapsePattern]::Pattern).Expand()
 Start-Sleep -Milliseconds 300
 $client=Find-Name ([System.Windows.Automation.AutomationElement]::RootElement) 'client'
 if(!$client){throw 'Client profile was not accessible.'}
 $client.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
 Invoke-Button (Find-Name $window 'Next');Start-Sleep -Milliseconds 300
 $license=Find-Name $window 'I accept the supplied distribution terms and third-party notices'
 if(!$license){throw 'License acceptance is not accessible.'}
 $license.GetCurrentPattern([System.Windows.Automation.TogglePattern]::Pattern).Toggle()
 Invoke-Button (Find-Name $window 'Next')
 for($i=0;$i -lt 45;$i++){Start-Sleep -Seconds 1;$next=Find-Name $window 'Next';if($next.Current.IsEnabled){break}}
 if(!$next.Current.IsEnabled){throw 'Client requirement validation did not finish.'}
 Invoke-Button $next;Start-Sleep -Milliseconds 300
 if(!(Find-Name $window 'Installation mode')){throw 'Installation mode screen was not reached.'}
 Write-Output 'PASS: native wizard launches, exposes named controls, selects the client profile, accepts the license and completes requirement validation through UI Automation.'
}catch{
 if($window){$buttons=$window.FindAll([System.Windows.Automation.TreeScope]::Descendants,[System.Windows.Automation.PropertyCondition]::new([System.Windows.Automation.AutomationElement]::ControlTypeProperty,[System.Windows.Automation.ControlType]::Button));foreach($button in $buttons){Write-Output ('Accessible button: '+$button.Current.Name)}}
 throw
}finally{if(!$process.HasExited){Stop-Process -Id $process.Id}}
