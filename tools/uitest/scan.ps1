param($tag='scan',$button='scan-off',$level='scan-normal',[switch]$pause,[switch]$save)
# Does one round in the tab Scan car. Connect first, with mouse.ps1 and "start".
[Console]::OutputEncoding=[Text.Encoding]::UTF8
. "$PSScriptRoot\ui.ps1"
function Say($id){ $x=Find-Id $id; if($x){ (@($x.FindAll($T::Children,[Windows.Automation.Condition]::TrueCondition)|ForEach-Object{$_.Current.Name})|Select-Object -Unique) -join '' } }
function Fill($id,$v){ (Wait-Id $id).GetCurrentPattern([Windows.Automation.ValuePattern]::Pattern).SetValue($v) }
function Wait-Done($sec){ $end=(Get-Date).AddSeconds($sec); while((Get-Date) -lt $end){ $p=Find-Id 'scan-pause'; if(-not $p -or -not $p.Current.IsEnabled){ return $true }; Start-Sleep -Milliseconds 250 }; "still running after $sec s: $(Say 'scan-status')"|Out-Host; return $false }
if(-not (Find-Id 'start')){ Go-To 'tile-live' }
$conn=Find-Id 'start'; if($conn.Current.Name -eq 'Connect'){ Press-Id 'start'; Start-Sleep -Milliseconds 1500 }
Press-Id 'tab-scan'; [void](Wait-Id 'scan-parked')
$box=(Find-Id 'scan-parked').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern)
if($box.Current.ToggleState -ne 'On'){ "start button without the tick: enabled=$((Find-Id $button).Current.IsEnabled)"; $box.Toggle(); Start-Sleep -Milliseconds 300 }
$pick=Find-Id $level; if($pick.Current.IsEnabled){ $pick.GetCurrentPattern([Windows.Automation.SelectionItemPattern]::Pattern).Select() }
$sw=[Diagnostics.Stopwatch]::StartNew(); Press-Id $button; Start-Sleep -Milliseconds 1500
"running: $(Say 'scan-status') | $(Say 'scan-left')"
if($pause){ Start-Sleep 2; Save-Shot "$tag-busy"; Press-Id 'scan-pause'; [void](Wait-Done 10); "paused: $(Say 'scan-status') | $(Say "$button-state")"; Press-Id 'scan-continue' }
[void](Wait-Done 60)
"after $([int]$sw.Elapsed.TotalSeconds) s: $(Say 'scan-status') | off: $(Say 'scan-off-state') | idle: $(Say 'scan-idle-state')"
if($save){ Fill 'scan-odometer' '123456'; Fill 'scan-coolant' '90'; Fill 'scan-notes' 'tested by script, WVWZZZAUZJW274913'
  Press-Id 'scan-preview'; Start-Sleep 1; "preview: $(Say 'scan-hidden')"; "table: $(Read-Id 'scan-table')"; Press-Id 'scan-save'; Start-Sleep 1; "saved: $(Say 'scan-saved')" }
Save-Shot $tag
