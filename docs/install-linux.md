# Install CARE Clinic on Linux

Follow these once on the **server machine** — the computer that stays on and runs
the clinic. Other devices install nothing; they open `http://care.local` (or the
server's LAN IP the app shows).

> Budget **~10–20 minutes** for the first setup (it **builds** the CARE images locally
> from pinned commits). Internet is needed **for setup only**.

---

## 1. Requirements

| Need | Why | How |
|---|---|---|
| A 64-bit Linux (**Ubuntu 24.04+ / Debian 13+** or equivalent) | the server OS | — |
| **Docker Engine** + the **`docker compose` (v2) plugin**, running | runs the whole stack | [docs.docker.com/engine/install](https://docs.docker.com/engine/install/) — install Docker Engine + the Compose plugin |
| **git** | required for the **default** install, which **builds** CARE from source and clones the repos; only the opt-in pull mode (`BUILD_FROM_SOURCE=0`) doesn't need it | `sudo apt install git` |
| *(Optional)* **Avahi** | advertises `care.local` — a friendlier address than the IP, **not required** | `sudo apt install avahi-daemon` / `sudo dnf install avahi` (the CLI/app sets this up too) |
| **WebKitGTK 4.1** (only for the desktop app) | renders the app window | `sudo apt install libgtk-3-0 libwebkit2gtk-4.1-0` (the app is built against webkit2gtk-4.1 on Ubuntu 24.04) |

> Add your user to the `docker` group so you don't need `sudo` for Docker:
> `sudo usermod -aG docker $USER` then log out/in.

> **Hardware:** 8 GB RAM minimum (16 GB recommended), **~15 GB free disk** (building
> needs more room than pulling).

---

## 2. (Optional) Name the machine `care` for a friendly address

Devices can always reach the clinic at the server's **LAN IP** (the app shows it, with
a QR code). Naming the machine `care` just adds the nicer `http://care.local` address,
advertised by Avahi once the hostname is `care` — **optional and best-effort**:

```bash
sudo hostnamectl set-hostname care
sudo systemctl enable --now avahi-daemon
```

Verify:
```bash
hostname        # should print: care
```

> The desktop installer **shows** whether this is set (informational — it no longer
> blocks setup). A GUI can't prompt for sudo, so run the commands above once in a
> terminal (or run the CLI `care setup`, which does it for you with sudo).

---

## 3. Get the app

**Option A — Desktop app:**
1. Download `CARE-Clinic-linux.tar.gz` from the project's **GitHub Releases** page.
2. Extract it: `tar -xzf CARE-Clinic-linux.tar.gz`
3. Run the **CARE Clinic** binary (`./CARE\ Clinic`). Mark it executable if needed: `chmod +x`.

**Option B — Command line:** build the `care` CLI ([building.md](building.md)) or run
it directly, then see [cli.md](cli.md):
```bash
cd care-clinic
go run ./app/cmd/care setup     # then: ... start
# (run from the repo root so it finds docker-compose.yml)
```

---

## 4. Run the setup wizard (desktop app)

The wizard runs a quick **preflight** (Docker + its compose plugin + **Git** + ~15 GB
free disk + port 80 free) and asks for a password:

1. **Docker & Git** — the required checks; green when the Docker daemon (with the compose
   plugin) is reachable and Git is installed (the default install builds CARE and clones
   the repos).
2. **Network name — care.local** — *informational only* (not a gate); shows whether the
   hostname is `care`. Devices can always use the LAN IP.
3. **Install location** *(optional)*.
4. **Backup location** *(optional)* — a separate/USB drive is recommended.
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

## Run it headless (no desktop)

On a server with no GUI, skip the desktop app entirely and use the CLI. `setup`
requires an admin password (at least 8 characters, not `admin`):
```bash
cd care-clinic
CARE_ADMIN_PASSWORD='a-strong-pw' go run ./app/cmd/care setup
go run ./app/cmd/care start
```
To start CARE on boot, the containers already have `restart: unless-stopped`, so once
Docker starts at boot the stack returns. (Enable Docker at boot:
`sudo systemctl enable docker`.)

See [cli.md](cli.md) for all commands and [troubleshooting.md](troubleshooting.md) for fixes.
