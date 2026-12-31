# Contributing

Scans, corrections and code are welcome.

## Licences

By contributing you agree that your work gets the licence of the part it belongs to:

| Part | Licence |
|---|---|
| Code of the app and the website | [PolyForm Noncommercial 1.0.0](LICENSE.md) |
| Car data in `cars/`, and the tables with values and addresses in `internal/obd/` | [CC BY-SA 4.0](cars/LICENSE) |

Only add work that you made yourself or that may be shared under these licences. GPL code and data cannot be used here, and that includes the fault descriptions of `arduino-psa-diag`.

## Rules

- The app only reads. A request that changes something in a car is not accepted in `Allowed` or `AllowedInScan`.
- Say where a value comes from and on which car it was tested. Without a test it gets a warning.
- Never add a full VIN, a serial number, or an injector, key or radio code. Tests use invented VINs.
- Run `go vet ./...` and `go test ./...`, and try the change in the real window.
