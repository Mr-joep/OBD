# Plan

What still needs to be added for reading cars. The whole plan is in [ROADMAP.md](ROADMAP.md), what already works in [FEATURES.md](FEATURES.md). Notes per car: [Golf 7](docs/cars/golf-7.md), [Civic Hybrid 2008](docs/cars/civic-hybrid-2008.md) and [Vivaro 2023](docs/cars/vivaro-2023.md).

| Step | Subject | Adapter | Depends on |
|---|---|---|---|
| 1 | Test with real hardware | Both | An adapter and the car |
| 2 | Better car data | Both | Step 1 |
| 3 | Understanding raw traffic | CAN adapter | Step 1 |
| 4 | Sending and replay | CAN adapter | Steps 1 and 3 |
| 5 | Reading the ECU | To be decided | Research |
| 6 | Writing the ECU | To be decided | Step 5 and a verified backup |

## 1. Test with real hardware

- [x] ELM327: connect and live values (engine idling, 2026-12-30)
- [x] ELM327: ECU info, and fault codes on a car that has none
- [ ] ELM327: fault codes on a car that has one
- [ ] SH-C31G: listen only, then the same car data
- [x] Compare the ECU info with OBD11 (identical, through the ELM327)
- [ ] Unplug an adapter during a recording and check the file
- [ ] Check that no messages are lost on a busy bus
- [ ] Fix what these tests bring up

**Done when** both adapters read the correct values from the car.

## 2. Better car data

- [x] Choose which values to read, so the important ones update faster
- [x] Graphs of live values
- [x] Descriptions for common fault codes
- [ ] Control units without standard faults, such as ABS and airbag
- [x] VAG-specific values, such as boost pressure and oil temperature
- [x] Several values per request (groups) and an adjustable sample time
- [x] Recognise the car and check which values it supports
- [ ] Compare the VAG values with another tool while driving, under boost
- [x] Knock sensor level per cylinder (scale unknown, only for comparing cylinders)
- [ ] Confirm knock retard (`10E2` to `10E5`, shown with a warning) with a recording under load, and check the cylinder numbers
- [ ] Ignition timing of cylinders 2 to 4. Not found without a diagnostic session in `1000`-`21FF`, `2900`-`29FF`, `3900`-`39FF`, `4200`-`43FF`, `4E00`-`4EFF`, `5100`-`51FF`, `5800`-`58FF`. The sister models use `200A` to `200D`, which this car refuses, also in the extended diagnostic session (tested 2026-12-30, engine off: none of 814 refused identifiers from the public lists answered there). Next: see whether OBD11 shows these values on this car

## 3. Understanding raw traffic

- [ ] Notes during a recording, such as "pressed the brake"
- [ ] Compare two recordings to find which message changed
- [ ] Give messages and bytes a name; import DBC files
- [ ] Combine long diagnostic messages into one readable line
- [ ] CAN FD, only if the car turns out to need it

The gateway may hide internal traffic from the OBD2 port. Seeing all of it can mean connecting behind the gateway.

## 4. Sending and replay

This is the first step that can influence the car, so the safety limits come first.

- [ ] A separate mode that is off by default and always clearly visible
- [ ] Replay to the simulated car first
- [ ] Choose exactly which IDs may be sent
- [ ] Block diagnostic requests that change something
- [ ] Emergency stop, and automatic stop on bus errors
- [ ] Only with the car parked

The ELM327 stays locked for this step.

## 5. Reading the ECU

Target: Bosch MG1CS011, 1.5 TSI, tuned with Autotuner through the OBD2 port.

- [ ] Ask the tuner for the backup and the tuned file
- [ ] Find out whether the tuner made a real read or a virtual read
- [ ] Find out whether the ECU is locked against other tools
- [ ] Find out whether a documented, legal way to read this ECU exists
- [ ] Decide whether the SH-C31G is enough or a J2534 adapter is needed

**Open question:** the tuner's read shows that OBD2 access works, but Autotuner has its own method for the ECU security. This app does not. Without a usable method, this step stops here.

A virtual read gives the original file, not the current tune.

## 6. Writing the ECU

Not started, and only if step 5 succeeds. A failed write can leave the car unable to start.

Required before any write:

- [ ] A verified backup of the current software
- [ ] A proven recovery method, for example on the bench
- [ ] A test on a spare ECU
- [ ] A stable power supply on the battery
- [ ] Checks that the file fits the exact ECU

**Do not update the ECU software** from version 6018 to 9634 without asking the tuner; that would normally remove the tune.

## Every car with an OBD2 port

Standard values and fault codes need no work per car. What is still missing:

- [ ] Test a car from before CAN (ISO 9141, KWP2000, J1850); only tested with the simulator
- [ ] Test a car with CAN at 250 kbit/s; the CAN adapter needs the bit rate chosen by hand
- [x] Faults and part numbers of all control units, such as ABS and airbag, with a table of addresses per make (`internal/obd/modules.go`)
- [ ] Test those on real cars: Golf, Civic and Vivaro. Only tested with the simulator so far
- [ ] Addresses for BMW, Mini, Mercedes-Benz, Volvo, Opel before 2017, Fiat, Jaguar and Land Rover, which work differently
- [ ] Live values from other control units, such as wheel speeds from ABS
- [ ] Extra values per maker. For a new maker: a table such as `internal/obd/honda.go`, and names in `internal/obd/unit.go`
- [ ] Electric cars: most do not support the standard values at all

## Smaller improvements

- [ ] ELM327 with Bluetooth LE and Wi-Fi
- [ ] App icon and installer
- [x] Remember the last used settings (not Listen only, on purpose)
- [ ] Dutch language
