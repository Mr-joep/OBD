# CAN Monitor: from car reader to full diagnostic tool with website

## Context

CAN Monitor is a Windows app (Go + Wails) that reads cars through the OBD2 port. It works on three real cars, but each one was added by hand, with separate test programs. That does not scale to "every car".

The owner wants:

1. **A scan in the app** that makes one detailed file, so support for a car can be worked out without the car. Other people must be able to send theirs.
2. **A website with accounts**: own cars, their history, and sync between laptops (later phones).
3. **Known cars**, so that connecting is faster.
4. Everything else a complete diagnostic and programming tool needs.

**Outcome:** someone with an unknown car presses Scan and Send. The owner gets a file, works out the values, and publishes them. Everybody with that car gets them without a new version of the app.

### Decisions by the owner

| Subject | Decision |
|---|---|
| Order | App first. The website is made to handle what the app needs |
| Website | Own **Virtualmin** server behind **Cloudflare**. HTML/PHP, a database, and CSS and JavaScript in their own files |
| Licence | Everyone may use, change and share it, **not for commercial use**. Garages may not use it for paid work |
| Sending scans | Only with an account |
| Sync | Cars with history, and settings with chosen values per car. **Not** recordings |
| Programming | Everything, in the end also engine software (flashing) |
| Name | Keep "CAN Monitor" for now; keep the name in one place |

---

## Read this first: rules and lessons

### Working with the owner

- Simple English, short sentences, tables. Say what was tested on a real car, on the simulator, or not at all.
- **Test in the real `CANMonitor.exe`**, visible on screen. Unit tests alone are not enough.
- The owner commits. Do not commit or push unless asked.
- Values that are not certain are shown **with a ⚠ warning**, not hidden.
- Ask before anything that goes beyond reading a car.
- Never print or store a full VIN. Tests use invented VINs.

### Where the code is

| Path | Contents |
|---|---|
| `app.go`, `record.go`, `replay.go`, `settings.go` | Methods that the window calls |
| `frontend/` | `app.js`, `replay.js`, `settings.js`, `index.html`, `style.css`; no framework, no build step |
| `internal/obd/reader.go` | `Detect`, `Groups`, `Read`, `Faults`, `Identify`, `scan` (finds control units) |
| `internal/obd/elm.go`, `isotp.go` | The two links: ELM327 and CAN adapter. Both have `RequestTo` and `Present` |
| `internal/obd/obd.go` | **`Allowed`**: the read-only list that every request passes |
| `internal/obd/values.go`, `honda.go`, `psa.go` | Values per make, now written in Go |
| `internal/obd/modules.go` | Addresses of control units per make |
| `internal/sim/network.go` | Simulated Golf, Civic, Vivaro and a car from before CAN |

### Learned from the real cars

| | Golf 7 1.5 TSI | Civic Hybrid 2008 | Vivaro 2023 diesel |
|---|---|---|---|
| Addresses | 11-bit, `7E0`/`7E8` | 29-bit, `18DAxxF1` | 11-bit, standard questions only to `7DF` |
| Own values | service 22 at `7E0` | service 22, blocks of 36 to 54 bytes | service 22 at `6A8`/`688` |
| Per request | 6 PIDs or 3 identifiers | one block | 3 identifiers |
| Unknown identifier in a group | left out | - | left out |

- ELM327 v1.4: one request is about 50 ms if the number of reply lines is added (`010C1`), otherwise about 95 ms.
- Replies that are not 8 higher than the request need `ATFCSH`, `ATFCSD300000`, `ATFCSM1`.
- Some control units answer `7F 22 78` ("wait") before every refusal. Asking for 2 lines keeps that fast.
- Public lists are often wrong for a specific engine. Fuel pressure on the Vivaro was off by a factor of 2. **Always compare with a standard value.**
- A second file dialog on top of the first crashes the window library; `choosing` in `app.js` guards against it.

### Testing the window by script

WebView2 ignores the remote debugging setting. Windows UI Automation from PowerShell works; HTML ids are the automation ids.

- Test with a **copy under another name** (`CANMonitorTest.exe`) **in the temporary folder**, so the owner's settings stay untouched. The project folder only has `CANMonitor.exe`.
- Choose sources with a real mouse click; the automation call for lists is unreliable.
- PowerShell does not see the difference between `$t` and `$T`. That broke test scripts several times.
- A selection that matches nothing leaves the pick menu open and blocks the rest.

---

## Phase 0: groundwork

- [x] **Finish what is open.** Reading all control units (ABS, airbag and so on) is built, passes its tests, and is **not committed**. Ask the owner to commit.
- [x] Put this plan in the repository as `ROADMAP.md`. Move the car notes from `PLAN.md` to `docs/cars/golf-7.md`, `civic-hybrid-2008.md` and `vivaro-2023.md`.
- [x] Keep useful test scripts in `tools/uitest/` and example replies in `testdata/replies/`, without VINs, serial numbers and injector codes.
- [x] **Licence**, see below. The repository is public and has none, so nobody may officially use it now.
- [x] GitHub Actions: `go vet`, `go test`, build the exe on every push.
- [x] Make the slow tests faster (`internal/obd` takes 21 s) by making waiting times adjustable in tests.
- [x] One constant for name, website address and version.

### Licence

| Part | Licence | Why |
|---|---|---|
| App and website code | **PolyForm Noncommercial 1.0.0** | Free to use and change, not commercially |
| Car data folder `cars/` | **CC BY-SA 4.0** | VAG, PSA and Honda formulas come from OBDb, which requires this |

- This is officially "source available", not "open source": open source may not forbid commercial use. Say it that way on the website.
- **The PSA fault descriptions of `arduino-psa-diag` cannot be included.** They are GPLv3, which allows reselling and does not combine with this licence. Options: ask the author for permission, or collect our own descriptions through scans and users.
- OBDb asks projects to get in touch before shipping: `obdb@clutch.engineering`. The owner does this before the first public release.
- Contributors agree that their work gets the same licences (`CONTRIBUTING.md`).

---

## Phase 1: Scan in the app

A new tab **Scan car**. It makes one file with everything needed to add support for that car.

### For the user

1. **Prepare:** parked, handbrake on, adapter connected. Tick "I am parked".
2. **About the car:** make, model, year, engine, fuel, gearbox. Filled in where the app knows it.
3. **Choose how much:**

| Choice | What | Time, estimated from measurements |
|---|---|---|
| Quick | Standard data, all control units, faults, known identifiers | 1 to 3 minutes |
| Normal | Also the ranges where this make usually has data | 10 to 15 minutes |
| Deep | All 65,536 identifiers of chosen control units | 35 to 40 minutes per control unit |

4. **Two rounds:** ignition on with engine off, then engine idling. What changes between them helps to find the meaning.
5. **What the dashboard shows:** mileage, coolant, fuel level, outside temperature, warning lights. **This is the most valuable part:** it makes formulas provable.
6. **Look and save:** the app shows what is in the file and what was hidden, then saves it.

It can be paused, continued after a lost connection, and stopped while keeping what was read.

### Rules for reading

- Only read services: `01`, `02`, `03`, `06`, `07`, `09`, `0A`, `19`, `22`, and `17`, `18`, `1A`, `21` for older cars, plus `3E 00`.
- Never `04`, `10`, `11`, `14`, `27`, `28`, `2E`, `2F`, `31`, `34` to `37`, `3D`, `85`.
- `Allowed` stays strict for normal use. The scan gets its own list, `AllowedInScan`, which also lets through unknown identifiers with service `22`. The same tests as for `Allowed` apply to it.
- Vehicle speed must be 0. Stop when the car starts moving.
- Watch the battery: warn below 12.2 V and stop below 11.8 V with the engine off.
- Only addresses from `modules.go`, and for unknown makes only `7E0` to `7E7` and the 29-bit units that answer everyone. No blind sending to all CAN IDs.

### The file

Name: `make-model-year-date.obdscan`. It is gzipped JSON, so it can be read without the app. The format gets a version number and a description in `docs/scan-format.md`.

```json
{
  "format": 1,
  "app": "077020b", "made": "2026-12-31T14:30:00Z", "level": "normal",
  "adapter": { "kind": "elm327", "version": "ELM327 v1.4", "counts_lines": true },
  "car": { "vin_start": "WVWZZZAUZJW", "make": "Volkswagen", "model": "Golf 7", "year": 2018, "fuel": "petrol" },
  "network": { "protocol": 6, "extended": false, "broadcast_only": false },
  "units": [ { "request": "713", "reply": "77D", "name": "Brakes, ABS and ESP",
               "identity": { "F187": "..." }, "faults": { "190209": "5902FF..." },
               "groups": 3, "unknown_in_group": "left_out" } ],
  "rounds": [ { "state": "idle", "unit": "7E0",
                "answers": { "22F40C": ["62F40C0BB8", "62F40C0BC4"] },
                "refused": [["1000", "1001"], ["1003", "1009"]], "ms": 52 } ],
  "dashboard": { "odometer_km": 123456, "coolant_c": 90 },
  "notes": "...", "hidden": ["VIN", "serial numbers"]
}
```

- Every answer is kept **raw**. Meaning is worked out later, so a mistake in the app never spoils a scan.
- Answers that change are read several times, together with engine speed, so they can be compared.
- Refused identifiers are stored as ranges, which keeps the file small.
- A log of the first 200 lines with the adapter, to see problems with cheap copies.

### Privacy

- Keep only the first 11 characters of the VIN. The last 6 identify the car.
- Hide `F190`, `F18C`, injector codes, key and radio codes.
- **Search every raw answer for the VIN and serial numbers**, also as part of a block, and replace them. This has its own tests.
- Say plainly that mileage and fault codes are in the file.

### Build

- [x] `internal/scan/`: `plan.go` (what to ask), `run.go` (asking, pause, continue), `file.go` (format), `hide.go` (privacy)
- [x] Reuse `Reader.Detect`, `scan`, `Present`, `RequestTo`; add a way to get raw replies
- [x] `scan.go` in the root with `StartScan`, `PauseScan`, `StopScan`, `SaveScan`; progress through the existing `progress` event
- [x] `frontend/scan.js` and the tab
- [x] Mode `02` (values at the moment of a fault) and `06` (test results) in `internal/obd`

**Status:** built and tested with the simulated cars. Still to do: scans of the three real cars.

**Done when** a normal scan of the Golf, Civic and Vivaro each gives a file, no file contains a VIN or serial number, and stopping halfway gives a usable file.

---

## Phase 2: working out a scan

For the owner and for Claude. A program next to the app: `cmd/scantool`.

- [ ] `scantool show file`: control units, what answers, what is unknown
- [ ] `scantool match file`: compare with known car data, and mark what fits and what is implausible
- [ ] `scantool find file`: search unknown identifiers for the dashboard values, and for values that move together with engine speed, coolant and so on. Try the usual formulas
- [ ] `scantool compare a b`: two scans of the same car in different states
- [ ] `scantool simulate file`: **turn a scan into a simulated car**. Every scan becomes a car that all later versions are tested against
- [ ] `docs/adding-a-car.md`: from scan to published car data, step by step

**Done when** the Vivaro support can be rebuilt from its scan alone, and the simulated car from the scan gives the same values as `vivaro` in `internal/sim/network.go`.

---

## Phase 3: car data as files, and known cars

### Car data

Values and addresses move from Go code to files in `cars/`, so a new car does not need a new app.

```json
{ "id": "psa-boost", "name": "Boost pressure", "unit": "bar", "group": "Turbo and air",
  "ask": { "unit": "6A8", "service": "22", "ids": ["D4D9", "D465"] },
  "formula": "(u16(0) - u16(2)) / 1000", "low": -1, "high": 3,
  "status": "confirmed", "tested_on": ["9697785380"], "source": "OBDb, CC BY-SA 4.0" }
```

- A **small formula language**: `u8`, `s8`, `u16`, `s16`, `u32`, `s32`, `bit`, `+ - * /`, `min`, `max`. No scripts and no loops, so a file can never do anything else than calculate.
- `status` is `confirmed`, `from_list` or `guess`. The last two show ⚠.
- Files per make, engine and control unit, with inheritance: make, then engine family, then part number.
- [ ] Convert `values.go`, `honda.go`, `psa.go`, `modules.go`. The current tests must give exactly the same numbers.
- [ ] Built into the exe, so the app also works without internet.
- [ ] **Updates are signed** (Ed25519). The public key is in the app; the private key stays with the owner and never on the web server. The app refuses unsigned data, and car data can only add **read** requests.

### Known cars

The first connection to a car stores what was found: protocol, control units, offered values, group sizes and speed.

- Next time the app only reads VIN and calibration, and uses the rest from memory. Goal: ready in **under 2 seconds** (now 4 to 7 with the ELM327).
- If something does not match, it detects the car again.
- Stored locally in `%APPDATA%\CAN Monitor\cars.json`, with the VIN as a keyed hash.
- For an unknown VIN with a known engine it starts with what other cars of that type offer.
- [ ] Page **My cars**: name, photo, mileage, last faults, last connection, chosen values per car, "forget this car".

**Done when** the three cars give the same values as before, and the second connection takes under 2 seconds.

---

## Phase 4: website

**Status:** built in its own folder `obd-web`, next to this project, with its own repository on GitHub (it was `web/` in here), in plain PHP without Composer, and tested on a PC with PHP 8.3 and MariaDB 11.4. Installed on <https://obd.mr-joep.nl> on 2026-12-31. Still to do: sending mail reliably, name and address in the privacy statement, backups, and Turnstile.

Plain PHP without a framework, because it must run on Virtualmin and be easy to maintain. It has its own repository.

### Structure

```text
obd-web/
  public/            the only folder that the web server shows
    index.php        all pages go through here
    css/styles.css   all styling
    js/*.js          all JavaScript; nothing inline
  src/               Router, Db, Auth, Csrf, Mail, Scans, Sync, Cars
  templates/         HTML pages
  migrations/        numbered SQL files
  cron/              mail queue, cleaning up, checking scans
  tests/
  config.example.php the real config stays outside the web folder
```

PHP 8.3 or newer, MariaDB, PDO with prepared statements. No Composer: decided by the owner.

### Pages

| Everyone | With an account | Owner |
|---|---|---|
| Home, download, supported cars | My cars with history | Incoming scans |
| Manual, licence, privacy | My scans and their status | Scan details and compare |
| | Fault code lookup, 100 codes a day, together with the app | Publish car data |
| | Export or delete everything | Users, reports, log |

Status of a scan: received, being checked, question to the sender, being worked on, supported, rejected.

### Database

| Table | Main contents |
|---|---|
| `users` | email, password hash, confirmed, role, language |
| `sessions`, `devices` | website logins, and tokens of apps (only the hash) |
| `cars` | owner, name, make, model, year, VIN encrypted, VIN hash |
| `car_events` | date, mileage, faults, control units, note |
| `car_settings` | chosen values, sample time, alerts |
| `scans` | sender, car, file name, size, SHA-256, status |
| `scan_messages` | questions and answers |
| `car_data_releases` | version, signature, file |
| `audit_log`, `rate_limits`, `mail_queue` | safety and operation |

Every synchronised row has a UUID, `updated_at`, `deleted_at` and a rising `revision` per user.

### What the app talks to

| Request | For |
|---|---|
| `POST /api/v1/device/start`, `/device/token` | Log in from the app: it shows a code, the user approves it in the browser. The app never sees the password |
| `GET /api/v1/sync?since=REV`, `POST /api/v1/sync` | Cars, events and settings |
| `POST /api/v1/scans`, `GET /api/v1/scans/{id}` | Send a scan, see the status |
| `GET /api/v1/cardata/latest` | Signed car data; no account needed |
| `GET /api/v1/app/latest` | New version of the app |
| `DELETE /api/v1/account` | Delete everything |

Describe it in `docs/api.md` **before** building either side.

### Safety

- Passwords with Argon2id. Confirm the email address. Two-step login, required for the owner.
- CSRF protection, `HttpOnly`, `Secure` and `SameSite` cookies, and a strict Content Security Policy. That is possible because CSS and JavaScript are in their own files.
- Limits per account and address on login, registration and upload. Cloudflare Turnstile on registration.
- Scans: at most 20 MB, checked size after unpacking, real JSON, stored outside `public/` under a random name, never executed.
- VIN encrypted with a key outside the web folder.
- Daily backup to another place, and **test restoring it**.

### Cloudflare and Virtualmin

- Encryption "Full (strict)" with an origin certificate. The server accepts web traffic only from Cloudflare.
- Take the visitor's address from `CF-Connecting-IP`, only if the request comes from Cloudflare.
- No caching for `/api/` and for pages after login; do cache CSS, JavaScript and downloads.
- **Bot Fight Mode can block the app**, and on the free plan it cannot be skipped with a rule. Turn it off and use own limits.
- Check the current upload limit of the Cloudflare plan before choosing the maximum scan size.

### Privacy law (GDPR)

A VIN with an account is personal data. Needed before anyone can register: privacy statement, export, delete, a retention period, no trackers, and a plan for a data leak.

**Done when** a new user can register, log in from the app, send a scan and follow it, and delete the account with everything in it.

---

## Phase 5: account and sync in the app

- [x] Log in and out, on a tab **Account** of its own. Everything keeps working without an account and without internet.
- [x] Store the token with Windows data protection (DPAPI), never in a normal file.
- [x] **Send scan** button, with a clear overview first, and the status afterwards.
- [x] Sync cars, history and settings: at startup, after changes, and by hand. Not during a drive.
- [x] Conflict: the newest change wins per item; history is only added to, never overwritten.
- [x] "What is on the server?": the tab Account shows cars and scans; deleting is done on the website.

**Status:** built, with an introduction for new users. Cars can only be added by the app; the website can show, name and delete them. Tested with simulated cars and two pretend laptops, not with two real ones yet.

**Done when** two laptops show the same cars and chosen values, also after both were changed offline.

---

## Phase 6: complete diagnostics (reading)

| Subject | What |
|---|---|
| Faults | Values at the moment of the fault, when it happened, history per car, own descriptions, share a report |
| Inspection check | Which self-tests are ready, warning light, "will it pass" |
| Test results | Mode 06, misfires per cylinder |
| All control units | Live values from ABS, gearbox, airbag and body, such as wheel speeds |
| More makes | BMW, Mini, Mercedes-Benz, Volvo, Fiat, older Opel, Jaguar, Land Rover. They use other ways of addressing |
| Electric cars | Battery health, cell voltages, charging |
| Older cars | Test ISO 9141, KWP2000 and J1850 on real cars |
| Dashboard | Large gauges, full screen, alert above a limit (sound and colour) |
| Measuring | 0 to 100, distance, fuel use, compare two drives in one graph, own calculated values |
| Notes | Mark a moment during a recording ("noise here") |
| Report | PDF for a car or a sale: faults, control units, mileage |
| Raw traffic | Names for messages, DBC files, compare recordings, filter |
| Expert console | Type a read request and see the raw answer |
| Help | What does this value mean, what is normal |

---

## Phase 7: getting it to people

- [ ] Installer and a portable version. Automatic updates, signed.
- [ ] **Code signing**, otherwise Windows warns about an unknown publisher. This costs money each year.
- [ ] Icon, first-start guide, manual with pictures, which adapters are good.
- [ ] Languages: move all text to `frontend/lang/en.json` and `nl.json`. Fault descriptions and value names too.
- [ ] Bug report button: makes a file with version, adapter log and settings, without personal data.
- [ ] Adapters: Wi-Fi and Bluetooth LE ELM327, OBDLink (faster), J2534.
- [ ] Linux and macOS: `internal/adapter` and `internal/can/winusb_windows.go` are Windows-only now.
- [ ] Public release `0.1` with a list of tested cars and known problems.

---

## Phase 8: changing things in the car

From here the app can cause damage. **Every step needs its own approval from the owner, first in the simulator, then on an own car.**

### Safety system, before the first change

- [ ] A separate **Change mode**: off by default, clearly coloured, switches itself off after 10 minutes.
- [ ] A new list `AllowedToChange` per function and control unit. Reading keeps its own strict list.
- [ ] Checks: speed 0, engine as required, at least 12.5 V, stable connection, known control unit.
- [ ] Always read and save the old state first. Show old and new, and ask for confirmation in plain words.
- [ ] Read back afterwards. A log per car that cannot be switched off.
- [ ] Recovery: what to do when the connection drops halfway, tested in the simulator by dropping it at every step.

**For clearing faults (8.1) this is done in a simpler way:** a permission for one time, 5 minutes and one connection, instead of a Change mode. The limit is 12.0 V instead of 12.5 V: a healthy battery with the ignition on is often just below 12.5 V, and clearing takes a moment. The Change mode is still needed before 8.2.

### Steps

| Step | What | Condition |
|---|---|---|
| 8.1 (built, simulator only) | **Clear faults**, after saving them | ELM327 allowed. Warn that inspection self-tests start again |
| 8.2 | **Service functions**: service interval, electronic parking brake, register a battery, steering angle, filter cleaning | One function on one car type at a time |
| 8.3 | **Test parts**: fan, lights, pumps | Warn about moving parts; stop when the window closes |
| 8.4 | **Coding and adaptation** | Backup first, restore with one button. Only with a CAN adapter or J2534 |

Newer cars block this at the gateway (VW SFD, FCA, Renault and others). Only official ways to get access, not going around it.

---

## Phase 9: engine software (flashing)

The last phase, and only if all conditions below are met. A failed write can leave a car unable to start.

| Step | What |
|---|---|
| 9.1 | Research: which control units have a documented and permitted method |
| 9.2 | J2534 support, with a good adapter. **Never with an ELM327** |
| 9.3 | Read and check: identification, checksums, does the file fit this exact control unit. No writing |
| 9.4 | Write on a **spare control unit on the bench**, and prove recovery after an interrupted write |
| 9.5 | Write on an own car, with a power supply on the battery |
| 9.6 | Release per control unit, only after repeated success |

- The Golf has a Bosch MG1CS011 that is **tuned**. An update from 6018 to 9634 would normally remove that tune. It is not the test car for this.
- If no permitted method exists for a control unit, this ends at 9.3 for that unit.

**The app will not do this:** break or bypass security, immobiliser and keys, change mileage, erase airbag crash data, or switch off emission systems such as particulate filter, AdBlue and EGR.

---

## Phase 10: phone

- [ ] First Android: allows Bluetooth and USB. iPhone only works with Bluetooth LE or Wi-Fi adapters.
- [ ] The Go code in `internal/obd` can be reused through `gomobile`; car data and API stay the same.
- [ ] Decide on the technique only then. Keep window and logic separated until that time.

---

## What the owner has to do

| When | What |
|---|---|
| Phase 0 | Commit the open work, approve the licence |
| Phase 1 | Scan the Golf, Civic and Vivaro, and write down the dashboard values |
| Phase 2 | Ask OBDb for contact, and `ludwig-v` for permission if the PSA descriptions are wanted |
| Phase 4 | Domain name, PHP and MariaDB version on Virtualmin, how files get there (Git or SFTP), a mailbox for sending |
| Phase 4 | Store the signing key safely, with a copy in another place |
| Phase 7 | Decide about paying for code signing |
| Phase 9 | J2534 adapter and a spare control unit |

Still to test on the cars, from the current version:

- [ ] Golf: still 83 live values after the changes for Honda and Opel
- [ ] All three: faults of ABS, airbag and the other control units (only tested in the simulator)
- [ ] Golf: boost and the four knock retard values (`10E2` to `10E5`) under load, in one recording
- [ ] Vivaro: a drive with boost, fuel pressure and particulate filter

## Order and dependencies

```text
0 Groundwork -> 1 Scan -> 2 Work out a scan -> 3 Car data and known cars
                                                  |
                              4 Website -> 5 Account and sync -> 7 Release
                                                  |
                      6 Diagnostics (can run in between at any time)
                                                  |
                                   8 Changing -> 9 Flashing      10 Phone
```

A first public release is sensible after phase 5. Phases 8 and 9 must not hold it up.

## How to check each phase

1. `go vet ./...` and `go test ./...`; for the website `php tests/run.php` in its own folder.
2. Build: `go build -tags desktop,production -ldflags "-s -w -H windowsgui" -o CANMonitor.exe .`
3. Operate the real window with all simulated cars. Look at a screenshot, not only at text.
4. Then on a real car, together with the owner. Mark in `FEATURES.md` only what was really tested, and on which car.
5. For scans: search every file for the VIN and serial numbers.
6. For the website: a test copy on a subdomain first; try to open someone else's car and scan with another account; restore a backup.
