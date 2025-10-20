# autowow

A small Windows utility written in Go that periodically captures the bottom part of the World of Warcraft window and saves PNG screenshots to a local `screenshots` folder.

## Features
- Finds a window whose title contains "World of Warcraft".
- Captures the client area using WinAPI and saves the bottom slice as PNG.
- Filenames include a timestamp: `wow_bottom_YYYY-MM-DD_HH-MM-SS.png`.

## Current behaviour
- Captures the bottom 300 pixels of the WoW client.
- Runs every 5 seconds by default.
- Saves screenshots to the `screenshots` subfolder of the application directory.

## Requirements
- Windows (uses WinAPI).
- Go (1.20+ recommended).
- `git` / `gh` if you want to publish to GitHub.

## Build & run (PowerShell)
```powershell
cd C:\Users\<username>\autowow
go mod tidy
go build -o autowow.exe
.\autowow.exe
```

## Configuration
- Change capture interval: edit `main()` — modify `time.NewTicker(5 * time.Second)` to desired interval (e.g. `10 * time.Second`).
- Change bottom slice height: edit `captureBottom300OfWOWWindow` — change `bottomHeight := 300` to `200` (or another value).

## Dependencies
- golang.org/x/sys/windows (direct WinAPI calls)
- Standard library: image, png, os, time, etc.

## Save to GitHub (quick)
```powershell
git add -A
git commit -m "Update"
git push origin HEAD
# or create remote with gh:
gh auth login
gh repo create --source=. --remote=origin --push
```
