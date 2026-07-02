# CARE Clinic

**Run the whole [CARE](https://github.com/ohcnetwork/care) stack on one computer for
a small clinic — offline, on the local WiFi, at `http://care.local` or the server's
LAN IP.**

Backend + frontend + database + file storage, all on a single server, reachable by
every phone/laptop on the same WiFi. No internet after setup, no cloud, no accounts.
Drive it with a small **desktop app** (a few clicks) or the **`care` CLI**.

It's one Go program — no shell scripts, no Rust — that runs on **macOS, Linux, and
Windows**.

---

## 📖 Documentation

Full docs are in **[`docs/`](docs/README.md)**:

| | |
|---|---|
| 🍎 [Install on macOS](docs/install-macos.md) | 🪟 [Install on Windows](docs/install-windows.md) |
| 🐧 [Install on Linux](docs/install-linux.md) | ⚙️ [Configuration — every env var](docs/configuration.md) |
| 🏗️ [Architecture — how it works](docs/architecture.md) | 💻 [The `care` CLI](docs/cli.md) |
| 💾 [Backups & restore](docs/backups.md) | 🔧 [Troubleshooting](docs/troubleshooting.md) |
| 🛠️ [Building from source](docs/building.md) | |

---

## Quick start

1. **Install Docker Desktop and Git** on the server computer, and start Docker. *(Both are prerequisites — the default install **builds** CARE from source, which clones the repos; Git can be skipped only if you switch to pull mode.)*
2. **Download the app** for your OS from the **Releases** page (or build it — see [building.md](docs/building.md)).
3. **Open it** and complete the wizard: the **Docker** check must be green, pick an **admin password** (at least 8 characters), then click **Install & Start**.
4. **Open the clinic** on any device on the WiFi — at `http://care.local/`, or at the **server's LAN IP** the app shows (with a QR code to scan). Log in as **`admin`** with the password you chose.

> First setup **builds** the CARE images locally from pinned commits (~10–20 minutes,
> needs internet **once** to clone). After that it runs fully offline.

Prefer a terminal? See the [CLI guide](docs/cli.md) (`setup` requires an admin password
of at least 8 characters):
```bash
cd care-clinic && CARE_ADMIN_PASSWORD='a-strong-pw' care setup && care start
```

---

## What's in this repo

| Path | What |
|---|---|
| `app/` | the Go app — Wails desktop GUI + the `care` engine/CLI |
| `docker-compose.yml` | the stack: db, redis, minio, backend, celery×2, frontend, caddy, backup |
| `backend.env` / `frontend.env` | all clinic settings ([reference](docs/configuration.md)) |
| `versions.env` | the release manifest — the pinned CARE commits to build (default) + infra image pins |
| `clinic_settings.py` | plain-HTTP Django settings for the LAN |
| `Caddyfile` | the reverse proxy (one address for app + API) |
| `minio/`, `scripts/` | MinIO bucket setup + the daily backup loop (run inside containers) |
| `docs/` | all documentation |

The repo-root files are the **single source of truth**; the app embeds them at build
time. The core CARE app is **never modified**.

---

## Highlights

- **Offline-first** — everything stays in the building; no internet needed to use it.
- **No-terminal option** — the desktop app installs + runs CARE with a few clicks.
- **Cross-platform** — one Go binary per OS; Windows needs no WSL or bash.
- **Data-safe** — daily DB + file backups with **one-click restore**; the app never deletes your volumes.
- **No core changes** — runs CARE's own images/source, configured from the outside.
