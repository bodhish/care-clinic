package care

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Setup is the one-time bootstrap: generate secrets, prepare the backup dir,
// then either PULL the pinned prebuilt images (default) or clone+build from
// source (BUILD_FROM_SOURCE=1). Naming (mDNS) is handled by the desktop app's
// responder / an explicit CLI step, not here.
func (e *Engine) Setup() error {
	if err := e.initSecrets(); err != nil {
		return err
	}
	if err := e.allowServerIP(); err != nil {
		return err
	}
	if err := os.MkdirAll(e.backupDir(), 0o755); err != nil {
		return err
	}
	e.logln("Backups will go to: " + e.backupDir())
	if e.buildFromSource() {
		if err := e.buildBackend(); err != nil {
			return err
		}
		if err := e.buildFrontend(); err != nil {
			return err
		}
	} else {
		if err := e.pull(); err != nil {
			return err
		}
	}
	e.ensureMDNS() // CLI/server convenience; the GUI passes CARE_NO_MDNS=1
	e.logln("Setup done.")
	return nil
}

// pull fetches the pinned prebuilt images. No git, no Node, no local build —
// every clinic on the same app release gets byte-identical, tested images.
func (e *Engine) pull() error {
	e.logln("Downloading CARE images (pinned prebuilt)...")
	return e.dc("pull")
}

// randToken returns a URL-safe random string with ~n bytes of entropy.
func randToken(n int) (string, error) {
	raw := make([]byte, n)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// initSecrets replaces every CHANGE_ME_* placeholder in backend.env with strong
// random values on first run: the Django secret, the Postgres password (kept in
// sync with DATABASE_URL), and one MinIO key/secret pair shared by all four S3
// keys and the two MinIO root vars. Idempotent — once a placeholder is gone it's
// never touched, so re-running setup keeps existing credentials (and existing
// data readable). crypto/rand — no python/shell needed.
func (e *Engine) initSecrets() error {
	path := filepath.Join(e.Kit, "backend.env")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(b)
	orig := text

	if strings.Contains(text, "DJANGO_SECRET_KEY=CHANGE_ME") {
		key, err := randToken(40)
		if err != nil {
			return err
		}
		text = strings.Replace(text, "DJANGO_SECRET_KEY=CHANGE_ME", "DJANGO_SECRET_KEY="+key, 1)
		e.logln("Generated a random DJANGO_SECRET_KEY.")
	}

	if strings.Contains(text, "CHANGE_ME_DB_PASSWORD") {
		pw, err := randToken(24)
		if err != nil {
			return err
		}
		text = strings.ReplaceAll(text, "CHANGE_ME_DB_PASSWORD", pw)
		e.logln("Generated a random database password.")
	}

	if strings.Contains(text, "CHANGE_ME_MINIO_KEY") || strings.Contains(text, "CHANGE_ME_MINIO_SECRET") {
		key, err := randToken(12)
		if err != nil {
			return err
		}
		secret, err := randToken(24)
		if err != nil {
			return err
		}
		text = strings.ReplaceAll(text, "CHANGE_ME_MINIO_KEY", "care-"+key)
		text = strings.ReplaceAll(text, "CHANGE_ME_MINIO_SECRET", secret)
		e.logln("Generated random MinIO credentials.")
	}

	// 0600 always (this file holds secrets) — os.WriteFile doesn't chmod an
	// existing file, so set it explicitly whether or not we rewrote content.
	_ = os.Chmod(path, 0o600)
	if text == orig {
		return nil // nothing to do — already initialised
	}
	return os.WriteFile(path, []byte(text), 0o600)
}

// allowServerIP adds the server's current LAN IP to DJANGO_ALLOWED_HOSTS (so a
// phone reaching the box by IP isn't rejected with a Django 400) and its origin
// to CSRF_TRUSTED_ORIGINS (so /admin POSTs work over that IP). Best-effort and
// idempotent. If the box's IP later changes (DHCP), re-run setup or set a static
// IP / DHCP reservation — documented in the install guides.
func (e *Engine) allowServerIP() error {
	ip := LANIP()
	if ip == "" {
		return nil
	}
	path := filepath.Join(e.Kit, "backend.env")
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(b)
	text = appendToJSONList(text, "DJANGO_ALLOWED_HOSTS", ip)
	text = appendToJSONList(text, "CSRF_TRUSTED_ORIGINS", "http://"+ip)
	return os.WriteFile(path, []byte(text), 0o600)
}

// appendToJSONList inserts value into a KEY=["a","b"] line if it isn't already
// there, preserving the rest of the file. No-op if the key/line isn't found.
func appendToJSONList(text, key, value string) string {
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, key+"=[") || !strings.HasSuffix(t, "]") {
			continue
		}
		if strings.Contains(t, `"`+value+`"`) {
			return text // already present
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(t, key+"=["), "]")
		var next string
		if strings.TrimSpace(inner) == "" {
			next = key + `=["` + value + `"]`
		} else {
			next = key + `=[` + inner + `,"` + value + `"]`
		}
		return strings.Replace(text, line, next, 1)
	}
	return text
}

// cloneComplete reports whether dir holds a fully-checked-out repo (not just a
// half-transferred .git from an interrupted clone). marker is a file git only
// writes once the working tree is materialised.
func cloneComplete(dir, marker string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, marker))
	return err == nil
}

// updateOrClone makes <dir> a shallow checkout of repo at ref, where ref may be a
// branch, tag, OR a commit SHA. `git clone --branch` rejects a raw SHA, so we
// use init + fetch --depth 1 <ref> + checkout FETCH_HEAD, which works for all
// three (GitHub allows fetching an arbitrary SHA). The same path handles a fresh
// clone, an update to a new pin, and recovery from a half-finished clone.
func (e *Engine) updateOrClone(repo, ref, dir, marker, label string) error {
	if !cloneComplete(dir, marker) {
		// Missing or half-cloned — start clean.
		_ = os.RemoveAll(dir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := e.run(nil, "git", "-C", dir, "init", "-q"); err != nil {
			return err
		}
		if err := e.run(nil, "git", "-C", dir, "remote", "add", "origin", repo); err != nil {
			return err
		}
		e.logln("Cloning care " + label + " (" + ref + ") → " + dir)
	} else {
		e.logln("Updating care " + label + " → " + ref)
	}
	if err := e.run(nil, "git", "-C", dir, "fetch", "--depth", "1", "origin", ref); err != nil {
		return err
	}
	return e.run(nil, "git", "-C", dir, "checkout", "-f", "FETCH_HEAD")
}

func (e *Engine) buildBackend() error {
	if err := e.updateOrClone(e.beRepo(), e.beRef(), e.beDir(), "docker/prod.Dockerfile", "backend"); err != nil {
		return err
	}
	e.logln("Building the backend image (" + e.backendImage() + ")... (several minutes)")
	df := filepath.Join(e.beDir(), "docker", "prod.Dockerfile")
	return e.run(nil, "docker", "build", "-f", df, "-t", e.backendImage(), e.beDir())
}

func (e *Engine) ensureBackendImage() error {
	if e.buildFromSource() {
		if e.imageExists(e.backendImage()) {
			return nil
		}
		return e.buildBackend()
	}
	return nil // pinned images are pulled at setup / start
}

func (e *Engine) buildFrontend() error {
	if err := e.updateOrClone(e.feRepo(), e.feRef(), e.feDir(), "package.json", "frontend"); err != nil {
		return err
	}
	// Make the built bundle HOST-RELATIVE so ONE image works on http://care.local
	// AND any http://<LAN-IP>. care_fe bakes REACT_CARE_API_URL at build time and
	// its validator rejects an empty value, so: (1) delete that line from the
	// clone's committed .env, and (2) write our host-relative overrides to
	// .env.local (Vite reads it). For any origin not in the URL map the API base
	// falls back to "" → same-origin calls through Caddy. The upstream repo files
	// on disk are the only thing touched; the CARE source is never modified.
	if err := e.stripBakedAPIURL(filepath.Join(e.feDir(), ".env")); err != nil {
		return err
	}
	src, err := os.ReadFile(filepath.Join(e.Kit, "frontend.env"))
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(e.feDir(), ".env.local"), src, 0o644); err != nil {
		return err
	}
	e.logln("Building the frontend image (" + e.frontendImage() + ")... (a few minutes)")
	return e.run(nil, "docker", "build", "-t", e.frontendImage(), e.feDir())
}

// stripBakedAPIURL removes the REACT_CARE_API_URL line from a care_fe .env so
// the host-relative REACT_CARE_URL_MAP in .env.local can take over (an override
// to empty would fail care_fe's z.string().url() validator).
func (e *Engine) stripBakedAPIURL(envPath string) error {
	b, err := os.ReadFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var kept []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "REACT_CARE_API_URL=") {
			continue
		}
		kept = append(kept, line)
	}
	return os.WriteFile(envPath, []byte(strings.Join(kept, "\n")), 0o644)
}

func (e *Engine) ensureFrontendImage() error {
	if e.buildFromSource() {
		if e.imageExists(e.frontendImage()) {
			return nil
		}
		return e.buildFrontend()
	}
	return nil // pinned images are pulled at setup / start
}

func (e *Engine) imageExists(tag string) bool {
	cmd := exec.Command("docker", "image", "inspect", tag)
	cmd.Env = e.baseEnv()
	HideWindow(cmd)
	return cmd.Run() == nil
}

// ensureMDNS makes http://<name>.local resolve on the LAN. Per-OS, best-effort:
// failures never abort setup (naming can be fixed by hand / static IP / the LAN
// IP the app shows). Only ever called from Setup — never from Start — so a GUI
// panel action can't trigger a sudo prompt that fails in a non-TTY context.
func (e *Engine) ensureMDNS() {
	if e.noMDNS() {
		return
	}
	name := e.mdnsName()
	switch runtime.GOOS {
	case "darwin":
		if cur, _ := e.capture("scutil", "--get", "LocalHostName"); cur == name {
			return
		}
		e.logln("Naming this Mac '" + name + "' so devices can use http://" + name + ".local ...")
		if err := e.run(nil, "sudo", "scutil", "--set", "LocalHostName", name); err != nil {
			e.logln("(skipped renaming — use the server IP the app shows)")
		}
	case "linux":
		if _, err := exec.LookPath("avahi-daemon"); err != nil {
			_ = e.run(nil, "sh", "-c", "sudo apt-get install -y avahi-daemon || sudo dnf install -y avahi || true")
		}
		_ = e.run(nil, "sudo", "hostnamectl", "set-hostname", name)
		_ = e.run(nil, "sudo", "systemctl", "enable", "--now", "avahi-daemon")
	case "windows":
		e.logln("Windows: devices can use the server IP the app shows; for http://" + name + ".local set the network to Private (see the docs).")
	}
}
