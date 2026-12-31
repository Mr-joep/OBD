# CAN Monitor

A Windows desktop app, written in Go, that shows and saves live data from a car through the OBD2 port. It works with a USB-CAN adapter or an ELM327.

The app reads. The only thing it can change is clearing the fault codes of the engine, and it asks first. It has no function to change settings or flash a control unit.

- [FEATURES.md](FEATURES.md): what works now and what is being worked on
- [ROADMAP.md](ROADMAP.md): the whole plan; [PLAN.md](PLAN.md): what is still open for reading cars
- [CONTRIBUTING.md](CONTRIBUTING.md): how to help, for example with a scan of your car

> **Status:** live values, ECU info and reading fault codes work on a real car with a Bluetooth ELM327, tested with the engine idling. That car had no fault codes. Live values and fault codes also work on a Honda Civic Hybrid and an Opel Vivaro 2023 diesel. CAN adapters are only tested with the simulated cars.

## What you need

- Windows 10 or 11 with the WebView2 runtime (included in Windows 11)
- One of these adapters:

| Adapter | Use it for |
|---|---|
| DSD TECH SH-C31G, or another CAN adapter with `candleLight` firmware | Everything, including raw CAN traffic. **Recommended.** |
| CAN adapter with `slcan` firmware | The same, but Listen only may not be truly silent |
| ELM327, classic Bluetooth or USB | Live values, fault codes and ECU info |

ELM327 adapters with Wi-Fi or Bluetooth LE ("BLE", "for iPhone") are not supported.

No adapter yet? Turn on **Settings → Developer mode** and choose one of the simulated cars.

## Installing

Download `CANMonitor-Setup.exe` from [Releases](https://github.com/Mr-joep/OBD/releases/latest). It installs for you only, without an administrator password. Windows may warn about an unknown publisher: press **More info → Run anyway**.

The app looks for a new version when it opens, and updates itself when you say so. You can turn that off in Settings. Making a release: [docs/releasing.md](docs/releasing.md).

## Connecting

### SH-C31G

Use an OBD2 male plug with open wires. No other electronics are needed.

| OBD2 pin | Adapter |
|---|---|
| 6 | CANH |
| 14 | CANL |
| 5 | GND |

- Switch the 120 Ω resistor **off**.
- Find the wires with a multimeter; colours differ per cable.
- Insulate every unused wire separately. **Pin 16 always carries 12 V.**

### ELM327 with Bluetooth

1. Plug it into the car and switch on the ignition.
2. Pair it in the Windows Bluetooth settings. The PIN is often `1234` or `0000`.
3. Close phone apps that use it.

## Using the app

1. Start `CANMonitor.exe`, choose **Live reading**, press **Refresh** and choose the source.
2. For a CAN adapter, keep the bit rate at 500 kbit/s unless you know it is different.
3. Leave **Listen only** on to send nothing. Turn it off to unlock **Car data**.
4. Press **Connect**.
5. To save, press **Start recording**. **Pause** leaves a part out, **Stop recording** completes the file. You can make several recordings while connected.

| Tab | Shows |
|---|---|
| By ID | One line per message ID; changed bytes are orange |
| Trace | Every message, newest first; messages sent by the app are blue |
| Car data | Live values with graphs, fault codes and ECU info |

In **Car data**, press **Choose values…** to pick what to read. Fewer values update faster. Values in the same group are measured at the same moment.

The VAG values come from the public [OBDb](https://github.com/OBDb) lists and were tested on one engine control unit, 05E907309. On others the app shows a warning.

**Seeing no traffic?** Many cars send little to the OBD2 port until something asks for data.

## Recordings

Files are saved in `Documents\CAN Monitor`:

- `.log`: raw CAN traffic in candump format, which SavvyCAN and can-utils also use
- `.csv`: live values, for Excel

**Recordings** on the start screen lists your files and shows them on screen only. Nothing is sent to the car.

Recordings can contain the VIN. Check them before sharing.

## Safety

- Use the app with the car parked, or let a passenger operate it.
- Requests come from a fixed read-only list in `internal/obd/obd.go`.
- Clearing fault codes is apart from that, in `internal/obd/clear.go`. It sends one standard command, only when the car stands still with the engine off, after a backup and your confirmation.
- Locks per adapter are enforced in the program, not only in the window.
- A wrong bit rate can disturb the car's network when Listen only is off, or with `slcan` firmware.

## Building

Needs Go 1.27 or newer. Node.js and a C compiler are not needed.

```powershell
go test ./...
go build -tags desktop,production -ldflags "-s -w -H windowsgui" -o CANMonitor.exe .
```

Close the app before building.

| Path | Contents |
|---|---|
| `main.go`, `app.go`, `values.go` | Window, sessions, locks and the CSV file |
| `frontend/` | The user interface (HTML, CSS, JavaScript) |
| `internal/adapter/` | Finding adapters and deciding what each may do |
| `internal/can/` | CAN adapters and the recording format |
| `internal/obd/` | Requests to the car, for CAN adapters and ELM327 |
| `internal/monitor/` | Moving messages to the screen and the file |
| `internal/sim/` | The simulated cars |
| `internal/account/` | Logging in, saved cars and sending scans |
| `internal/scan/` | Scanning a car, and the [file format](docs/scan-format.md) |
| `docs/cars/` | What was measured on each real car |
| `tools/uitest/` | Scripts that operate the real window |

## Licence

The code is **source available** under the [PolyForm Noncommercial License 1.0.0](LICENSE.md): you may use, change and share it, but not commercially. A garage may not use it for paid work. This is not "open source" in the official meaning.

The car data (the folder `cars/`, and the tables with values and addresses in `internal/obd/`) is licensed under [CC BY-SA 4.0](cars/LICENSE). Parts of it come from [OBDb](https://github.com/OBDb).
