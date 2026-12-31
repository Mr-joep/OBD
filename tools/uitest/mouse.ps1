param($likes,$box='source')
[Console]::OutputEncoding=[Text.Encoding]::UTF8
. "$PSScriptRoot\ui.ps1"
Add-Type 'using System; using System.Runtime.InteropServices; public static class M { [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow(); [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h); [DllImport("user32.dll")] public static extern bool SetCursorPos(int x,int y); [DllImport("user32.dll")] public static extern void mouse_event(uint f,uint x,uint y,uint d,UIntPtr e); }'
function Click-At($r){ [void][M]::SetCursorPos([int]($r.X+$r.Width/2),[int]($r.Y+$r.Height/2)); Start-Sleep -Milliseconds 150; [M]::mouse_event(2,0,0,0,[UIntPtr]::Zero); Start-Sleep -Milliseconds 60; [M]::mouse_event(4,0,0,0,[UIntPtr]::Zero) }
if($box -eq 'source' -and -not (Find-Id 'source')){ Go-To 'tile-live' }
foreach($like in $likes -split ';'){
  [void][M]::SetForegroundWindow($proc.MainWindowHandle); Start-Sleep -Milliseconds 200
  if([M]::GetForegroundWindow() -ne $proc.MainWindowHandle){ 'app is not in front, not clicking'; exit 1 }
  Click-At (Find-Id $box).Current.BoundingRectangle; Start-Sleep -Milliseconds 700
  $h=$root.FindAll($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::ListItem)))|Where-Object{$_.Current.Name -like $like}|Select-Object -First 1
  $r=$h.Current.BoundingRectangle; "item at $r"
  if($r.Width -gt 0 -and -not $r.IsEmpty){ Click-At $r }; Start-Sleep -Milliseconds 600
  $v=(Find-Id $box).GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).Current.Value
  "$v | listen only: $($l=Find-Id 'listen'; if($l){$l.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern).Current.ToggleState}else{'not shown'})"
  if($v -notlike $like){ Save-Shot 'mouse-fail'; exit 1 } }
