param($file,$tag,$wait)
[Console]::OutputEncoding=[Text.Encoding]::UTF8
. "$PSScriptRoot\ui.ps1"
function Say($id){ $x=Find-Id $id; if($x){ (@($x.FindAll($T::Children,[Windows.Automation.Condition]::TrueCondition)|ForEach-Object{$_.Current.Name})|Select-Object -Unique) -join ' ' } }
function By($id,$ct){ New-Object Windows.Automation.AndCondition((New-Object Windows.Automation.PropertyCondition($A::AutomationIdProperty,$id)),(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,$ct))) }
Add-Type -AssemblyName System.Windows.Forms
Add-Type 'using System; using System.Text; using System.Runtime.InteropServices; public static class D { [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow(); [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h); [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr h,out uint p); [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr h,StringBuilder s,int n); [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr h,StringBuilder s,int n); public static string Front(){ var h=GetForegroundWindow(); uint p; GetWindowThreadProcessId(h,out p); var a=new StringBuilder(99); var b=new StringBuilder(99); GetClassName(h,a,99); GetWindowText(h,b,99); return p+"|"+a+"|"+b; } }'
function Open-Dialog { [void][D]::SetForegroundWindow($proc.MainWindowHandle); Start-Sleep -Milliseconds 200; if(-not (Find-Id 'open')){ Go-To 'tile-recordings' }; $o=Find-Id 'open'; $q=$o.GetCurrentPattern([Windows.Automation.InvokePattern]::Pattern); $q.Invoke(); if($tag -eq 'csv'){ try{$q.Invoke()}catch{} }
 foreach($n in 1..25){ if([D]::Front() -eq "$($proc.Id)|#32770|Open a recording"){ Start-Sleep -Milliseconds 500; return $true }; Start-Sleep -Milliseconds 200 }; "dialog not in front: $([D]::Front())"|Out-Host; return $false }
if($tag -eq 'csv'){ if(-not (Open-Dialog)){exit 1}; [Windows.Forms.SendKeys]::SendWait('{ESC}'); Start-Sleep -Milliseconds 700; "cancelled: $([D]::Front()) | $(Say 'status')" }
if(-not (Open-Dialog)){exit 1}
[Windows.Forms.SendKeys]::SendWait($file+'{ENTER}')
Start-Sleep -Milliseconds 1200
"playing: $((Find-Id 'start').Current.Name) | $(Say 'status') | $(Say 'rate') | live button on: $($x=Find-Id 'live'; if($x){$x.Current.IsEnabled})"
Save-Shot "$tag-mid"; Start-Sleep $wait
"later: $((Find-Id 'start').Current.Name) | $(Say 'status') | $(Say 'rate') | $(Say 'counts') $((Find-Id 'counts').Current.Name)"; Save-Shot "$tag-end"
