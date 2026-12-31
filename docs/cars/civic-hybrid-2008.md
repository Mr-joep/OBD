# Honda Civic Hybrid 2008

Measured on 2026-12-31 with the ELM327, read-only.

- CAN, 500 kbit/s, **29-bit** IDs: request `18DAxxF1`, reply `18DAF1xx`. ELM327: `ATSP7`, `ATCP18`, `ATSHDAxxF1`, `ATCRA18DAF1xx`
- Four control units answer: `11` engine (37805-RMX), `1D` probably gearbox (37806-RMX), `01` hybrid battery (1K101-RMX), `02` probably electric motor (1K001-RMX)
- Several PIDs per request and the number of expected lines work; 6 values take about 50 ms. A question to all units at once overflows the adapter, so ask them one by one
- Mode 0A gives no reply. Service 22 works on all four units with whole data blocks (up to 54 bytes), service 21 does not
- Unit `01` had P1435 and P0A7F stored and pending, with the warning light on

Hybrid battery blocks in unit `01` (byte 0 is the first after the identifier):

| Block | Bytes | Meaning | Check |
|---|---|---|---|
| `2010` | 4-5 | current, signed / 100 A, plus is discharging | drive |
| `2010` | 6-7 | pack voltage / 100 V | 167.4 V; the 11 modules add up to 166.6 V |
| `2011` | 4-14 | 11 module voltages / 10 V | 15.0 to 15.4 V |
| `2012` | 5 | state of charge, % | 74; engine block `2614` bytes 18-19 / 100 gives 74.75 |
| `2012` | 4 | usable capacity, % | 19; public list only |

- [x] Find the protocol by itself: 11-bit or 29-bit, for the ELM327 and for CAN adapters
- [x] Read fault codes from every control unit that answers
- [x] Recognise Honda and the control units
- [x] Values that are a part of a longer data block
- [x] Hybrid battery values, with a warning where not confirmed
- [x] Descriptions for hybrid fault codes
- [x] Test on the Civic (parked, engine running)
- [ ] Check on the Golf that everything still works the same
- [x] Battery current confirmed on a drive: +20 A pulling away, -40 A slowing down, voltage 150 to 189 V
- [ ] Confirm battery temperatures and usable capacity (both did not change in 2 minutes)

Drive of 2026-12-31: at +20 A for about a second, parts 5, 9 and 8 fell to 11.7, 12.1 and 12.3 V while the best stayed at 14.6 V. Six seconds later the car corrected the charge from 74% to 25%.
