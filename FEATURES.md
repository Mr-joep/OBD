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

### Adapters

- CAN adapters with `candleLight` firmware, such as the SH-C31G
- CAN adapters with `slcan` firmware, with a warning about Listen only
- ELM327 with classic Bluetooth or USB
- Simulated car, as a CAN adapter or as an ELM327

### Raw CAN traffic

- Live view per ID, with count, interval and changed bytes highlighted
- Live trace of every message, including messages sent by the app
- Filter by ID, pause and clear
- 11-bit and 29-bit IDs
- 100, 125, 250 and 500 kbit/s, and 1 Mbit/s
- Saving to a `.log` file
- Playing a recording on screen at 1×, 2×, 10× or 100×

### Car data (engine only)

- **Pick menu** with the values that this car offers, by group, with search. Fewer values update faster; the choice is remembered
- **Live values**, 36 in total, with lowest and highest:
  - engine: speed, load, ignition timing, torque
  - air and throttle: pressures, air mass flow, throttle and pedal positions
  - temperatures: coolant, oil, intake air, outside, catalyst
  - fuel and exhaust: fuel trims, lambda, oxygen sensor, rail pressure, consumption, fuel level
  - other: voltage, distance and warm-ups since faults were cleared
- **Graphs** of the last 60 seconds, one per value
- **Fault codes:** stored, pending and permanent, with a description for common codes
- **ECU info:** VIN, part number, software version, hardware number, hardware version, system name and calibration ID
- Saving live values to a `.csv` file

### Settings

- Source, bit rate, Save to file, Graphs and the chosen values are remembered
- Listen only is not remembered: it starts on for a CAN adapter

### Safety

- Requests only from a fixed read-only list
- Locks per adapter, enforced in the program

## Working on

- First test with a real SH-C31G

Everything after that is in [PLAN.md](PLAN.md).
