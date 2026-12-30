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

- **Live values**, when the car offers them, with lowest and highest:
  - engine speed, vehicle speed, engine load, throttle position
  - intake manifold pressure, outside air pressure, air mass flow
  - ignition timing, short-term and long-term fuel trim
  - coolant, oil, intake air and outside temperature
  - fuel level, control unit voltage, time since engine start
- **Fault codes:** stored, pending and permanent (code only, no description)
- **ECU info:** VIN, part number, software version, hardware number, hardware version, system name and calibration ID
- Saving live values to a `.csv` file

### Safety

- Requests only from a fixed read-only list
- Locks per adapter, enforced in the program

## Working on

- First test with a real SH-C31G

Everything after that is in [PLAN.md](PLAN.md).
