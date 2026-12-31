# Testing the real window

Windows UI Automation from PowerShell. HTML ids are the automation ids.

1. Build a copy under another name, so your own settings stay untouched. **Put it in the temporary folder, never in the project**, and remove it afterwards, also `%APPDATA%\CANMonitorTest.exe`:
   `go build -tags desktop,production -ldflags "-s -w -H windowsgui" -o "$env:TEMP\CANMonitorTest.exe" .`
2. Start it, and optionally set `UITEST_PID` (which program) and `UITEST_SHOTS` (folder for screenshots, normally the temporary folder).
3. Turn on **Settings → Developer mode** once; without it the simulated cars are not in the list.
4. Run a script:

| Script | What it does |
|---|---|
| `ui.ps1` | Shared functions; the others load it |
| `mouse.ps1 "*Honda*"` | Chooses a source with real mouse clicks |
| `car.ps1 <name>` | Connects, reads all values, then a few, then the faults |
| `play.ps1 <file> <name> <seconds>` | Opens a recording through the file dialog |
| `scan.ps1 <name>` | Scans the connected car and saves the file |
| `account.ps1 <name>` | Goes through the introduction, logs in at a website on this PC, saves a car and sends a scan |

Close the window normally afterwards. After a hard stop, the browser part of the program can keep its files locked, and the next start then fails.

PowerShell sees no difference between `$t` and `$T`.
