# Romsmith — notes for Claude

Romsmith is a Go desktop app (Tk GUI via `modernc.org/tk9.0`, no CGO) for backups of games the user owns: Nintendo Switch NSP/NSZ merging and compression, disc images (CHD, XISO, RVZ, CSO/ZSO, Redump names), and ROMs (7z, No-Intro names, RetroAchievements check). Repository: https://github.com/tschertel/romsmith (MIT).

The user writes in Brazilian Portuguese; answer in Portuguese. Code, comments, commit messages, README.md and CHANGELOG.md are in English.

## Build and test

- Windows: `./build.ps1` (PowerShell) → `romsmith.exe`, built with `-H windowsgui`. Linux: `./build.sh`, or `CGO_ENABLED=0 GOOS=linux go build -ldflags '-s -w' -o romsmith .`
- macOS (experimental): `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64` (or `amd64`) cross-compiles from Windows. There is no Mac to test on, so the macOS builds are compiled but never run; say so whenever they come up.
- Tests: `go vet ./... && go test ./...`; `.github/workflows/test.yml` runs them on Linux, Windows and macOS for every push to `main` and every pull request. Optional tests run when an environment variable is set:
  - `SEVENZIP` points to `7z.exe` (7-Zip compatibility);
  - `CHDMAN` points to `chdman`;
  - `UNRAR` points to `unrar` (RAR test archives);
  - `APP_GUI_TESTS=1` runs `TestGUI`, which opens the real window for a moment (needs a desktop session);
  - `REDUMP_DATS` and `NOINTRO_DATS` point to folders of real `.dat` files.
- Tk's dialog patches (Tcl run through `eval.Eval`) cannot be tested with `go test`: only the main package may initialize the eval extension. To check them, use a temporary file with `//go:build probe` holding an `init()` in package main, build with `-tags probe`, and delete the file afterwards.
- After building or probing, do not leave the app running; the user starts it from their own terminal and tests it themselves before a release.

## Layout

- Package main: one file per tab or feature. `tabs.go` holds the generic conversion-tab framework (`converter`); the tabs are `chd.go`, `xbox.go`, `rvz.go`, `ciso.go` and `sevenz.go`. Renaming lives in `rename.go` (Switch), `discrename.go` (Redump) and `romrename.go` (No-Intro). `main.go` holds the window, the Switch tab and the dialogs, `about.go` holds `appVersion`.
- `tools/sign`: signs a release's `SHA256SUMS.txt` for self-update (`internal/update`).
- `internal/`: the formats (`chd`, `rvz`, `xiso`, `ciso`, `sevenzip`, `nsz`, `nx`, `merge`, `z3ds`), game data (`discinfo`, `ctr`, `redump`, `nointro`, `datfile`, `titledb`), `config` (`config.json`) and `i18n`.
- `internal/i18n/messages.go`: every user-visible string, in five languages in this order: English, Portuguese, German, French, Spanish. A string used without arguments must not contain `%`.

## Conventions

- **Bump the version with every change to the program**, without being asked: set `appVersion` in `about.go` and extend the history comment above it, then update "Current version" in README.md and "Versão atual" in README.pt-BR.md. Use the minor number for features and the patch number for fixes and small UI tweaks. Unreleased changes share one version. A change that does not touch the program (docs only) does not bump the version.
- The README is the project's front page: keep it short (what each tab does, screenshots, download). Details go into the guides, `docs/GUIDE.md` (English) and `docs/GUIDE.pt-BR.md`. Keep README.md and README.pt-BR.md in sync, and the two guides in sync. The screenshots are in `docs/images/en` and `docs/images/pt-BR` (light theme, 1640×960 window): the README shows the Linux ones; the guides show the Windows ones (`*-windows.png`), which must show no paths (empty output field, no paths in the log).
- CHANGELOG.md follows Keep a Changelog. Each release gets a section with its date and a link at the bottom.
- Commits use the user's private GitHub email `485568+tschertel@users.noreply.github.com`, never a work email. Commit and push only when the user asks.

## Release (when the user says to send a version)

1. Write the version's CHANGELOG section, and regenerate THIRD_PARTY_LICENSES.txt if dependencies changed.
2. Commit, push, then create an annotated tag `vX.Y.Z` and push it.
3. Build from the tag with `CGO_ENABLED=0` and `-trimpath`, for Windows (`-H windowsgui -s -w`), Linux (`-s -w`) and macOS arm64 and amd64 (`-s -w`, experimental).
4. Package the builds:
   - Windows: `romsmith-X.Y.Z-windows-amd64.zip` with `romsmith.exe`.
   - Linux: `romsmith-X.Y.Z-linux-amd64.tar.gz` with `romsmith`, mode 755.
   - macOS: `romsmith-X.Y.Z-macos-arm64.tar.gz` and `romsmith-X.Y.Z-macos-amd64.tar.gz` with `romsmith`, mode 755.
   - All, inside a `romsmith-X.Y.Z/` folder: README.md, README.pt-BR.md, `docs/GUIDE.md`, `docs/GUIDE.pt-BR.md`, CHANGELOG.md, LICENSE, THIRD_PARTY_LICENSES.txt, `keys/README.txt`.
   - Also write `SHA256SUMS.txt`, and sign it with `go run ./tools/sign SHA256SUMS.txt`, which writes `SHA256SUMS.txt.sig` with the private key in `~/.romsmith-release/signing.key` (the user's own; never print, copy or commit it). Self-update (2.26.0 and later) refuses a release without a valid signature.
5. Publish with `gh release create vX.Y.Z --repo tschertel/romsmith`, with `SHA256SUMS.txt.sig` among the assets, with notes taken from the changelog (downloads, the keys note, what's new). The macOS downloads are marked experimental and untested, with how to get past Gatekeeper (unsigned: System Settings → Privacy & Security → Open Anyway, or `xattr -d com.apple.quarantine romsmith`). The user handles GitHub and `gh` logins.

## Hard rules

- No keys anywhere: not in the code, the repository, the packages or the output. `prod.keys` and the Wii keys are the user's own, in `keys/` (git-ignored except `keys/README.txt`). Never print or publish them.
- The app contains no games. Do not help obtain games or ROMs.
- Do not copy GPL code, for example from Game Format Converter. Write an independent implementation.
- The downloaded databases (titledb, Redump and No-Intro from libretro-database, RetroAchievements game lists) live in the `cache/` folder next to `config.json` and are never committed.
- The RetroAchievements web API key is the user's own: it is stored only in `config.json` (`retroachievements_key`), sent only to RetroAchievements, and must never appear in logs, errors or commits. Do not use it yourself; the RetroAchievements site is blocked on the user's work network, so real checks are done by the user.
