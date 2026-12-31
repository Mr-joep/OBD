param($tag,$secs=6)
[Console]::OutputEncoding=[Text.Encoding]::UTF8
. "$PSScriptRoot\ui.ps1"
function Say($id){ $x=Find-Id $id; if($x){ (@($x.FindAll($T::Children,[Windows.Automation.Condition]::TrueCondition)|ForEach-Object{$_.Current.Name})|Select-Object -Unique) -join '' } }
function Rows($id,$n){ $c=@((Find-Id $id).FindAll($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::DataItem)))|ForEach-Object{$_.Current.Name}|Where-Object{$_ -ne ''}); $c -join ' | ' }
if(-not (Find-Id 'start')){ Go-To 'tile-live' }
$sw=[Diagnostics.Stopwatch]::StartNew(); Press-Id 'start'; if(-not (Wait-Id 'car-info' 45)){ "failed: $(Say 'status') / $(Say 'car-status')"; Save-Shot "$tag-fail"; Press-Id 'start'; exit 1 }
"after $($sw.ElapsedMilliseconds) ms: $(Say 'car-info')"; "note: $(Say 'car-note')"
Press-Id 'choose'; [void](Wait-Id 'picker-ok'); Press-Id 'picker-all'; Start-Sleep -Milliseconds 300; "all: $(Say 'picker-count')"; Press-Id 'picker-ok'; Start-Sleep $secs
"rate: $(Say 'rate'); problem: '$(Say 'car-status')'"; Rows 'values'
Press-Id 'choose'; [void](Wait-Id 'picker-ok'); Press-Id 'picker-none'
foreach($b in (Find-Id 'picker').FindAll($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::CheckBox)))){ if($b.Current.Name -match '^(Engine speed|Battery charge|Boost pressure|AdBlue in|Particulate filter soot, m|Fuel rail pressure, m|Oil temperature .PSA|Coolant temperature .PSA|Turbo vane position %)'){ $b.GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern).Toggle() } }
Press-Id 'picker-ok'; Start-Sleep 4; "few: $(Say 'rate')"; Save-Shot "$tag-few"
Press-Id 'tab-diagnose'; Press-Id 'faults'; [void](Wait-Id 'fault-list' 15); "FAULTS: $(Rows 'fault-list')"; "problem: '$(Say 'car-status')'"
Press-Id 'tab-car'; Press-Id 'live'; Press-Id 'start'
