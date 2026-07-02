# Install CARE Clinic on Windows

Follow these once on the **server PC** — the computer that stays on and runs the
clinic. Other devices install nothing; they open `http://care.local` (or the server's
LAN IP the app shows).

> Budget **~10–20 minutes** for the first setup (it **builds** the CARE images locally
> from pinned commits). Internet is needed **for setup only**. The app is pure Go — **no
> WSL, no Git Bash, no bash** is required to run it (the default build does need **Git for
> Windows**, below).

---

## 1. Requirements

| Need | Why | How |
|---|---|---|
| **Windows 10/11** (64-bit) | the server OS | — |
| **Docker Desktop** (with the `docker compose` plugin), running (WSL 2 backend) | runs the whole stack | [docker.com/products/docker-desktop](https://www.docker.com/products/docker-desktop/) → install → enable WSL 2 if prompted → open it |
| **Git for Windows** | required for the **default** install, which **builds** CARE from source and clones the repos; only the opt-in pull mode (`BUILD_FROM_SOURCE=0`) doesn't need it | [git-scm.com/download/win](https://git-scm.com/download/win) |
| *(Optional)* working **mDNS** for `care.local` | a friendlier address than the IP (see step 2) — **not required**; devices can always use the LAN IP | native on recent Windows 11; otherwise [Apple Bonjour](https://support.apple.com/kb/DL999) or a static IP |

> **Hardware:** 8 GB RAM minimum (16 GB recommended), **~15 GB free disk** (building
> needs more room than pulling). Docker Desktop on Windows needs virtualization enabled
> in the BIOS (usually on by default).

---

## 2. (Optional) Make `care.local` resolvable

**You can skip this section** — every device can reach the clinic at the server's LAN
IP, which the app shows with a QR code to scan. This step just adds the friendlier
`http://care.local` address. (Older Android phones can't resolve `.local` at all, so
they'll use the IP regardless.)

If you do want the name: **Windows can *resolve* `.local` names natively, and recent
Windows 11 builds also *advertise* their own name** — so this often works with **no
extra software** once the three settings below are right. The installer **shows**
whether `care.local` resolves (informational — it no longer blocks setup).

**Why these settings?** Windows blocks device-discovery (mDNS) by default in two
places: on **Public** networks, and at the **firewall**. You're unblocking both, then
naming the PC `care` so the name it advertises is `care.local`.

> **Fastest path:** open **PowerShell as Administrator** (right-click Start →
> **Terminal (Admin)**) and run these three — the last one reboots:
> ```powershell
> Set-NetConnectionProfile -NetworkCategory Private
> New-NetFirewallRule -DisplayName "mDNS (care.local)" -Direction Inbound -Protocol UDP -LocalPort 5353 -Action Allow -Profile Private
> Rename-Computer -NewName "care" -Force -Restart
> ```
> After the reboot, run `ping care.local` to confirm, then click **Check** in the app.

If you prefer clicking through the menus, do the same three steps below.

### Step 1 — Name the PC `care`
- **Settings** (Win + I) → **System** → **About** → **Rename this PC** → type `care` → **Next** → **Restart now**.
- PowerShell: `Rename-Computer -NewName "care" -Force -Restart`

### Step 2 — Set the network to Private
- **Settings** → **Network & Internet** → click your **Wi-Fi**/**Ethernet** → click the **network name** → under **Network profile type**, choose **Private**.
- PowerShell: `Set-NetConnectionProfile -NetworkCategory Private`
- *Why:* Windows hides the PC and blocks mDNS on Public networks; Private allows discovery.

### Step 3 — Allow mDNS (UDP 5353) in the firewall
Usually already allowed once the network is Private — add this only if devices still can't find the PC.
- **Windows Defender Firewall with Advanced Security** → **Inbound Rules** → **New Rule…** → **Port** → **UDP**, port `5353` → **Allow the connection** → tick **Private** → name it `mDNS (care.local)` → **Finish**.
- PowerShell: `New-NetFirewallRule -DisplayName "mDNS (care.local)" -Direction Inbound -Protocol UDP -LocalPort 5353 -Action Allow -Profile Private`
- *Why:* mDNS announcements travel on UDP port 5353; the firewall must let them through.

### Step 4 — Verify
- On the server: `ping care.local` → replies with an IP = ✅.
- In the CARE Clinic app: click **Check** on step 3 → it turns green.
- From a phone on the same WiFi: open `http://care.local/` → the login page loads.

### If step 4 still fails — pick one:

**Option A — Apple Bonjour** (reliable `care.local` on any Windows version):
- Install [Bonjour Print Services](https://support.apple.com/kb/DL999), keep the PC named `care`, re-check.

**Option B — Static IP** (no extra software, no `.local`):
- Give the PC a fixed IP (router DHCP reservation), e.g. `192.168.1.50`; staff open `http://192.168.1.50/`.
- The frontend is **host-relative**, so it just works at the IP — **no frontend rebuild
  needed**. The one thing to set is file previews: put
  `BUCKET_EXTERNAL_ENDPOINT=http://192.168.1.50:9100` in `backend.env`, then `care start`.

> **Client devices need nothing.** Macs, iPhones, and Linux resolve `care.local` out
> of the box; modern Android usually does too (older Android needs the IP — which always
> works).

---

## 3. Get the app

1. Download `CARE-Clinic-windows.zip` from the project's **GitHub Releases** page.
2. Unzip it. The `.exe` is **unsigned**, so on first run Windows SmartScreen warns
   ("Windows protected your PC") — click **More info → Run anyway**.
3. Run **CARE Clinic.exe**.

> **Windows 11 with Smart App Control** blocks unsigned apps outright — there's no
> "Run anyway". If a machine has it on and won't run the build, either turn Smart App
> Control off (Windows Security → App & browser control) or use the CLI.

---

## 4. Run the setup wizard

The wizard runs a quick **preflight** (Docker + its compose plugin + **Git** + ~15 GB
free disk + port 80 free) and asks for a password:

1. **Docker & Git** — the required checks; green when Docker Desktop (with the compose
   plugin) is running and Git for Windows is installed (the default install builds CARE
   and clones the repos).
2. **Network name — care.local** — *informational only* (not a gate); shows whether the
   friendly name resolves. Devices can always use the LAN IP.
3. **Install location** *(optional)*.
4. **Backup location** *(optional)* — a USB/external drive is recommended.
5. **Admin password** *(required)* — at least **8 characters**, not `admin`.

Click **Install & Start**. It clones the pinned CARE commits, **builds** the images
locally, and starts the stack (**~10–20 minutes**).

---

## 5. Log in

Open the clinic on any device on the WiFi — at **http://care.local/**, or at the
**server's LAN IP** (the app shows it, with a QR code):

- **Username:** `admin`
- **Password:** the one you set.

You can change it later at `/admin/`.

---

## Notes

- Tick **Start at login** in the panel so CARE returns after a reboot. Also set
  **Docker Desktop → Settings → General → Start Docker Desktop when you log in**, so
  the containers come back automatically.
- Closing the window leaves CARE running.
- See [troubleshooting.md](troubleshooting.md) for `care.local` and Docker issues.
