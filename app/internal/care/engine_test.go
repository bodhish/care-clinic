package care

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// initSecrets must replace every CHANGE_ME_* placeholder with real random values,
// keep POSTGRES_PASSWORD and DATABASE_URL in sync, share one MinIO pair across all
// six keys, tighten the file to 0600, and be idempotent.
func TestInitSecrets(t *testing.T) {
	dir := t.TempDir()
	be := filepath.Join(dir, "backend.env")
	content := "DJANGO_SECRET_KEY=CHANGE_ME\n" +
		"POSTGRES_PASSWORD=CHANGE_ME_DB_PASSWORD\n" +
		"DATABASE_URL=postgres://care:CHANGE_ME_DB_PASSWORD@db:5432/care\n" +
		"BUCKET_KEY=CHANGE_ME_MINIO_KEY\n" +
		"BUCKET_SECRET=CHANGE_ME_MINIO_SECRET\n" +
		"MINIO_ROOT_USER=CHANGE_ME_MINIO_KEY\n" +
		"MINIO_ROOT_PASSWORD=CHANGE_ME_MINIO_SECRET\n"
	if err := os.WriteFile(be, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	e := &Engine{Kit: dir}
	if err := e.initSecrets(); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(be)
	got := string(out)
	if strings.Contains(got, "CHANGE_ME") {
		t.Fatalf("a placeholder was left in place:\n%s", got)
	}
	vals := map[string]string{}
	for _, l := range strings.Split(got, "\n") {
		if k, v, ok := strings.Cut(l, "="); ok {
			vals[k] = v
		}
	}
	if len(vals["DJANGO_SECRET_KEY"]) < 40 {
		t.Fatalf("django key too short: %q", vals["DJANGO_SECRET_KEY"])
	}
	// DATABASE_URL must carry the SAME generated password as POSTGRES_PASSWORD.
	if pw := vals["POSTGRES_PASSWORD"]; pw == "" || !strings.Contains(vals["DATABASE_URL"], ":"+pw+"@") {
		t.Fatalf("DATABASE_URL password out of sync: pw=%q url=%q", pw, vals["DATABASE_URL"])
	}
	// One MinIO pair shared by all four keys.
	if vals["BUCKET_KEY"] != vals["MINIO_ROOT_USER"] || vals["BUCKET_SECRET"] != vals["MINIO_ROOT_PASSWORD"] {
		t.Fatalf("MinIO creds not shared: %+v", vals)
	}
	if vals["BUCKET_SECRET"] == "" || vals["BUCKET_SECRET"] == vals["BUCKET_KEY"] {
		t.Fatalf("MinIO secret weak/empty: %+v", vals)
	}
	if info, _ := os.Stat(be); info != nil && info.Mode().Perm() != 0o600 {
		t.Fatalf("secrets file should be 0600, got %o", info.Mode().Perm())
	}
	// idempotent: no placeholders left, so a second run changes nothing.
	before, _ := os.ReadFile(be)
	if err := e.initSecrets(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(be)
	if string(before) != string(after) {
		t.Fatal("initSecrets not idempotent")
	}
}

// stripBakedAPIURL must remove ONLY the REACT_CARE_API_URL line so the
// host-relative .env.local override can take over, leaving everything else.
func TestStripBakedAPIURL(t *testing.T) {
	dir := t.TempDir()
	env := filepath.Join(dir, ".env")
	content := "REACT_APP_TITLE=CARE\n" +
		"REACT_CARE_API_URL=https://careapi.ohc.network\n" +
		"REACT_RECAPTCHA_SITE_KEY=abc\n"
	if err := os.WriteFile(env, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	e := &Engine{}
	if err := e.stripBakedAPIURL(env); err != nil {
		t.Fatal(err)
	}
	out, _ := os.ReadFile(env)
	got := string(out)
	if strings.Contains(got, "REACT_CARE_API_URL") {
		t.Fatalf("baked API URL not stripped:\n%s", got)
	}
	if !strings.Contains(got, "REACT_APP_TITLE=CARE") || !strings.Contains(got, "REACT_RECAPTCHA_SITE_KEY=abc") {
		t.Fatalf("stripping removed unrelated lines:\n%s", got)
	}
	// missing file is not an error (nothing to strip)
	if err := e.stripBakedAPIURL(filepath.Join(dir, "nope.env")); err != nil {
		t.Fatalf("missing .env should be ignored, got %v", err)
	}
}

// ListBackups must pair manual files archives and surface pre-restore safety
// dumps, newest first.
func TestListBackupsKinds(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"care-manual-20260101-010000.dump",
		"files-manual-20260101-010000.tar.gz", // pairs with the manual dump
		"care-prerestore-20260202-020000.dump",
		"care-20260303-030000.dump",
		"files-20260303-030000.tar.gz",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := &Engine{Env: map[string]string{"BACKUP_DIR": dir}}
	got, err := e.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3, got %d: %+v", len(got), got)
	}
	if got[0].DBDump != "care-20260303-030000.dump" || got[0].FilesArchive == "" {
		t.Fatalf("newest daily not first or unpaired: %+v", got[0])
	}
	var manual, prerestore *Backup
	for i := range got {
		if strings.HasPrefix(got[i].DBDump, "care-manual-") {
			manual = &got[i]
		}
		if strings.HasPrefix(got[i].DBDump, "care-prerestore-") {
			prerestore = &got[i]
		}
	}
	if manual == nil || manual.FilesArchive != "files-manual-20260101-010000.tar.gz" {
		t.Fatalf("manual files archive not paired: %+v", manual)
	}
	if prerestore == nil || !strings.Contains(prerestore.Label, "pre-restore") {
		t.Fatalf("pre-restore dump mislabeled: %+v", prerestore)
	}
}

// appendToJSONList must add an entry once, be idempotent, and handle empties.
func TestAppendToJSONList(t *testing.T) {
	base := "DJANGO_ALLOWED_HOSTS=[\"care.local\",\"localhost\"]\nX=1\n"
	got := appendToJSONList(base, "DJANGO_ALLOWED_HOSTS", "192.168.1.9")
	if !strings.Contains(got, `["care.local","localhost","192.168.1.9"]`) {
		t.Fatalf("append failed:\n%s", got)
	}
	// idempotent
	if again := appendToJSONList(got, "DJANGO_ALLOWED_HOSTS", "192.168.1.9"); again != got {
		t.Fatalf("not idempotent:\n%s", again)
	}
	// unrelated lines untouched
	if !strings.Contains(got, "X=1") {
		t.Fatal("clobbered other lines")
	}
	// empty list
	empty := appendToJSONList("CSRF_TRUSTED_ORIGINS=[]\n", "CSRF_TRUSTED_ORIGINS", "http://h")
	if !strings.Contains(empty, `CSRF_TRUSTED_ORIGINS=["http://h"]`) {
		t.Fatalf("empty-list append failed:\n%s", empty)
	}
	// missing key is a no-op
	if out := appendToJSONList("A=1\n", "NOPE", "x"); out != "A=1\n" {
		t.Fatalf("missing key should be no-op, got %q", out)
	}
}

// get must resolve Env override > versions.env > default.
func TestGetResolution(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "versions.env"), []byte("# c\nBACKEND_IMAGE=pinned:v1\n"), 0o644)
	e := &Engine{Kit: dir}
	if got := e.backendImage(); got != "pinned:v1" {
		t.Fatalf("versions.env not honored: %q", got)
	}
	if got := e.frontendImage(); got != "care_fe:clinic" {
		t.Fatalf("default not used: %q", got)
	}
	e.Env = map[string]string{"BACKEND_IMAGE": "override:v2"}
	if got := e.backendImage(); got != "override:v2" {
		t.Fatalf("Env override not honored: %q", got)
	}
}

// ListBackups must pair a files archive to its same-timestamp dump, flag manual
// dumps as DB-only, ignore junk, and return newest first.
func TestListBackups(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{
		"care-20260101-010000.dump",        // daily, has files
		"files-20260101-010000.tar.gz",     // its pair
		"care-manual-20260215-120000.dump", // manual, DB only
		"files-20260630-030000.tar.gz",     // orphan archive (no dump) — ignored
		"care-20260630-030000.dump",        // daily, has files (newest)
		"notes.txt",                        // junk — ignored
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e := &Engine{Env: map[string]string{"BACKUP_DIR": dir}}
	got, err := e.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 backups, got %d: %+v", len(got), got)
	}
	// newest first
	if got[0].DBDump != "care-20260630-030000.dump" {
		t.Fatalf("not sorted newest-first: %q", got[0].DBDump)
	}
	if got[0].FilesArchive != "files-20260630-030000.tar.gz" {
		t.Fatalf("files archive not paired: %q", got[0].FilesArchive)
	}
	// the manual dump is DB-only
	var manual Backup
	for _, b := range got {
		if b.Manual {
			manual = b
		}
	}
	if manual.DBDump != "care-manual-20260215-120000.dump" || manual.FilesArchive != "" {
		t.Fatalf("manual backup mishandled: %+v", manual)
	}
}

// Restore must reject anything that isn't one of our own backup filenames, before
// it can reach a shell.
func TestRestoreRejectsBadNames(t *testing.T) {
	e := &Engine{Kit: t.TempDir()}
	for _, bad := range []string{"care.dump; rm -rf /", "files-20260101-010000.tar.gz", "evil"} {
		if err := e.Restore(bad, ""); err == nil {
			t.Fatalf("expected rejection for %q", bad)
		}
	}
}

// looksLikeSourceRepo must flag a dev checkout (so uninstall never nukes it) but
// not a managed kit.
func TestLooksLikeSourceRepo(t *testing.T) {
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !looksLikeSourceRepo(repo) {
		t.Fatal("source repo not detected")
	}
	if looksLikeSourceRepo(t.TempDir()) {
		t.Fatal("empty (managed-kit-like) dir flagged as source repo")
	}
}

// Uninstall with RemoveKit must delete a managed kit but refuse to delete a dir
// that looks like a source checkout — even when asked to. No compose file present,
// so this never touches Docker.
func TestUninstallKitRemovalGuard(t *testing.T) {
	// managed kit → removed.
	kit := filepath.Join(t.TempDir(), "kit")
	if err := os.MkdirAll(filepath.Join(kit, "care"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(kit, "backend.env"), []byte("x"), 0o644)
	e := &Engine{Kit: kit, Env: map[string]string{"BACKUP_DIR": t.TempDir()}}
	if err := e.Uninstall(UninstallOptions{RemoveKit: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kit); !os.IsNotExist(err) {
		t.Fatalf("managed kit not removed: %v", err)
	}

	// source checkout → left in place.
	repo := t.TempDir()
	os.Mkdir(filepath.Join(repo, ".git"), 0o755)
	e2 := &Engine{Kit: repo, Env: map[string]string{"BACKUP_DIR": t.TempDir()}}
	if err := e2.Uninstall(UninstallOptions{RemoveKit: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatalf("source checkout was removed: %v", err)
	}
}

// Real docker plumbing: drive compose for two light services, confirm the engine
// brings them up, then clean up.
//
// SAFETY: this is opt-in (CARE_INTEGRATION=1) and runs under an ISOLATED compose
// project name — NEVER the shared "care-clinic" project. A plain `go test` on a
// machine running a real clinic must never touch that stack: an earlier version
// of this test ran `compose down` on the shared project and tore a live clinic
// down. COMPOSE_PROJECT_NAME overrides the compose file's `name:`, so the test's
// containers/volumes are fully separate and cleaned up with `down -v`.
func TestComposeWiring(t *testing.T) {
	if os.Getenv("CARE_INTEGRATION") != "1" {
		t.Skip("integration test — set CARE_INTEGRATION=1 to run (spins up real containers)")
	}
	if exec.Command("docker", "version").Run() != nil {
		t.Skip("docker not available")
	}
	kit, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(kit, "docker-compose.yml")); err != nil {
		t.Skipf("kit not found at %s", kit)
	}
	project := fmt.Sprintf("care-clinic-selftest-%d", os.Getpid()) // never the real project
	var logs strings.Builder
	e := &Engine{
		Kit: kit,
		Env: map[string]string{"COMPOSE_PROJECT_NAME": project},
		Log: func(s string) { logs.WriteString(s + "\n") },
	}
	// -v: the test's own throwaway volumes, safe to remove (isolated project).
	t.Cleanup(func() { _ = e.dc("down", "-v", "--remove-orphans") })

	if err := e.dc("up", "-d", "db", "redis"); err != nil {
		t.Fatalf("compose up failed: %v\n%s", err, logs.String())
	}
	status, err := e.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(status, "db") || !strings.Contains(status, "redis") {
		t.Fatalf("services not in status:\n%s", status)
	}
}
