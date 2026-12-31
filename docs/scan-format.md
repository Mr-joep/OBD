# Scan file, format 1

A scan file ends in `.obdscan`. It is gzipped JSON in UTF-8: unpack it with any gzip program to read it. The program reads it with `scan.Read` in `internal/scan`.

All requests, replies, addresses and identifiers are **raw, in hexadecimal**. Nothing is calculated, so a mistake in the app does not spoil a scan. A digit that was hidden for privacy is a small `x`; length and place stay the same.

## Fields

| Field | Contents |
|---|---|
| `format` | `1`. A reader must refuse a higher number |
| `app`, `made` | Version of the program; time in UTC |
| `level` | `quick`, `normal` or `deep` |
| `adapter` | `kind` (`elm327`, `candle`, `slcan`), `version`, `counts_lines` (knows the number of expected lines), `bitrate` (CAN adapters), `battery` in V, last measured with the engine off |
| `car` | `vin_start` (first 11 characters), and `make`, `model`, `year`, `engine`, `fuel`, `gearbox` as confirmed by the user |
| `network` | `protocol` (number that an ELM327 uses), `extended` (29-bit IDs), `broadcast_only` (standard questions only work when sent to everyone), `older` (from before CAN) |
| `units` | The control units, see below |
| `rounds` | The answers: one entry per control unit per round, see below |
| `dashboard` | What the driver read: `odometer_km`, `coolant_c`, `fuel_percent`, `outside_c`, `warning_lights`; `state` is the round it was read after. What is missing was not filled in |
| `notes` | Free text |
| `hidden` | What was hidden, and in how many places |
| `log` | The first 200 lines with an ELM327: `>` sent, `<` received. Data of long replies is hidden |

### `units`

| Field | Contents |
|---|---|
| `request`, `reply` | CAN IDs, 3 or 8 digits. Empty for a car from before CAN |
| `name`, `standard` | Name in the app; whether it answers the standard questions |
| `identity` | Replies to service `22`, by identifier (`F187` and so on) |
| `faults` | Replies about faults, by request (`03`, `07`, `0A`, `190209`, `1904…`, `1906…`, `1802FF00`, `17FF00`) |
| `groups` | How many identifiers were asked per request |
| `unknown_in_group` | What an unknown identifier does to a group: `left_out`, `refused`, `silent`, `unclear` or `not_tested` |
| `notes` | Problems, such as a control unit that stopped answering |

### `rounds`

| Field | Contents |
|---|---|
| `state` | `engine_off` or `idle` |
| `unit` | The `request` of the control unit |
| `started`, `complete` | Start of the round; `false` if it was stopped halfway |
| `answers` | By request, such as `22F40C`. One reply if it did not change, otherwise up to 5 |
| `engine_speed` | For requests that changed: the reply to `010C` right before each answer. Empty where it was not asked |
| `refused` | Ranges of identifiers of service `22`: first, last, and the code of the refusal. `31` is "does not exist", `33` is "locked", `22` is "not now" |
| `refused_other` | Refused requests of other services, with the code |
| `ms` | Average time per request |

The first round asks everything. The second one repeats the standard values, what answered, and what was refused with `22`. A control unit without anything to repeat has no entry in the second round.

An identifier that is neither in `answers` nor in `refused` was not asked, or gave no reply.

## What is hidden

- The last 6 characters of the VIN, in every reply: as text, as separate digits and as a number. Also of other VINs, such as in used parts
- Serial numbers (`F18C`, `F17C`, `1A8C`, `090D`), also where they are part of another reply
- Workshop and tester numbers (`F183` to `F185`, `F198`, `F15A`, `F15B`), and injector codes of the former PSA group (`D500`)

**Limits:** a secret that the app does not know, for example a radio code at an unknown identifier, cannot be recognised. Look at a file before you publish it. Mileage and fault codes are in the file on purpose.
