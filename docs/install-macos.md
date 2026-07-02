# Install CARE Clinic on macOS

Follow these once on the **server Mac** — the computer that stays on and runs the
clinic. Other devices (phones, laptops) install nothing; they just open
`http://care.local` (or the server's LAN IP the app shows).

> Budget **~10–20 minutes** for the first setup (it **builds** the CARE images locally
> from pinned commits). You need internet **for the setup only** (to clone + fetch base
> layers); after that it runs offline.

---

## 1. Requirements

| Need | Why | How |
|---|---|---|
| **macOS** 12+ (Apple Silicon or Intel) | the server OS | — |
| **Docker Desktop** (with the `docker compose` plugin), running | runs the whole stack | [docker.com/products/docker-desktop](https://www.docker.com/products/docker-desktop/) → install → open it → wait for "Docker Desktop is running" |
| **Git** | required for the **default** install, which **builds** CARE from source and clones the repos; only the opt-in pull mode (`BUILD_FROM_SOURCE=0`) doesn't need it | `xcode-select --install` (installs the Xcode Command Line Tools, which include `git`) |

> **Hardware:** any Mac that can run Docker Desktop comfortably. 8 GB RAM minimum,
> 16 GB recommended. **~15 GB free disk** for the local build + images + data (building
> needs more room than pulling; setup checks for ~15 GB free).

---

## 2. (Optional) Name the Mac `care` for a friendly address

Devices can always reach the clinic at the server's **LAN IP** (the app shows it, with
a QR code). Naming the Mac `care` just adds the nicer `http://care.local` address — it's
**optional and best-effort**, not required. macOS advertises it via Bonjour once the
Mac's **Local Hostname** is `care`.

Run in **Terminal** (it asks for your password):
```bash
sudo scutil --set LocalHostName care
```
Or: **System Settings → General → Sharing → Local hostname** → set to `care`.

Verify:
```bash
scutil --get LocalHostName     # should print: care
```

> The desktop installer **shows** whether `care.local` is set (informational — it no
> longer blocks setup) and gives these instructions if it isn't. A GUI can't ask for
> your password, so set it in Terminal once as above if you want the name.

---

## 3. Get the app

**Option A — Desktop app (recommended):**
1. Download `CARE-Clinic-macos.zip` from the project's **GitHub Releases** page.
2. Unzip it and move **CARE Clinic.app** to **Applications**.
3. First open (the app is **unsigned**, so macOS Gatekeeper blocks it):
   - **macOS 15 (Sequoia) and newer:** the old right-click → **Open** trick is gone.
     Double-click once (it's blocked), then go to **System Settings → Privacy &
     Security**, scroll down, and click **Open Anyway** next to the CARE Clinic notice.
   - **macOS 12–14:** right-click the app → **Open** → **Open** again.
   - If macOS says the app is **"damaged and can't be opened"** (an ad-hoc-signed build
     quarantined by download), clear the quarantine flag once in Terminal:
     `xattr -dr com.apple.quarantine "/Applications/CARE Clinic.app"`

**Option B — Command line** (for developers): see [building.md](building.md) to build
the `care` CLI, then jump to [cli.md](cli.md).

---

## 4. Run the setup wizard

Open **CARE Clinic**. The wizard runs a quick **preflight** and asks for a password:

1. **Docker & Git** — the required checks; green when Docker Desktop (with the compose
   plugin) is running and Git is installed (the default install builds CARE and clones the
   repos). (If red: start Docker / install Git, click **Check**.) The preflight also warns
   if free disk is under ~15 GB or port 80 is already in use.
2. **Network name — care.local** — *informational only* (no longer a gate); shows whether
   the friendly name is set. Devices can always use the LAN IP instead.
3. **Install location** *(optional)* — where the app's files go. Leave default if unsure.
4. **Backup location** *(optional)* — pick a **USB/external drive** if you have one (recommended).
5. **Admin password** *(required)* — the first login's password. Must be at least **8
   characters** and not `admin`.

When the checks are green and you've set a password, click **Install & Start**. It clones
the pinned CARE commits, **builds** the images locally, and brings the stack up. Watch the
log; the first run takes **~10–20 minutes**.

---

## 5. Log in

When it finishes, open the clinic on the Mac or any device on the same WiFi — at
**http://care.local/**, or at the **server's LAN IP** (the app shows it, with a QR code
to scan). Log in:

- **Username:** `admin`
- **Password:** the one you set in step 5.

You can change it later at `/admin/`.

---

## Day-to-day

- The app's **Start / Stop / Restart / Rebuild / Backup now** buttons control everything.
- Tick **Start at login** so CARE comes up automatically after a reboot.
- Closing the window leaves CARE **running** (it's the Docker stack, not the window).

See [cli.md](cli.md) for the terminal equivalents, [configuration.md](configuration.md)
to change settings, and [troubleshooting.md](troubleshooting.md) if something's off.
