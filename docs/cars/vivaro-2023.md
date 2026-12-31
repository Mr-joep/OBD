# Opel Vivaro 2023 diesel

Measured on 2026-12-31 with the ELM327, read-only. Engine idling, not driven yet.

- CAN, 500 kbit/s, 11-bit. Standard questions only work when sent to everyone (`7DF`); at `7E0` the engine stays silent
- PSA's own values: service 22 at `6A8`, reply at `688`, in the normal session, 3 per request. The ELM327 needs flow control by hand: `ATFCSH6A8`, `ATFCSD300000`, `ATFCSM1`
- Switching between standard and PSA values costs about 220 ms, so choose one kind for the highest speed
- The public list is wrong about `D446` for this engine: divide by 5, not 10 (compared with PID 23)

- [x] Cars that ignore questions to one control unit
- [x] PSA values: turbo, oil, exhaust temperatures, injectors, particulate filter, AdBlue, battery
- [ ] Test while driving: boost, rail pressure and particulate filter
- [ ] Test the other control units (ABS, airbag and so on) on the van
