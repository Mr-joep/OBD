# Features

Everything under "Supported now" works with the simulated car. On a real car, **live values, ECU info and reading fault codes through a Bluetooth ELM327** are confirmed, with the engine idling. That car had no fault codes. CAN adapters are not tested on a real car yet.

## Supported now

### Per adapter

| Function | CAN adapter, Listen only on | CAN adapter, Listen only off | ELM327 |
|---|---|---|---|
| Raw CAN traffic | Yes | Yes | Locked |
| Live values | Locked | Yes | Yes |
| Fault codes | Locked | Yes | Yes |
| ECU info | Locked | Yes | Yes |

### Start screen

- Six tiles: **Live reading**, **Fault codes**, **Driving screen**, **Recordings**, **Garage** and **Settings**. A connection stays on when you go back to the start screen

### Installing and updating

- Installer in English and Dutch, without an administrator password
- Looks for a new version, shows what is new, and updates itself. It only accepts installers that are signed with our key

### Clearing fault codes

Tested with simulated cars only, **not on a real car yet**.

- The standard OBD2 way, for the engine and gearbox. Codes of ABS, airbag and other control units stay
- Only when the car stands still, the engine is off and the battery has at least 12.0 V
- First a backup in the folder `Fault backups`, with the values at the moment of the fault. No backup, no clearing
- Reads everything again afterwards, and tells what is gone and what came back

### Driving screen

- Up to 8 large values, full screen
- An alarm per value, below or above a limit, with colour and sound. It also works on the other screens while live values are read

### Garage

- Cars stay on this PC, without an account. With an account they are on every laptop
- A page per car: fault history, mileage, notes and recordings

### Recordings

- List with car, length and size, newest first. Rename, choose the car, or move to the recycle bin

### Adapters

- CAN adapters with `candleLight` firmware, such as the SH-C31G
- CAN adapters with `slcan` firmware, with a warning about Listen only
- ELM327 with classic Bluetooth or USB
- Bluetooth devices without the name of a reader, such as headphones, are listed apart and never chosen by themselves
- Simulated cars, as a CAN adapter or as an ELM327. Hidden until **Developer mode** is on in Settings

### Raw CAN traffic

- Live view per ID, with count, interval and changed bytes highlighted
- Live trace of every message, including messages sent by the app
- Filter by ID, pause and clear
- 11-bit and 29-bit IDs
- 100, 125, 250 and 500 kbit/s, and 1 Mbit/s
- Saving to a `.log` file
- Playing a recording on screen at 1×, 2×, 10× or 100×

### Cars

- Finds the protocol by itself: CAN with 11-bit or 29-bit IDs, and with an ELM327 also the older ones (those only tested with the simulator)
- Finds all control units that give standard data
- Any car: standard live values and fault codes
- Volkswagen Group: extra engine values, tested on a Golf 7 1.5 TSI
- Peugeot, Citroën, DS and newer Opel (former PSA): extra engine values, such as boost, particulate filter and AdBlue, tested on an Opel Vivaro 2023 diesel
- Honda hybrid: charge, voltage, current and the separate parts of the hybrid battery, tested on a Civic Hybrid 2008

### Car data

- **Car check** after connecting: make, model, year, engine and control unit, and which values it supports
- **Pick menu** with only the values that this car offers, by group, with search. The choice is remembered. A × behind each value removes it without opening the menu
- **Standard live values** (any OBD-II car): engine speed, load, ignition timing, pressures, throttle, temperatures, fuel trims, lambda and more
- **VAG live values** (Volkswagen, Audi, Skoda, SEAT, Cupra): boost, oil temperature, oil pressure and level, torque, camshafts, fuel pressure, exhaust temperature, misfires and early ignition per cylinder
- **Ignition and knock** (VAG): timing of cylinder 1, knock sensor level per cylinder, and knock retard per cylinder, shown with a warning because it is not confirmed yet
- **Groups:** up to 6 standard or 3 VAG values per request, measured at the same moment
- **Sample time:** as fast as possible, or fixed from 0.1 to 5 seconds. The real sample time is shown per value
- **Graphs** of the last 60 seconds, one per value
- **All control units**, such as ABS, airbag and steering: faults and part numbers. For Volkswagen Group, former PSA, Honda, Hyundai, Kia, Ford, Renault, Dacia, Nissan, Toyota, Subaru, Suzuki and Mazda. Only tested with the simulator so far
- **Fault codes:** stored, pending and permanent, from every control unit. When you are logged in, **Look up codes** gets their descriptions from the website, at most 100 different codes a day. They are kept on the laptop, so the next time they appear by themselves, also without internet or an account
- **ECU info:** VIN, part number, software version, hardware number, hardware version, system name and calibration ID
- Start, pause and stop a recording at any moment while connected
- Saving live values to a `.csv` file, and playing it back with the same table and graphs, with a timeline to jump, select a block and zoom in

### Scan car

Tested with the simulated cars only, not on a real car yet.

- Makes one file (`.obdscan`) with everything needed to add support for a car. The format is described in [docs/scan-format.md](docs/scan-format.md)
- **Quick, Normal or Deep**, in two rounds: engine off and engine idling
- Pause, continue after a lost connection, and stop while keeping what was read
- Stops when the car moves, when the battery gets below 11.8 V with the engine off, or when the engine state does not fit the round
- Only reads, with its own fixed list of services
- Shows what is in the file before saving. The last 6 characters of the VIN, serial numbers, known injector codes and workshop numbers are left out, also inside other data

### Account

Not needed: everything else works without one and without internet. Tested with simulated cars.

- **Introduction** at the first start: adapter, account, car. Can be opened again under Settings
- Log in through the website <https://obd.mr-joep.nl> with a code; the app never sees the password
- Save the connected car. Its fault codes are added to the history, and the chosen values, sample time and graphs are remembered per car, on every laptop
- Works offline: changes are sent later. The newest choice wins; history is only added to
- **Send a scan**, after seeing what is in it, and follow its status
- What is kept on the PC is encrypted by Windows for this user

### Settings

- Language (English only for now) and text size
- Device at startup, and connecting when the app opens
- Connecting again after the connection is lost, with a chosen interval; live values and the recording continue
- Reading live values or recording right after connecting
- Time shown in live graphs, folder for recordings, keeping the PC awake while connected
- Bit rate, sample time, graphs and chosen values are remembered from the last time
- Listen only is not remembered: it starts on for a CAN adapter

### Safety

- Requests only from a fixed read-only list, except clearing fault codes, which has its own checks
- Locks per adapter, enforced in the program

## Working on

- First test with a real SH-C31G

Everything after that is in [PLAN.md](PLAN.md).
