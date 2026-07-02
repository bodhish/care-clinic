# Troubleshooting

Common problems and fixes. Most issues are one of: Docker not running, `care.local`
not resolving (use the IP), or the MinIO endpoint not reachable from other devices.

---

## `care.local` doesn't open on a phone/laptop

`care.local` is **optional** — every device can reach the clinic at the server's LAN
IP, which the app shows with a QR code. So the quickest fix is almost always: **use the
IP.** Older Android phones can't resolve `.local` at all and *must* use the IP.

- **Use the IP:** open the address the desktop app shows (or find it with `ipconfig` /
  `ip addr` / `ifconfig`) — `http://<ip>/`. Scan the app's QR code to avoid typing.
- **If file previews/uploads then fail on that device:** the presigned file endpoint is a
  single host — set `BUCKET_EXTERNAL_ENDPOINT=http://<ip>:9100` in `backend.env` and run
  `care start`. (The app itself is host-relative, so **no frontend rebuild is needed.**)
- **Want the friendly name to work?** Confirm the server's name:
  - macOS: `scutil --get LocalHostName` → should be `care`. Fix: `sudo scutil --set LocalHostName care`.
  - Linux: `hostname` → should be `care`, and `systemctl status avahi-daemon` active.
  - Windows: rename the PC to `care` (Settings → System → About → Rename), set the network to **Private**, and allow **UDP 5353** in Windows Firewall. Recent Windows 11 then advertises `care.local` natively; older builds need **Apple Bonjour**.
- **Test from the server itself:** open `http://care.local/` on the server's own browser. If that works but phones don't, it's the device's mDNS — use the IP on those devices.
- Give the server a **DHCP reservation** in the router so its IP never changes.

---

## The installer's `care.local` check isn't green

This check is **informational** now — it never blocks **Install & Start**, and you don't
need it green to run the clinic (devices use the LAN IP). If you want the name anyway:

- You set the name but didn't click **Check** again — click it.
- On the Mac, the GUI can't run `sudo` — set the name in **Terminal** once (`sudo scutil --set LocalHostName care`), then **Check**.
- On Windows, install **Bonjour** and rename the PC to `care`, then **Check** (or just share the IP the app shows).

---

## Docker step is red / "Docker is installed but not running"

- Open **Docker Desktop** and wait until it says *running*, then click **Check**.
- Linux: `sudo systemctl start docker`; make sure your user is in the `docker` group (`sudo usermod -aG docker $USER`, then re-login).

---

## File uploads or image previews fail (but the rest works)

**Cause:** `BUCKET_EXTERNAL_ENDPOINT` points somewhere devices can't reach (often
`localhost`).

- It must be a host **every device** can resolve: `http://care.local:9100` (default)
  or `http://<server-ip>:9100`.
- Port **9100** must be open on the server. Check `care status` shows `minio running`.
- After changing it in `backend.env`, run `care start`.

---

## "Install & Start" ran but the app isn't reachable

- Run `care status` (or check the panel). All services should be `running`.
- If `backend` keeps restarting, the database may still be initializing — wait a
  minute and `care restart`. Migrations retry automatically for ~100s on first start.
- Check the log pane (or `docker compose -p care-clinic logs backend`) for the error.

---

## First setup fails partway (network / build error)

- The default install needs **internet** to **clone** `care`/`care_fe` and fetch base
  layers before it **builds** the images. Confirm connectivity, and that **Git** is
  installed (the default build clones the repos).
- Re-run **Install & Start** (or `care setup`) — it's safe to repeat: an already-built
  image is reused, a half-finished clone is recovered, and the secret/admin steps are
  idempotent (existing secrets are kept).
- Low disk space breaks the build — the preflight wants **~15 GB free** (building needs
  more room than pulling).
- **"docker compose" not found:** you have Docker but not the Compose v2 plugin. Install
  the `docker-compose-plugin` package (or update Docker Desktop); run `docker compose
  version` to confirm.
- If you don't customise CARE and want a faster, Git-free install, switch to **pull mode**
  (`BUILD_FROM_SOURCE=0` in `versions.env`) and re-run setup.

---

## I changed `frontend.env` but nothing changed

On the **default** install (`BUILD_FROM_SOURCE=1`) the frontend bakes its settings at
build time, so an edit to `frontend.env` only takes effect after a **rebuild**: run `care
rebuild-frontend` (or **Save & rebuild** in the app). (In the opt-in **pull mode**
(`BUILD_FROM_SOURCE=0`) the prebuilt CI image is host-relative and already configured, so
editing `frontend.env` has no effect at all.) To change the file endpoint use
`BUCKET_EXTERNAL_ENDPOINT` in `backend.env` (then `care start`); to change image versions
edit the pins in `versions.env`.

---

## I forgot the admin password

Create or reset a superuser directly:
```bash
docker compose -p care-clinic exec backend python manage.py changepassword admin
# or create another superuser:
docker compose -p care-clinic exec backend python manage.py createsuperuser
```

---

## Did I lose data after stop/rebuild?

No — `care` never deletes volumes. Data survives `stop`, `start`, `restart`,
`rebuild-backend`, and `rebuild-frontend`. The only ways to lose data are removing the
Docker volumes manually (`docker compose -p care-clinic down -v`) or a disk failure
(hence: [keep backups on a separate drive](backups.md)).

---

## Reset everything and start clean (testing)

The simplest way is the built-in uninstall, which is designed to be safe — it **refuses
to run if Docker isn't running** and **verifies the data volumes are actually gone**
before deleting the kit/config, so it can't leave patient-data volumes orphaned on disk:

```bash
care uninstall --images --yes    # containers + volumes + kit + images; keeps backups
```
Or by hand:
```bash
docker compose -p care-clinic down -v --remove-orphans   # removes containers + volumes
# remove saved app state (macOS path shown):
rm -rf ~/Library/Application\ Support/care-clinic
```
Then launch the app (or `care setup`) for a fresh install — it re-clones and rebuilds the
pinned CARE images (or re-pulls them, in pull mode). **This deletes all data — only do it
intentionally.** (Add `--backups` to also delete the backup folder; without it, backups
are kept.)
