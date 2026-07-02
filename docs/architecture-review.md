# Architecture review — CARE Clinic

*A full review of the intern's build, the target architecture, and what changed in
this pass. Written after a multi-agent review of the whole repo plus external
research into the CARE upstream, mDNS on real clinic devices, and desktop packaging.*

---

## Verdict

The intern's instincts were good and most of the hard, un-fun work was already done
well: one Go engine shared by a Wails GUI and a `care` CLI, streamed logs, a real
restore/uninstall flow, per-OS PATH fixing, and a clean "never modify CARE core"
constraint. That skeleton was worth keeping.

But three decisions at the center of the design were wrong for the stated goal — *a
reliable appliance a non-technical clinic can install and trust with patient records*
— and a cluster of data-safety and security bugs sat underneath them. This pass keeps
the skeleton and replaces the center.

The three central changes:

1. **Keep building CARE locally — but from pinned commits, not the moving `develop`
   branch.** Building locally is a requirement, not a mistake: clinics customise CARE
   (adding plugins and changing frontend build-time env both bake into the images), so a
   pull-only model can't serve them. The bug wasn't *that* it built locally — it was that
   it built an **unidentified, unreproducible** snapshot of `develop`. Pinning the refs
   keeps the customisation flexibility and makes every install reproducible.
2. **Make the frontend host-relative** so it works on `care.local` *and* any LAN IP,
   which fixes the "phones can't find it" failure that the old design couldn't.
3. **Generate real credentials and never claim success on a broken stack** — the
   product was shipping `minioadmin`/`admin` on the WiFi and marking failed installs
   as done.

Everything else follows from those.

---

## What the intern got right (and we kept)

- **One engine, two front-ends.** `app/internal/care/` is plain Go shelling out to
  `docker`/`git`; the GUI and CLI can't drift. Correct call, kept as-is.
- **No shell dependency, per-OS PATH repair.** `FixPath`/`loginShellPath` solve a real
  problem (a Finder-launched app has a minimal PATH and can't find `docker`).
- **Data lives in Docker volumes; the install dir is disposable.** Right mental model.
- **A genuine restore and uninstall flow**, with a source-repo guard so a dev checkout
  is never nuked. Kept and hardened.
- **The plain-HTTP LAN settings shim** (`clinic_settings.py` importing production
  settings and relaxing only HTTPS guards) — a clean way to honor "never modify core."

---

## The problems, and the target architecture

### 1. Building from source on the clinic machine (was the biggest risk)

**Before:** `setup` cloned `ohcnetwork/care` and `ohcnetwork/care_fe` at the **unpinned
`develop` branch** and `docker build` both images on the clinic's computer (10–20 min,
needs Git, needs a Node toolchain that OOMs small boxes). `versions.env` was an empty
TODO. Two clinics installing a week apart ran **different, unreviewed** software against
real patient records, and a rebuild-from-backup on a new machine could produce code that
the old backup's schema no longer matched.

**Research finding:** upstream **does** publish a usable backend image —
`ghcr.io/ohcnetwork/care`, multi-arch, pushed roughly daily as `latest` and an immutable
`latest-<run>` tag. It does **not** publish a usable frontend image (the published one
bakes the cloud API URL and publishing stopped in Oct 2025).

**Target / now:**
- `versions.env` is a **real release manifest**. The default is to **build locally from
  pinned commit SHAs** — `CARE_BE_REF`/`CARE_FE_REF` point at specific commits (never a
  branch), and every infra image is pinned (`postgres:17.5-alpine`, `redis:8.0-alpine`, a
  specific MinIO `RELEASE.*`, `caddy:2.11.4-alpine`).
- **Building locally is the point, not a compromise:** clinics add CARE plugins and change
  frontend build-time env, both of which bake into the images — so the build has to happen
  on-site. Pinning the refs is what makes that reproducible: same app release → same
  commits → same software, and a machine rebuilt from a backup gets the code the backup
  came from.
- **`BUILD_FROM_SOURCE=0` is an opt-in "pull prebuilt" alternative** for clinics that don't
  customise and want a fast, Git-free install: the backend pulls upstream
  `ghcr.io/ohcnetwork/care` (pinned by digest) and the frontend pulls a clinic image our CI
  builds (`.github/workflows/stack-images.yml`) — because upstream's own `care_fe` image
  bakes the cloud API URL and is unusable here.
- A real fix regardless of path: `git clone --branch` can't check out a raw SHA, so the
  engine clones via `init` + `fetch --depth 1 <ref>` + `checkout FETCH_HEAD`, which works
  for branches, tags, **and** commit SHAs. (Found by actually running a local build.)

### 2. `care.local` was the *only* way in — and it doesn't work on many phones

**Before:** the frontend was built with `REACT_CARE_API_URL=http://care.local` **baked
in**. The install wizard "verified" the name by checking the *server's own* hostname —
which says nothing about whether a *nurse's phone* can resolve `care.local`.

**Research finding:** roughly **1 in 5 Android phones in India** (Android ≤ 11, the cheap
handsets clinics actually use) cannot resolve `.local` at all. Because the API URL was
baked to `care.local`, the IP fallback was half-broken: the page would load by IP but its
API calls still went to `care.local` and failed.

**Target / now:**
- The frontend is **host-relative**. It uses `REACT_CARE_URL_MAP` to map `care.local` to
  itself and falls back to an **empty** (same-origin) API base for every other origin, so
  the **same image** works on `http://care.local` **and** `http://<any-LAN-IP>/`. Caddy
  already serves the API and app on one origin, so this is free.
- Setup adds the server's LAN IP to `DJANGO_ALLOWED_HOSTS` and `CSRF_TRUSTED_ORIGINS`, so
  IP access isn't rejected by Django and `/admin` POSTs work over the IP.
- A `crypto.randomUUID` polyfill is injected (that API is undefined on plain-HTTP,
  non-`localhost` origins — a "secure context" rule — and CARE uses it in
  billing/dispensing).
- The desktop panel now **shows the LAN IP and a QR code** so staff scan instead of type.
- The `care.local` name is now a best-effort convenience, not a hard install gate.

> **Known limitation, documented not hidden:** uploaded-file (X-ray) presigned URLs still
> use a single `BUCKET_EXTERNAL_ENDPOINT` host. A phone reaching the app by IP may need
> that set to the server IP for file previews. Making presigned URLs origin-relative needs
> either a Caddy S3 sub-path proxy (SigV4 makes path-stripping non-trivial) or a small
> backend change; it's called out as the next step rather than half-done.

### 3. Credentials and "success" were both fake

**Before (all verified in the review):**
- The **MinIO S3 API was exposed on the LAN (`:9100`) with `minioadmin`/`minioadmin`** —
  anyone on the clinic WiFi had root over *every patient file*. The engine even
  **hardcoded** `minioadmin` into every compose call, so an operator following the docs
  to change it got a broken split-brain.
- `facility-bucket` was anonymous **read-write** (`public`) — any device could upload.
- `postgres`/`postgres`, `DJANGO_ALLOWED_HOSTS=["*"]`, `CORS_ALLOW_ALL_ORIGINS=True`.
- `admin`/`admin`, with the wizard allowing a **blank** password.
- `migrate()` gave up after ~100s and **returned no error**; `Start()` then ran
  `createAdmin` against an unmigrated DB, printed "CARE is up," and returned `nil` — so
  the wizard marked a **broken** install as **done**, and `createAdmin` reported every
  failure as "already exists."

**Target / now:**
- `care setup` generates strong random values for the Django secret, one Postgres
  password (kept in sync with `DATABASE_URL`), and one MinIO key/secret pair shared by all
  four S3 keys and both MinIO root vars. The engine no longer hardcodes anything;
  compose reads credentials from `backend.env` via `env_file`, so there's one source of
  truth and rotating the file rotates everything. `backend.env` is written `0600`.
- `facility-bucket` is anonymous **read-only** (`download`).
- `CORS_ALLOW_ALL_ORIGINS=False`; `DJANGO_ALLOWED_HOSTS` scoped to the LAN names + the
  detected server IP.
- The wizard **requires** an admin password (≥ 8 chars, not `admin`), enforced in both
  the UI and the Go layer.
- `migrate()` **returns an error**; `Start`/`Restore`/`RebuildBackend` propagate it; the
  wizard only marks setup done when the stack genuinely came up. `createAdmin`
  distinguishes "already exists" from a real failure and reports honestly.

### 4. Data safety — the backup/restore path could destroy the only copy

**Before (verified):**
- **Restore dropped the live database *before* reading the dump.** A truncated/corrupt
  backup → the clinic is left with an **empty** database and no undo.
- The daily backup ran `pg_dump` with `set -e` disabled inside a function, then pruned by
  `find -mtime +14` **regardless of whether the new backup succeeded** — so weeks of
  silent failures plus retention = **total backup loss**, and a corrupt partial dump
  became the "newest restorable point." Backup health was visible nowhere.
- "Backup now" was **DB-only** — it silently omitted uploaded files.

**Target / now:**
- **Restore is now safe:** it verifies the chosen dump is readable (`pg_restore --list`)
  **and takes an automatic pre-restore safety dump** before dropping anything; a bad
  restore is recoverable, and the error message tells you how.
- The daily backup writes to `*.partial`, verifies, then renames; it **prunes only after a
  successful new backup**; manual dumps are **never** auto-pruned; and it writes a
  `status.json` the panel reads to show **backup health** (healthy / overdue / failing).
- "Backup now" now includes the uploaded files too.

### 5. Reliability & cross-platform correctness (a batch of verified bugs)

- **No cross-process lock** → GUI + CLI + autostart could run two `compose up`/migrate
  operations at once. Added a machine-wide `flock` around every mutating action.
- **Every `docker`/`git`/`reg` call flashed a console window on Windows** (Wails GUI apps
  have no console). Added `SysProcAttr{HideWindow, CREATE_NO_WINDOW}` via a per-OS file.
- **`Start()` ran `sudo scutil`/`hostnamectl` on every GUI click**, which fails in a
  non-TTY GUI context. `ensureMDNS` is now only reachable from explicit setup, never a
  panel action.
- **An app upgrade never refreshed the kit** — a clinic kept running the old
  compose/Caddyfile/backup.sh forever. The kit is now version-stamped; managed files are
  re-unpacked on upgrade while user env files are preserved (new keys merged, values
  never clobbered).
- **Uninstall claimed success even when `compose down -v` failed** (e.g. Docker not
  running), orphaning patient-data volumes while deleting the kit/config. It now refuses
  to run without Docker and verifies the volumes are actually gone before deleting
  anything.
- **No preflight** — a run could fail 15 minutes in on a missing compose plugin, a full
  disk, or a taken port 80. The wizard now checks Docker + the compose plugin + Git (when
  building locally) + enough free disk (~15 GB for a local build, ~8 GB for a pull) + port
  80 before starting.
- **`ListBackups` returned `nil`**, which Wails marshals as JSON `null`, crashing the
  panel. It now returns an empty slice (and the UI guards with `?? []`).

---

## The shipping model (release engineering)

**Before:** unpinned `wails@latest` in CI, `ubuntu-22.04` + `libwebkit2gtk-4.0` (both on
their way out), no test/vet/lint gate at all, unsigned artifacts zipped with no checksums,
a hardcoded `0.1.0` version, and three matrix jobs each racing to create a draft release.

**Target / now** (`.github/workflows/`):
- **`ci.yml`** — `go test`/`vet`/`gofmt` on all three OSes (the engine is full of
  `runtime.GOOS` branches), frontend `tsc --noEmit`, `docker compose config` validation,
  and shellcheck. This is the gate the project didn't have.
- **`release.yml`** — Linux on `ubuntu-24.04` with `libwebkit2gtk-4.1` + `-tags
  webkit2_41`; Wails CLI pinned to `v2.12.0`; Go via `go-version-file`; version derived
  from the git tag and injected with `-ldflags`; a Windows NSIS installer; one gated
  release job that collects artifacts and writes `SHA256SUMS.txt` (no more draft race).
- **`stack-images.yml`** — builds the pinned clinic frontend image from `care_fe` and
  publishes it to GHCR, so clinics pull instead of build.

---

## What is deliberately *not* done yet (and why)

These are real and belong on the roadmap; each was left out on purpose rather than done
half-way.

- **Code signing / notarization.** On macOS 15+ the right-click-open bypass is gone;
  unsigned apps are effectively unusable for non-technical staff, and Windows Smart App
  Control blocks unsigned binaries outright. This needs an Apple Developer ID ($99/yr) and
  a Windows signing identity (SignPath Foundation is free for OSS). The pipeline is
  structured for it; the docs cover the interim "Open Anyway" flow. **This is the single
  most important next step for real deployments.**
- **An embedded mDNS responder** (advertise `care.local` from the Go process via
  `pion/mdns` instead of renaming the machine). It's the right long-term design, but
  coexisting with the OS responder on UDP 5353 is genuinely fiddly per-OS and I would not
  ship it without testing on all three platforms. The host-relative + LAN-IP + QR work
  removes the urgency: the product no longer *depends* on `care.local` resolving.
- **Same-origin file (MinIO) access.** See the limitation note in §2.
- **HTTPS on the LAN** (a local CA) for the secure-context features that plain HTTP can't
  offer at all — camera capture, voice notes, clipboard. Out of scope for this pass.
- **A Postgres major-version upgrade path** (`pg_upgrade` automation) for the day the
  pinned `postgres:17` becomes `18`.

---

## Where things live (unchanged unless noted)

| Path | What |
|---|---|
| `app/` | the Go app — Wails GUI + the `care` engine/CLI |
| `versions.env` | **the release manifest** — every pinned image (new) |
| `docker-compose.yml` | the stack, all images pinned, creds from `backend.env` |
| `backend.env` / `frontend.env` | clinic settings; secrets randomized at setup |
| `clinic_settings.py` | plain-HTTP LAN Django settings (CORS now closed) |
| `scripts/backup.sh` | safe daily backup + `status.json` health |
| `.github/workflows/` | `ci.yml`, `release.yml`, `stack-images.yml` |

See [architecture.md](architecture.md) for how a request flows and
[configuration.md](configuration.md) for every setting.
