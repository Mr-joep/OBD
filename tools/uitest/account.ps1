param($tag='account')
# The introduction of a new user, up to a sent scan. Start the program with
# CANMON_TEST_SERVER set to a website on this PC, such as http://127.0.0.1:18080.
# UITEST_APPROVE is a command that approves the code (its last argument) there.
[Console]::OutputEncoding=[Text.Encoding]::UTF8
. "$PSScriptRoot\ui.ps1"
$V=[Windows.Automation.ValuePattern]::Pattern
function Text-In($id){ $x=Find-Id $id; if($x){ (@($x.FindAll($T::Descendants,[Windows.Automation.Condition]::TrueCondition)|ForEach-Object{$_.Current.Name}|Where-Object{$_})|Select-Object -Unique) -join ' | ' } }
function Wait-Text($id,$like,$sec=20){ $e=(Get-Date).AddSeconds($sec); while((Get-Date) -lt $e){ $x=Text-In $id; if($x -match $like){ return $x }; Start-Sleep -Milliseconds 250 }; "TIMEOUT: no '$like' in $id, but: $(Text-In $id)" }
if(-not (Find-Id 'welcome-next')){ Go-To 'tile-settings'; Press-Id 'welcome-again' }
"1: $(Text-In 'welcome')"; Save-Shot "$tag-1"
Press-Id 'welcome-next'; Start-Sleep -Milliseconds 400
$r=(Find-Id 'welcome-sources').FindAll($T::Descendants,(New-Object Windows.Automation.PropertyCondition($A::ControlTypeProperty,[Windows.Automation.ControlType]::RadioButton)))|Where-Object{$_.Current.Name -like '*engine idling*'}
$r.GetCurrentPattern([Windows.Automation.SelectionItemPattern]::Pattern).Select(); Start-Sleep -Milliseconds 300; Save-Shot "$tag-2"
Press-Id 'welcome-next'; Press-Id 'welcome-login'; $w=Wait-Text 'welcome' '[B-Z]{4}-[B-Z]{4}'
if($w -match '([B-Z]{4}-[B-Z]{4})'){ $code=$Matches[1]; "code: $code"; Save-Shot "$tag-3"; Invoke-Expression "$env:UITEST_APPROVE $code" } else { $w }
"3: $(Wait-Text 'welcome' 'Logged in as' 15)"
Press-Id 'welcome-next'; Press-Id 'welcome-connect'; [void](Wait-Id 'welcome-save-car' 20)
(Find-Id 'welcome-car-name').GetCurrentPattern($V).SetValue('My test Golf'); Save-Shot "$tag-4"
Press-Id 'welcome-save-car'; "4: $(Wait-Text 'welcome' 'Saved')"
Press-Id 'welcome-next'; Save-Shot "$tag-5"; Press-Id 'welcome-next'
"car tab: $(Text-In 'car')"
Press-Id 'tab-diagnose'; Press-Id 'faults'; [void](Wait-Id 'fault-list' 40)
Press-Id 'tab-scan'; (Wait-Id 'scan-parked').GetCurrentPattern([Windows.Automation.TogglePattern]::Pattern).Toggle(); Start-Sleep -Milliseconds 300
(Find-Id 'scan-quick').GetCurrentPattern([Windows.Automation.SelectionItemPattern]::Pattern).Select(); Press-Id 'scan-idle'; Start-Sleep -Milliseconds 800
$e=(Get-Date).AddSeconds(30); while((Get-Date) -lt $e){ $x=Find-Id 'scan-send'; if($x -and $x.Current.IsEnabled){break}; Start-Sleep -Milliseconds 300 }
Press-Id 'scan-send'; Start-Sleep 1; "send button: $((Find-Id 'scan-send').Current.Name)"; Press-Id 'scan-send'; "scan: $(Wait-Text 'scan-saved' 'Sent' 15)"; Save-Shot "$tag-6"
Go-To 'tile-garage'; Start-Sleep 2; "account: $(Text-In 'account')"; Save-Shot "$tag-7"
