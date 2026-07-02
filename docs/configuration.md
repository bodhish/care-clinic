# Configuration — every setting explained

All clinic settings live in three files at the repo root. The desktop app's
**Settings** section edits the first two; you can also edit the files directly.

| File | Applied by | When it takes effect |
|---|---|---|
| [`backend.env`](#backendenv) | `care start` | container recreated, re-reads the file — **no image rebuild** |
| [`frontend.env`](#frontendenv) | `care rebuild-frontend` | baked into the frontend image at build time (Vite); a real local rebuild on the default build path (in pull mode a prebuilt image is used instead) |
| [`versions.env`](#versionsenv) | `care setup` / rebuild | the release manifest — the pinned CARE commits to build (default) + the infra image pins |

> **Key difference:** backend settings are read at container start, so changing them
> is cheap. Frontend settings are *frozen into the JavaScript at build time*, so
> changing them requires rebuilding the frontend image (a few minutes).

There are also [engine variables](#engine-variables) set by the app/CLI (not stored
in a file) — e.g. the backup folder and the admin password.

---

## `backend.env`

The single source of truth for the **backend + both celery services**. Edit a
value, then `care start`.

### Django settings module
| Variable | Default | Meaning |
|---|---|---|
| `DJANGO_SETTINGS_MODULE` | `clinic_settings` | Selects the plain-HTTP clinic settings (see [architecture](architecture.md#plain-http-on-the-lan-clinic_settingspy)). **Don't change.** |
| `PYTHONPATH` | `/settings:/app` | Lets Python find `clinic_settings.py` (mounted at `/settings`). **Don't change.** |

### Database (PostgreSQL)
| Variable | Default | Meaning |
|---|---|---|
| `POSTGRES_USER` | `care` | DB username. |
| `POSTGRES_PASSWORD` | *auto-generated* | DB password. Ships as the `CHANGE_ME_DB_PASSWORD` placeholder; **`care setup` replaces it with a strong random value** on first run. |
| `POSTGRES_HOST` | `db` | The Docker service name — **leave as `db`** (containers talk by service name). |
| `POSTGRES_DB` | `care` | Database name. |
| `POSTGRES_PORT` | `5432` | DB port (internal to Docker). |
| `DATABASE_URL` | `postgres://care:<generated>@db:5432/care` | Full connection string. `care setup` keeps its password in sync with `POSTGRES_PASSWORD`. **Must match the four values above.** |

> The password is randomised at setup — you don't set it. If you ever change it by
> hand, update **both** `POSTGRES_PASSWORD` and `DATABASE_URL` to match.

### Redis (cache + Celery)
| Variable | Default | Meaning |
|---|---|---|
| `REDIS_URL` | `redis://redis:6379/0` | Cache backend. Leave as-is. |
| `CELERY_BROKER_URL` | `redis://redis:6379/0` | Background-job queue. Leave as-is. |

### Django core
| Variable | Default | Meaning |
|---|---|---|
| `DJANGO_SECRET_KEY` | *auto-generated* | Cryptographic key. **`care setup` replaces the `CHANGE_ME` placeholder with a random key on first run.** Keep it secret; changing it logs everyone out. |
| `DJANGO_DEBUG` | `False` | Never enable on a box holding patient data. |
| `DJANGO_ALLOWED_HOSTS` | `["care.local","localhost","127.0.0.1"]` | Which hostnames the backend answers to — scoped to the LAN names the box uses (not `*`). `care setup` **appends the server's LAN IP**. Add any other hostname/IP you serve on. |
| `DJANGO_ADMIN_URL` | `admin` | Path of the Django admin (`/admin`). |
| `DJANGO_SECURE_SSL_REDIRECT` | `False` | Must stay `False` — otherwise every `http://` request bounces to `https://` and the whole LAN breaks. |
| `DJANGO_SECURE_HSTS_PRELOAD` | `False` | HTTPS-only; off for LAN. |
| `DJANGO_SECURE_HSTS_INCLUDE_SUBDOMAINS` | `False` | HTTPS-only; off for LAN. |
| `DJANGO_SECURE_CONTENT_TYPE_NOSNIFF` | `False` | Off for LAN. |
| `CSRF_TRUSTED_ORIGINS` | `["http://care.local"]` | Origins allowed to POST to `/admin`. `care setup` **appends the server's LAN IP origin** automatically; add any other origin you access the admin from, e.g. `["http://care.local","http://192.168.1.50"]`. |

### Object storage (MinIO)
File uploads/downloads use **presigned URLs** — the browser talks to MinIO
*directly*, so the endpoint must be reachable from **every device**.

| Variable | Default | Meaning |
|---|---|---|
| `BUCKET_EXTERNAL_ENDPOINT` | `http://care.local:9100` | The **single** URL devices use to reach files. **Never `localhost`** (that means *their* device). If phones reach the app by IP because they can't resolve `care.local`, set this to `http://<server-IP>:9100` or file previews fail for them. |
| `BUCKET_ENDPOINT` | `http://minio:9000` | Internal endpoint the backend uses. Leave as-is. |
| `BUCKET_REGION` | `ap-south-1` | S3 region label (any valid value). |
| `BUCKET_KEY` | *auto-generated* | S3 access key. Ships as `CHANGE_ME_MINIO_KEY`; `care setup` sets it to a random `care-…` value (shared with the two MinIO root vars). |
| `BUCKET_SECRET` | *auto-generated* | S3 secret key. Ships as `CHANGE_ME_MINIO_SECRET`; randomised at setup (shared with `MINIO_ROOT_PASSWORD`). |
| `FILE_UPLOAD_BUCKET` | `patient-bucket` | Bucket for patient files (private). |
| `FACILITY_S3_BUCKET` | `facility-bucket` | Bucket for non-sensitive public assets (logos). Anonymous **read-only** (`download`) — never public read-write, so no device on the WiFi can upload into it. |
| `MINIO_ROOT_USER` | *auto-generated* | MinIO root user — set to the **same** random value as `BUCKET_KEY` at setup. |
| `MINIO_ROOT_PASSWORD` | *auto-generated* | MinIO root password — set to the **same** random value as `BUCKET_SECRET` at setup. |

> **One random credential pair.** `care setup` generates a single MinIO key/secret and
> uses it for all four S3 keys **and** the two MinIO root vars — so the well-known
> `minioadmin/minioadmin` default is never on the wire. To rotate credentials by hand you
> must update all four to the same new pair **and** recreate the MinIO volume, since the
> root credentials are baked in on first run.

### Offline-safe placeholders
The production settings expect these to exist; on an offline LAN they're unused.
Leave them as dummy values.

| Variable | Default | Meaning |
|---|---|---|
| `SNS_ACCESS_KEY` / `SNS_SECRET_KEY` | `123` | AWS SNS (SMS) — disabled offline. |
| `EMAIL_HOST` / `EMAIL_USER` / `EMAIL_PASSWORD` | `123` | Email sending — disabled offline. |

> **Consequence:** SMS/email OTP and notifications don't work offline. Use
> **password (+ authenticator-app TOTP)** login, which is fully local.

### Backups
| Variable | Default | Meaning |
|---|---|---|
| `DB_BACKUP_RETENTION_PERIOD` | `14` | Days of backups to keep; older ones are pruned. See [backups.md](backups.md). |

---

## `frontend.env`

These values are **baked into the frontend image** with the host-relative config below.
On the **default** build-from-source install (`BUILD_FROM_SOURCE=1`), `care setup` /
`care rebuild-frontend` bake them into the local `care_fe:clinic` build (Vite bakes
values at build time), so changing one means a real **frontend rebuild**. (In the opt-in
pull mode a prebuilt CI image is used instead and this file has no effect — change image
versions in `versions.env`.)

| Variable | Default | Meaning |
|---|---|---|
| `REACT_CARE_URL_MAP` | `{"http://care.local":"http://care.local"}` | Host-relative API mapping. Maps the `care.local` origin to itself; **every other origin** (any LAN IP, any port) falls back to an **empty** API base → same-origin `/api` calls through Caddy. This is why the **same** image works on `http://care.local` **and** any `http://<LAN-IP>` — essential for older Android phones that can't resolve `.local`. |
| `REACT_RECAPTCHA_SITE_KEY` | *(blank)* | Left empty on purpose — reCAPTCHA can't load offline, and a set key would strand a rate-limited user. |
| `REACT_INJECTED_HEAD` | *(a small script)* | A `crypto.randomUUID` polyfill injected into `<head>`. That browser API is undefined on plain-HTTP, non-`localhost` origins ("secure context" only), which would otherwise break flows like pharmacy billing/dispensing on phones reaching the box by IP. |
| `REACT_ALLOWED_LOCALES` | *(commented)* | Optional. Comma-separated languages, e.g. `"en,hi,ta,ml,mr,kn"`. |
| `REACT_DEFAULT_COUNTRY` | *(commented)* | Optional default country. |

> On the default build path these **override** `care_fe`'s own committed `.env`
> (logos, locales, etc.) via a gitignored `.env.local` the build writes.

> **Host-relative by design.** Because the API base is host-relative, you normally do
> **not** need to rebuild for a static IP or a name change — the app calls whatever host
> the page was opened on. (File previews are the exception: those use the single
> `BUCKET_EXTERNAL_ENDPOINT` in `backend.env` — see the [MinIO note](#object-storage-minio).)

---

## `versions.env`

The **release manifest** — the single source of truth for the exact software this build
of CARE Clinic runs. Every clinic on the same app release builds/runs the **same**
software, so installs are reproducible and a rebuilt machine gets the same code its backup
came from. By default the CARE images are **built locally from pinned commit SHAs**;
reproducibility comes from those SHAs (same app release → same commits → same software),
not from prebuilt images. The engine reads the file and `docker-compose.yml` reads the
exported image vars.

### Build mode (the default)

| Variable | Default | Meaning |
|---|---|---|
| `BUILD_FROM_SOURCE` | `1` | **Default.** `1` clones + builds the CARE images locally from the pinned refs below (needs Git; this is the recommended path and what lets a clinic bake in plugins / frontend build-time env). `0` pulls the prebuilt pinned images instead — see [Pull mode](#pull-mode-alternative). |

### What the default build uses

| Variable | Example | Meaning |
|---|---|---|
| `CARE_BE_REF` | *(a pinned commit SHA)* | The exact `ohcnetwork/care` **commit** the backend is built from — never a branch, so the same app release always builds the same code. |
| `CARE_FE_REF` | *(a pinned commit SHA)* | The exact `ohcnetwork/care_fe` **commit** the frontend is built from (paired with `CARE_BE_REF` so the FE/BE API contract stays coherent). |
| `CARE_BE_REPO` | `https://github.com/ohcnetwork/care.git` | The backend repo to clone. |
| `CARE_FE_REPO` | `https://github.com/ohcnetwork/care_fe.git` | The frontend repo to clone. |
| `BACKEND_IMAGE` | `care:clinic` | The local tag the backend build produces and compose runs. |
| `FRONTEND_IMAGE` | `care_fe:clinic` | The local tag the frontend build produces and compose runs. |

> Never point `CARE_BE_REF` / `CARE_FE_REF` at a moving branch (`develop`) on a tagged
> release — that reintroduces drift. Bump these per app release after testing.

### Infrastructure images (pinned, always pulled)

Pulled at setup regardless of build mode:

| Variable | Example | Meaning |
|---|---|---|
| `DB_IMAGE` | `postgres:17.5-alpine` | PostgreSQL. Keep the backup container's postgres **MAJOR** equal to this. |
| `REDIS_IMAGE` | `redis:8.0-alpine` | Redis. |
| `MINIO_IMAGE` | `minio/minio:RELEASE.2025-09-07T16-13-09Z` | MinIO, pinned to a specific release (its `latest` has shipped breaking changes). |
| `CADDY_IMAGE` | `caddy:2.11.4-alpine` | The reverse proxy. |

> Never leave a pin as a moving tag (`latest`) — that reintroduces drift.

### Pull mode (alternative)

Set `BUILD_FROM_SOURCE=0` for a fast, **Git-free** install that **pulls** the prebuilt
pinned images instead of building — for clinics that **don't** customise CARE. Only when
`BUILD_FROM_SOURCE=0` does the engine use these (they override the local build tags above):

| Variable | Example | Meaning |
|---|---|---|
| `BACKEND_IMAGE` | `ghcr.io/ohcnetwork/care@sha256:…` | Upstream backend, pinned by **immutable digest** so the tag can't be re-pointed under you. |
| `FRONTEND_IMAGE` | `ghcr.io/ohcnetwork/care-clinic-fe:v0.2.0` | **Our own** clinic frontend image, built by our CI with the host-relative config (upstream `care_fe` images bake the cloud API URL, so we can't use them). |
| `CLINIC_FE_IMAGE` | `ghcr.io/ohcnetwork/care-clinic-fe` | The clinic frontend image repo (used with the ref/tag). |

After changing a commit pin, re-run setup (or `rebuild-backend` / `rebuild-frontend`) to
**rebuild at the new pinned commit** — or, in pull mode, to re-pull the new pinned image.

---

## Engine variables

Not stored in a file — set by the desktop app (from the wizard) or as environment
variables when using the CLI.

| Variable | Set by | Meaning |
|---|---|---|
| `BACKUP_DIR` | installer "Backup location" | Where daily backups go. Default `~/Desktop/care-db-backups`. |
| `CARE_ADMIN_PASSWORD` | installer "Admin password" | Password for the first `admin` user. **Required** — must be at least 8 characters and not `admin` (there is no blank default). |
| `CARE_MDNS_NAME` | fixed `care` | The mDNS hostname (the app fixes it to `care`). |
| `CARE_NO_MDNS` | `1` from the GUI | Skip the engine's own (best-effort) hostname-rename; the desktop app owns naming and shows the LAN IP + QR. |
| `BUILD_FROM_SOURCE` | `versions.env` | `1` (default) builds the CARE images from the pinned commits — needs Git; `0` pulls the prebuilt pinned images instead (Git-free). |
| `CARE_CLINIC_DIR` | CLI override | Point the CLI at a specific kit folder (default: current directory). |
| `CARE_BE_DIR` / `CARE_FE_DIR` | advanced | Where the source clones live on the build-from-source path (default `<kit>/care`, `<kit>/care_fe`). |

---

## After changing a setting — what to run

| You changed… | Run |
|---|---|
| Any value in `backend.env` | `care start` (or **Save & apply** in the app) |
| Any value in `frontend.env` | `care rebuild-frontend` (or **Save & rebuild** in the app) — a real local frontend rebuild (no effect in pull mode) |
| A commit pin (`CARE_BE_REF` / `CARE_FE_REF`) in `versions.env` | `care rebuild-backend` and/or `care rebuild-frontend` — **rebuilds at the new pinned commit** (or, in pull mode, re-pulls the pinned image) |

Nothing else needs editing — no files inside the images, no core CARE code.
