# Volkswagen Golf 7 1.5 TSI

Measured on 2026-12-30 with the ELM327, read-only.

- CAN, 500 kbit/s, 11-bit: request `7E0`, reply `7E8`
- Control unit: Bosch MG1CS011, hardware `05E 907 309`, tuned
- VAG values: service 22 at `7E0`. Up to 6 PIDs or 3 identifiers per request; an unknown identifier in a group is left out
- It answers `7F 22 78` ("wait") before every refusal. Asking for 2 lines keeps that fast
- The public lists agree with the standard values where there is one to compare with

What is still to be confirmed is in [PLAN.md](../../PLAN.md), under "Better car data".
