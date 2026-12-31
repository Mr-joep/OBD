# Making a release

## Once

1. **The key.** `go run ./tools/release key FILE` made it. The public half is `UpdateKey` in `internal/about/about.go`. Keep the file outside the project, with a copy in another safe place (a password manager, or a USB stick).
   - **Lost?** Then installed apps cannot get updates any more: everybody has to install a new version by hand.
   - **Stolen?** Then somebody else can make updates that the apps trust. Make a new key right away.
2. On GitHub: **Settings → Environments → New environment**, name `release`.
   - Under *Deployment branches*, only allow `main`.
   - Under *Environment secrets*, add `UPDATE_KEY` with the contents of the key file.
   - Optional: add yourself under *Required reviewers*. Then nothing is published without your click.
3. Turn on two-step login at GitHub.

## Every time

1. Write what is new in `CHANGELOG.md`, below `## 0.2.0`. Commit and push to `main`.
2. On GitHub: **Actions → Release → Run workflow**, and type `0.2.0`.
3. After some minutes the release is on the page **Releases**, and the apps find it by themselves.

GitHub runs all tests, builds the program and the installer, tries installing and removing it, and signs it. If something is wrong, nothing is published.

Made a mistake? Remove nothing, but publish a higher version. Apps never go back to a lower one.

## What is in a release

| File | For |
|---|---|
| `CANMonitor-Setup.exe` | The installer |
| `CANMonitor-portable.exe` | The program without installing. It does not update itself |
| `update.json`, `update.json.sig` | What the app reads: version, checksum and signature |

## Building it on your own PC

```sh
go generate                    # icon and version information
go build -tags desktop,production -ldflags "-s -w -H windowsgui -X canmon/internal/about.Version=0.2.0" -o CANMonitor.exe .
iscc /DVersion=0.2.0 build\installer.iss
```

## The warning of Windows

The installer has no certificate of Microsoft, so Windows shows "Windows protected your PC". People have to press *More info → Run anyway*. A certificate costs money every year. The updates by the app itself do not give this warning.
