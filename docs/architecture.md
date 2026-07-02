# Architecture — how CARE Clinic works

This explains the moving parts: the app, the engine, the container stack, and how
a request flows. For *changing* settings see [configuration.md](configuration.md).

---

## Two layers

### 1. The control layer (one Go program)
A single Go codebase (`app/`) ships in two forms that share one **engine**:

- **Desktop app** (Wails) — a native window with an installer wizard and a control
  panel. For non-technical staff.
- **`care` CLI** — the same actions from a terminal. For developers/servers.

The **engine** (`app/internal/care/`) is plain Go that shells out to `docker` (and
to `git` only on the build-from-source path). It has no GUI dependency, so the app
and CLI can never drift. It replaced the old `care.sh` bash script entirely — there
is **no shell dependency** on any OS.

What the engine does:

| Action | What happens |
|---|---|
| `setup` | generate random secrets → **clone `care`/`care_fe` at the pinned commits and build both images locally** (or pull the pinned prebuilt images, if `BUILD_FROM_SOURCE=0`) → best-effort set up `care.local` |
| `start` | ensure images exist → `docker compose up -d` → run DB migrations → create the admin (with the password you chose) |
| `stop` / `restart` | stop / restart containers (data always preserved) |
| `rebuild-backend` | rebuild the backend image from the pinned commit (or re-pull it, in pull mode), recreate + migrate |
| `rebuild-frontend` | rebuild the frontend image from the pinned commit (or re-pull it, in pull mode) |
| `status` | report each container's state |
| `backup-now` | write an immediate database dump **and** a matching uploaded-files archive |
| `list-backups` | list the restorable points in the backup folder |
| `restore` | verify the chosen dump + take an automatic safety dump → stop app services → drop + re-create the DB from the dump → (optionally) overwrite the MinIO volume from the matching files archive → bring the stack back up + migrate |
| `version` | print the engine/app version |
| `uninstall` | refuse if Docker isn't running → `compose down -v` (containers + network + **data volumes**) → verify the volumes are gone → optionally remove images → delete the clones + kit dir → optionally delete backups. The app also clears its config + login-item so the next launch is a fresh first-run |

> **Built locally by default.** A normal install **clones `care`/`care_fe` at pinned
> commit SHAs and `docker build`s both images on the clinic machine**
> (`BUILD_FROM_SOURCE=1` in `versions.env`), so a clinic can customise CARE — adding CARE
> plugins and changing frontend build-time env both bake into the images, and that build
> has to happen on-site. Reproducibility comes from the **pinned commit SHAs** (same app
> release → same commits → same software), so **Git is required**. Pulling the pinned
> prebuilt images is the opt-in alternative (`BUILD_FROM_SOURCE=0`) for clinics that don't
> customise and want a fast, Git-free install. Before setup the app runs **preflight
> checks** (Docker + the `docker compose` plugin + **Git** + ~15 GB free disk — building
> needs more room than pulling — + port 80 free) so a run can't fail 15 minutes in on
> something knowable up front.

### 2. The runtime layer (Docker containers)
The actual CARE stack, defined in `docker-compose.yml`. Project name is
**`care-clinic`** so it never collides with another CARE stack on the same machine.

All versions are **pinned** in `versions.env` (see
[configuration.md](configuration.md#versionsenv)). The infra images are pulled at setup;
the CARE images are **built locally** from the pinned commits by default (or pulled, in
pull mode):

| Service | Image | Role |
|---|---|---|
| `db` | `postgres:17.5-alpine` | the database (patient records, etc.) |
| `redis` | `redis:8.0-alpine` | cache + Celery task queue |
| `minio` | `minio/minio` (pinned release) | S3-compatible file storage (uploads, X-rays, logos) |
| `backend` | `care:clinic` — built locally from `CARE_BE_REF` (or pulls `ghcr.io/ohcnetwork/care` pinned by digest, in pull mode) | the Django API + `/admin` |
| `celery-worker` | same as `backend` | background jobs |
| `celery-beat` | same as `backend` | scheduled jobs |
| `frontend` | `care_fe:clinic` — built locally from `CARE_FE_REF` (or pulls our CI image `ghcr.io/ohcnetwork/care-clinic-fe`, in pull mode) | the React app |
| `caddy` | `caddy:2.11.4-alpine` | reverse proxy — the single front door on port 80 |
| `backup` | `postgres:17.5-alpine` | daily DB dump + file archive |

Only **two ports** are exposed to the WiFi:
- **80** — the app + API, via Caddy.
- **9100** — MinIO, for direct file upload/download (presigned URLs).

Everything else (postgres 5432, redis 6379, the backend's 9000) is private inside
the Docker network.

---

## How a request flows

A nurse opens the clinic on her phone — at `http://care.local`, or (if her phone
can't resolve `.local`, as older Android can't) at the server's **LAN IP**:

1. **Name → address.** If she used `care.local`, the phone asks the LAN "who is
   `care.local`?" — **mDNS** (Bonjour/Avahi) answers with the server's IP. If she used
   the IP directly, this step is skipped. Either way: no internet, no router config.
2. **Phone → Caddy.** It connects to the server on **port 80**, hitting Caddy (the
   reverse proxy / single front door).
3. **Caddy routes by path** (`Caddyfile`):
   - `/api/*`, `/admin/*`, `/static/*`, `/ping/*`, `/health/*` → **backend:9000**
   - everything else → **frontend:80** (the React app)
4. **The React app runs in the phone** and calls `/api/...` at the **same address the
   page was opened on** — because the frontend is **host-relative** (it doesn't hardcode
   `care.local`; see below). So it's *same-origin* whether reached by name or by IP, and
   there's **no CORS** to deal with.
5. **Backend talks to** postgres (data) + redis (cache/jobs) and returns JSON.
6. **Files** (X-rays, documents) use **presigned URLs**: the browser uploads/
   downloads **directly** to MinIO at `BUCKET_EXTERNAL_ENDPOINT` (default
   `http://care.local:9100`). This is a **single host**, so it must be reachable from
   every device — never `localhost`.

> **Known limitation — file previews on IP-only phones.** The API is host-relative,
> but presigned file URLs are built from the single `BUCKET_EXTERNAL_ENDPOINT`
> (`http://care.local:9100`). A phone that reaches the app by IP because it can't
> resolve `care.local` also can't resolve it for the file URLs — set
> `BUCKET_EXTERNAL_ENDPOINT=http://<server-IP>:9100` in `backend.env` (then `care start`)
> so previews work for those devices.

---

## Plain HTTP on the LAN (`clinic_settings.py`)

CARE's production settings assume HTTPS. On a trusted offline LAN we use plain
`http://`, so `clinic_settings.py` imports the production settings and relaxes only
the HTTPS-only guards:

```python
from config.settings.deployment import *
DEBUG = False                   # never debug on a clinic box
SECURE_SSL_REDIRECT = False     # don't bounce LAN http → https
SESSION_COOKIE_SECURE = False   # let /admin + CSRF cookies work over http
CSRF_COOKIE_SECURE = False
SECURE_HSTS_SECONDS = 0
CORS_ALLOW_ALL_ORIGINS = False  # the app is same-origin; keep CORS closed
```

Because the frontend is same-origin behind Caddy, cross-origin access isn't needed —
leaving CORS wide open would let any web page a staffer visits read the API with their
session, so it's kept **closed**. The hostnames the box answers on are scoped in
`backend.env` (`DJANGO_ALLOWED_HOSTS=["care.local","localhost","127.0.0.1"]`, not `*`,
with the server's LAN IP appended at setup).

It's mounted into the backend container at `/settings/` and selected with
`DJANGO_SETTINGS_MODULE=clinic_settings`. **The core CARE app is never modified.**

---

## Why the frontend is host-relative (and where it comes from)

The frontend (`care_fe`) is a **Vite** app: it **bakes** its API base into the static
files at *build* time. The official upstream image bakes CARE's **cloud** API URL —
useless for an offline clinic — and publishing of usable upstream images stopped in
2025. So by default the engine **builds** the clinic frontend on-site: it clones
`care_fe` at the pinned `CARE_FE_REF` and `docker build`s `care_fe:clinic` with a
**host-relative** config. Building on-site is also what lets a clinic bake in its own
frontend build-time env. (In pull mode the frontend instead pulls a clinic image **our
CI** builds — `ghcr.io/ohcnetwork/care-clinic-fe`, pinned in `versions.env` — because
upstream's own `care_fe` image bakes the cloud API URL and is unusable.)

Host-relative means the *same* image works at `http://care.local` **and** at any
`http://<LAN-IP>`. It's configured (see [`frontend.env`](configuration.md#frontendenv))
with `REACT_CARE_URL_MAP` mapping the `care.local` origin to itself and every other
origin (any LAN IP) falling back to an **empty** API base → same-origin `/api` calls
through Caddy. This matters because older Android phones can't resolve `.local` at all,
so they reach the box by IP. The image also injects a small `crypto.randomUUID` polyfill
(via `REACT_INJECTED_HEAD`), because that browser API is undefined on a plain-HTTP,
non-`localhost` origin ("secure context" only) and some flows depend on it.

The backend, by contrast, reads its settings at runtime, so it needs no build-time env —
but it's still **built locally by default** (from the pinned `CARE_BE_REF`), which is what
lets a clinic bake in CARE **plugins**. Pulling the pinned prebuilt images instead is the
opt-in `BUILD_FROM_SOURCE=0` alternative — see [configuration.md](configuration.md#versionsenv).

---

## Where things live on the server

| Path (macOS shown) | What |
|---|---|
| `~/Library/Application Support/care-clinic/config.json` | the app's saved choices (setup done, install/backup folders) |
| `~/Library/Application Support/care-clinic/kit/` | the unpacked deployment kit (compose, env files, configs); the `care`/`care_fe` clones live here too on the default build path (absent only in pull mode) |
| `~/Desktop/care-db-backups/` (default) | daily backups + `status.json` (override in the installer) |
| Docker named volumes | `postgres-data`, `redis-data`, `minio-data`, `caddy-*` — the actual data |

On Linux the config dir is `~/.config/care-clinic/`; on Windows it's
`%AppData%\care-clinic\`.

> **App upgrades refresh the managed kit.** The **managed** files (`docker-compose.yml`,
> `Caddyfile`, `clinic_settings.py`, `versions.env`, `minio/`, `scripts/`) carry no user
> data, so when you install a newer app version it **re-unpacks** them into an existing
> install — otherwise an upgraded clinic would keep running the old compose/Caddyfile/
> backup script forever. Your **env files** (`backend.env`, `frontend.env`) are preserved:
> generated secrets and your edits are never overwritten, and only brand-new default keys
> introduced by the update are appended.

> **Patient data lives in the Docker volumes**, not in the install folder. The
> install folder only holds the kit + source clones. This is why moving/clearing the
> install folder never loses data — but you must still back up the volumes (the
> `backup` container does this automatically).
