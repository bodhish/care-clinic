package care

import (
	"fmt"
	"strings"
	"time"
)

// Start brings the stack up: ensure images, `compose up -d` (db+redis+backend),
// migrate to completion with a SINGLE migrator, then start the rest and create
// the default admin. Returns an error if migrations never applied, so callers
// (and the installer) never report a broken stack as ready.
func (e *Engine) Start() error {
	if err := e.ensureBackendImage(); err != nil {
		return err
	}
	if err := e.ensureFrontendImage(); err != nil {
		return err
	}
	if !e.buildFromSource() {
		// Cheap when images are already present; picks up a re-pinned image.
		if err := e.pull(); err != nil {
			e.logln("(couldn't refresh images — using what's already downloaded)")
		}
	}
	e.logln("Starting CARE...")
	// Migrate with a SINGLE migrator: bring up the api backend (its start.sh does
	// NOT migrate) + its deps, migrate to completion, then start the rest.
	// celery-beat's entrypoint also runs `migrate`, so starting everything at once
	// races two migrators and fails with "column ... already exists" whenever
	// migrations are pending. See migrate() below.
	if err := e.dc("up", "-d", "db", "redis", "backend"); err != nil {
		return err
	}
	e.logln("Applying database migrations...")
	if err := e.migrate(); err != nil {
		return err
	}
	if err := e.dc("up", "-d"); err != nil {
		return err
	}
	e.createAdmin()
	e.logln("")
	e.logln("CARE is up → open it from this computer at http://localhost/")
	e.logln("From phones/laptops on the WiFi: use the address + QR the app shows.")
	return nil
}

func (e *Engine) Stop() error    { e.logln("Stopping CARE (data kept)..."); return e.dc("stop") }
func (e *Engine) Restart() error { e.logln("Restarting CARE..."); return e.dc("restart") }

// RebuildBackend rebuilds/repulls the backend image and restarts the Django +
// celery services, then migrates. In pull mode this repulls the pinned image
// (an "Update CARE" after bumping versions.env); in source mode it rebuilds.
func (e *Engine) RebuildBackend() error {
	if e.buildFromSource() {
		if err := e.buildBackend(); err != nil {
			return err
		}
	} else if err := e.dc("pull", "backend"); err != nil {
		return err
	}
	// Recreate + migrate the api backend BEFORE celery-beat (which also migrates),
	// so the two don't race on the freshly-built code's new migrations.
	if err := e.dc("up", "-d", "backend"); err != nil {
		return err
	}
	if err := e.migrate(); err != nil {
		return err
	}
	if err := e.dc("up", "-d", "celery-worker", "celery-beat"); err != nil {
		return err
	}
	e.logln("Backend rebuilt and restarted.")
	return nil
}

// RebuildFrontend rebuilds (source mode) or repulls (pull mode) the FE image and
// restarts the frontend service.
func (e *Engine) RebuildFrontend() error {
	if e.buildFromSource() {
		if err := e.buildFrontend(); err != nil {
			return err
		}
	} else if err := e.dc("pull", "frontend"); err != nil {
		return err
	}
	if err := e.dc("up", "-d", "frontend"); err != nil {
		return err
	}
	e.logln("Frontend rebuilt and restarted.")
	return nil
}

// Status returns `docker compose ps` as "<service> <state>" lines.
func (e *Engine) Status() (string, error) {
	return e.capture("docker", "compose", "ps", "--format", "{{.Service}} {{.State}}")
}

// BackupNow writes an immediate database dump AND a matching files archive into
// the backup folder, so a manual "before I change something" snapshot is a
// full, restorable point (not DB-only). Runs inside the backup sidecar.
func (e *Engine) BackupNow() error {
	ts := time.Now().UTC().Format("20060102-150405")
	// UTC to match the daily sidecar's clock, so "newest first" ordering is
	// consistent regardless of the host timezone.
	script := fmt.Sprintf(`set -e
export PGPASSWORD="$POSTGRES_PASSWORD"
pg_dump -h "${POSTGRES_HOST:-db}" -U "${POSTGRES_USER:-postgres}" -Fc -d "${POSTGRES_DB:-care}" -f /backups/care-manual-%s.dump.partial
pg_restore --list /backups/care-manual-%s.dump.partial >/dev/null
mv /backups/care-manual-%s.dump.partial /backups/care-manual-%s.dump
if [ -d /minio-data ]; then tar -czf /backups/files-manual-%s.tar.gz -C /minio-data . 2>/dev/null || true; fi`,
		ts, ts, ts, ts, ts)
	if err := e.dc("exec", "-T", "backup", "sh", "-c", script); err != nil {
		return err
	}
	e.logln("Backup written to " + e.backupDir() + "/care-manual-" + ts + ".dump")
	return nil
}

// migrate runs migrations, retrying until the backend/db are ready, and returns
// an error if they never applied. The api container's start.sh does NOT migrate,
// so we do (idempotent). celery-beat's entrypoint DOES migrate on boot — callers
// must run this while celery-beat is stopped (bring up only db+redis+backend
// first), or the two migrate processes race and fail with "column ... already
// exists" on any pending migration. Start/RebuildBackend/Restore all order things
// that way.
func (e *Engine) migrate() error {
	for n := 1; n <= 20; n++ {
		if err := e.dc("exec", "-T", "backend", "python", "manage.py", "migrate", "--noinput"); err == nil {
			return nil
		}
		e.logln(fmt.Sprintf("  waiting for backend/db... (%d/20)", n))
		time.Sleep(5 * time.Second)
	}
	return fmt.Errorf("database migrations did not complete — the backend never became ready. " +
		"Check that Docker has enough memory/disk, then try Start again")
}

// createAdmin makes a default admin superuser with the chosen password. It
// distinguishes "already exists" (fine, leave it) from a real failure (backend
// down / unmigrated) so a genuinely failed provisioning isn't reported as OK.
func (e *Engine) createAdmin() {
	out, err := e.captureCompose("exec", "-T",
		"-e", "DJANGO_SUPERUSER_PASSWORD="+e.adminPassword(),
		"backend", "python", "manage.py", "createsuperuser", "--noinput",
		"--username", "admin", "--email", "admin@care.local")
	switch {
	case err == nil:
		e.logln("Created the admin login (username: admin) with the password you chose.")
	case strings.Contains(out, "already exists") || strings.Contains(out, "is already taken"):
		e.logln("Admin login already exists (password left unchanged).")
	default:
		e.logln("WARNING: could not create the admin login — the backend may not be ready. " +
			"Run Start again; details: " + firstLine(out))
	}
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	if s == "" {
		return "(no output)"
	}
	return s
}
