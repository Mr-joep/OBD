Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes,System.Drawing
Add-Type @'
using System; using System.Runtime.InteropServices;
public static class W { [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h, IntPtr dc, uint f);
[DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
[DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h, out R r); public struct R { public int L,T,Rt,B; } }
'@
[void][W]::SetProcessDPIAware()
$A=[Windows.Automation.AutomationElement]; $T=[Windows.Automation.TreeScope]
# UITEST_PID picks one program; otherwise the copy with the test name.
$proc=if($env:UITEST_PID){Get-Process -Id $env:UITEST_PID -ErrorAction Stop}else{Get-Process CANMonitorTest -ErrorAction Stop | Select-Object -First 1}
$shots=if($env:UITEST_SHOTS){$env:UITEST_SHOTS}else{$env:TEMP}
$root=$A::FromHandle($proc.MainWindowHandle)
function Find-Id($id){ $root.FindFirst($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::AutomationIdProperty,$id))) }
function Wait-Id($id,$sec=15){ $e=(Get-Date).AddSeconds($sec); while((Get-Date) -lt $e){ $x=Find-Id $id; if($x){return $x}; Start-Sleep -Milliseconds 150 }; "TIMEOUT waiting for $id" | Out-Host }
function Press-Id($id){ $x=Wait-Id $id; if(-not $x){return}; if(-not $x.Current.IsEnabled){"DISABLED: $id"|Out-Host;return}
  $p=$null; if($x.TryGetCurrentPattern([Windows.Automation.InvokePattern]::Pattern,[ref]$p)){$p.Invoke()} elseif($x.TryGetCurrentPattern([Windows.Automation.TogglePattern]::Pattern,[ref]$p)){$p.Toggle()} else {"no way to press $id"|Out-Host}; Start-Sleep -Milliseconds 300 }
function Go-To($tile){ if(-not (Find-Id $tile)){ Press-Id 'go-home' }; Press-Id $tile }
function Read-Id($id){ $x=Find-Id $id; if(-not $x){return "($id not visible)"}; $c=New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::Text)
  if($x.Current.ControlType.ProgrammaticName -match 'Table|DataGrid'){ $c=New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::DataItem) }
  ($x.FindAll($T::Descendants,$c) | ForEach-Object {$_.Current.Name}) -join ' | ' }
function Get-Items($id,$type){ $x=Wait-Id $id; if($x){ $x.FindAll($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::$type))) } }
function Save-Shot($f){ $r=New-Object W+R; [void][W]::GetWindowRect($proc.MainWindowHandle,[ref]$r); $b=New-Object Drawing.Bitmap(($r.Rt-$r.L),($r.B-$r.T)); $g=[Drawing.Graphics]::FromImage($b); $h=$g.GetHdc(); [void][W]::PrintWindow($proc.MainWindowHandle,$h,2); $g.ReleaseHdc($h); $b.Save("$shots\$f.png"); $b.Dispose() }
