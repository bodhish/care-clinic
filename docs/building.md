# Building from source (developers)

CARE Clinic's control app is a [Wails](https://wails.io) (Go + web) project in
`app/`. One codebase produces the desktop app **and** the `care` CLI, sharing the
engine in `app/internal/care/`.

For *what the code does*, see [architecture.md](architecture.md). This page is about
*building* it.

---

## Toolchain

| Tool | Version | Notes |
|---|---|---|
| **Go** | 1.23+ | the engine, CLI, and Wails backend |
| **Node** | 20+ | builds the web UI (Vite) |
| **Wails CLI** | v2 | `go install github.com/wailsapp/wails/v2/cmd/wails@latest` |
| **C toolchain** | — | macOS: Xcode CLT · Linux: `build-essential` + WebKitGTK dev libs · Windows: MSVC build tools |

Linux desktop build deps (the app targets **webkit2gtk-4.1**, built on Ubuntu 24.04+):
```bash
sudo apt install libgtk-3-dev libwebkit2gtk-4.1-dev build-essential
```

---

## Layout

```
app/
  main.go            Wails entry — embeds frontend/dist + kit
  app.go             JS-facing bridge (window.go.main.App.*)
  autostart.go       launch-at-login per OS
  internal/care/     the engine (pure Go; no Wails import)
  cmd/care/          the CLI
  frontend/          web UI (TS + Vite); scripts/stage-kit.mjs stages the kit
```

The repo-root files (`docker-compose.yml`, `*.env`, `Caddyfile`, `minio/`,
`scripts/`) are the **kit** — the single source of truth. The frontend build copies
them into `app/kit/` (gitignored) so Go can `//go:embed` them. Don't edit `app/kit/`.

---

## Run in development
```bash
cd app
wails dev
```
Opens the app with hot-reload: edit `frontend/src/*` (instant) or any `.go` file
(recompiles). Needs a display. The browser devtools view is at `http://localhost:34115`.

---

## Build a release binary
```bash
cd app
wails build                       # current OS → build/bin/CARE Clinic(.app/.exe/binary)
wails build -platform darwin/universal   # mac universal (Intel + Apple Silicon)
```
`wails build` runs the frontend build first (which stages the kit), then compiles Go
and packages the app. The kit ends up embedded in the binary.

---

## Build just the CLI
```bash
cd app
go build -o care ./cmd/care
```
No Wails/Node needed for the CLI — it's pure Go + stdlib.

---

## Tests
```bash
cd app
go test ./internal/care/
```
Covers the secret generator (idempotent, strong), the config-resolution ladder, and
real `docker compose` wiring (brings up db+redis, tears them down; skips if Docker is
absent). See [architecture.md](architecture.md) for the engine design.

```bash
go vet ./...        # static checks
```

---

## Releases (CI)

`.github/workflows/release.yml` builds all three OSes on a `v*` tag:

1. Push a tag: `git tag v0.1.0 && git push --tags`.
2. The matrix (macOS / Ubuntu / Windows) runs `wails build`, zips/tars the artifact,
   and attaches it to a **draft GitHub Release**.
3. Review the draft and publish.

Artifacts: `CARE-Clinic-macos.zip` (`.app`), `CARE-Clinic-windows.zip` (`.exe`),
`CARE-Clinic-linux.tar.gz` (binary).

> **Signing/notarization** isn't set up yet, so users see an "unsigned app" warning on
> first open. On **macOS 15 (Sequoia)+** the right-click → Open bypass is gone — users go
> to **System Settings → Privacy & Security → Open Anyway** (older macOS: right-click →
> Open). On **Windows**, SmartScreen shows "More info → Run anyway"; machines with **Smart
> App Control** on can't run unsigned builds at all. Add Apple/Windows signing secrets to
> the workflow to remove these. See the per-OS install guides for the exact steps.

---

## Pinning CARE versions

By default (`BUILD_FROM_SOURCE=1`) the engine **builds** the CARE images on the clinic
machine: it clones `ohcnetwork/care` / `ohcnetwork/care_fe` at the pinned commit SHAs
`CARE_BE_REF` / `CARE_FE_REF` and `docker build`s `care:clinic` / `care_fe:clinic` (needs
Git). Reproducibility comes from those pinned commits. To ship a reproducible release,
bump those commit pins. Setting `BUILD_FROM_SOURCE=0` switches to the opt-in **pull mode**,
which pulls the prebuilt pinned images (`BACKEND_IMAGE`, `FRONTEND_IMAGE`) — no on-clinic
build, no Git. See [configuration.md](configuration.md#versionsenv).

> Our CI (`.github/workflows/stack-images.yml`) builds and publishes the clinic frontend
> image that **pull mode**'s `FRONTEND_IMAGE` points at; the release workflow verifies the pins.
