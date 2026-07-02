package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"

	"care-clinic/app/internal/care"

	qrcode "github.com/skip2/go-qrcode"
	wruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// kitVersion is bumped whenever a MANAGED kit file (docker-compose.yml,
// Caddyfile, clinic_settings.py, versions.env, minio/, scripts/) changes shape,
// so an app upgrade re-unpacks those into an existing install instead of leaving
// a clinic running the old compose/Caddyfile/backup.sh forever.
const kitVersion = "2"

// App is the Wails bridge: every exported method is callable from the web UI as
// window.go.main.App.<Method>. It owns config persistence and drives the engine.
type App struct {
	ctx     context.Context
	kit     fs.FS // embedded deployment kit
	version string
	mdns    *care.MDNSResponder
}

func NewApp(kit fs.FS, version string) *App {
	care.FixPath() // make docker/git findable when launched from Finder/Explorer
	return &App{kit: kit, version: version}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.startMDNS() // advertise <name>.local so phones can reach the box by name
}

// startMDNS runs the embedded mDNS responder so <name>.local resolves to this
// machine on the LAN, with no computer rename. Best-effort: if the socket can't
// open, devices still use the LAN IP the panel shows.
func (a *App) startMDNS() {
	host := strings.TrimSuffix(a.loadConfig().MDNSName, ".local")
	if host == "" {
		host = "care"
	}
	if r, err := care.StartMDNS(host); err == nil {
		a.mdns = r
	}
}

// shutdown stops the responder when the app closes (Wails OnShutdown).
func (a *App) shutdown(ctx context.Context) { a.mdns.Stop() }

// AppVersion returns the desktop-app version (stamped by the release pipeline).
func (a *App) AppVersion() string { return a.version }

// --- persisted config -------------------------------------------------------

type Config struct {
	SetupDone  bool   `json:"setup_done"`
	MDNSName   string `json:"mdns_name"`
	InstallDir string `json:"install_dir"`
	BackupDir  string `json:"backup_dir"`
}

func (a *App) configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir, _ = os.UserHomeDir()
	}
	dir = filepath.Join(dir, "care-clinic")
	_ = os.MkdirAll(dir, 0o755)
	return filepath.Join(dir, "config.json")
}

func (a *App) loadConfig() Config {
	cfg := Config{MDNSName: "care.local"}
	b, err := os.ReadFile(a.configPath())
	if err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.MDNSName == "" {
		cfg.MDNSName = "care.local"
	}
	return cfg
}

func (a *App) saveConfig(cfg Config) error {
	b, _ := json.MarshalIndent(cfg, "", "  ")
	return os.WriteFile(a.configPath(), b, 0o644)
}

// --- kit location + first-run unpack ----------------------------------------

func (a *App) kitDir() string {
	if d := os.Getenv("CARE_CLINIC_DIR"); d != "" {
		return d
	}
	if cfg := a.loadConfig(); cfg.InstallDir != "" {
		return cfg.InstallDir
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base, _ = os.UserHomeDir()
	}
	return filepath.Join(base, "care-clinic", "kit")
}

// managedKitFiles are regenerated from the embedded kit on every app upgrade.
// They carry no user data — leaving them stale is what makes an upgraded clinic
// keep running the old compose/Caddyfile/backup.sh. The user-owned env files
// (backend.env, frontend.env) are NOT here: they hold generated secrets and
// operator edits, so they're only key-merged, never overwritten.
var managedKitFiles = []string{
	"docker-compose.yml", "Caddyfile", "clinic_settings.py",
	"versions.env", "minio", "scripts",
}

// ensureKit unpacks the embedded kit into the writable kit dir on first run,
// and on later app upgrades refreshes the managed files (compose/Caddyfile/…)
// while preserving user files — appending only brand-new keys to the env files.
func (a *App) ensureKit() (string, error) {
	dest := a.kitDir()
	versionFile := filepath.Join(dest, ".kit-version")

	if _, err := os.Stat(filepath.Join(dest, "docker-compose.yml")); err != nil {
		// First run — unpack everything.
		if err := a.unpackKit(dest, nil); err != nil {
			return dest, err
		}
		return dest, os.WriteFile(versionFile, []byte(kitVersion), 0o644)
	}

	// Existing install — refresh managed files if the embedded kit is newer.
	cur, _ := os.ReadFile(versionFile)
	if strings.TrimSpace(string(cur)) == kitVersion {
		return dest, nil
	}
	if err := a.unpackKit(dest, managedKitFiles); err != nil {
		return dest, err
	}
	for _, name := range []string{"backend.env", "frontend.env"} {
		if err := a.mergeEnvDefaults(dest, name); err != nil {
			return dest, err
		}
	}
	return dest, os.WriteFile(versionFile, []byte(kitVersion), 0o644)
}

// unpackKit writes the embedded kit to dest. If only is non-nil, only those
// top-level entries are written (used to refresh managed files on upgrade).
func (a *App) unpackKit(dest string, only []string) error {
	want := func(rel string) bool {
		if only == nil {
			return true
		}
		top := rel
		if i := strings.IndexByte(rel, '/'); i >= 0 {
			top = rel[:i]
		}
		for _, o := range only {
			if top == o {
				return true
			}
		}
		return false
	}
	return fs.WalkDir(a.kit, "kit", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, "kit"), "/")
		if rel == "" || (d.IsDir() && !want(rel)) {
			if rel != "" && d.IsDir() && !want(rel) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && !want(rel) {
			return nil
		}
		target := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(a.kit, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(rel, ".sh") {
			mode = 0o755
		}
		return os.WriteFile(target, data, mode)
	})
}

// mergeEnvDefaults appends KEY=default lines from the embedded template that a
// user's existing env file is missing (e.g. a new setting added in an app
// update), without touching any existing value. It never removes or rewrites
// existing lines, so generated secrets and operator edits survive.
func (a *App) mergeEnvDefaults(dest, name string) error {
	tmpl, err := fs.ReadFile(a.kit, "kit/"+name)
	if err != nil {
		return nil // template not present — nothing to merge
	}
	existingBytes, err := os.ReadFile(filepath.Join(dest, name))
	if err != nil {
		return nil // no user file yet — first-run unpack already wrote it
	}
	have := map[string]bool{}
	for _, line := range strings.Split(string(existingBytes), "\n") {
		if k, _, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			have[strings.TrimSpace(k)] = true
		}
	}
	var add []string
	for _, line := range strings.Split(string(tmpl), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && !have[strings.TrimSpace(k)] {
			add = append(add, line)
		}
	}
	if len(add) == 0 {
		return nil
	}
	merged := string(existingBytes)
	if !strings.HasSuffix(merged, "\n") {
		merged += "\n"
	}
	merged += "\n# --- added by an app update ---\n" + strings.Join(add, "\n") + "\n"
	return os.WriteFile(filepath.Join(dest, name), []byte(merged), 0o600)
}

// engine builds an Engine bound to the kit dir, streaming logs to the UI.
func (a *App) engine(extra map[string]string) *care.Engine {
	env := map[string]string{}
	if cfg := a.loadConfig(); cfg.BackupDir != "" {
		env["BACKUP_DIR"] = cfg.BackupDir
	}
	for k, v := range extra {
		env[k] = v
	}
	return &care.Engine{
		Kit: a.kitDir(),
		Env: env,
		Log: func(s string) { wruntime.EventsEmit(a.ctx, "care-log", s) },
	}
}

// --- state the installer/panel read on load ---------------------------------

type AppState struct {
	SetupDone bool              `json:"setup_done"`
	MDNSName  string            `json:"mdns_name"`
	Docker    care.DockerStatus `json:"docker"`
}

func (a *App) GetState() AppState {
	cfg := a.loadConfig()
	return AppState{
		SetupDone: cfg.SetupDone,
		MDNSName:  cfg.MDNSName,
		Docker:    a.engine(nil).DockerCheck(),
	}
}

func (a *App) DockerStatus() care.DockerStatus  { return a.engine(nil).DockerCheck() }
func (a *App) ComposeStatus() care.DockerStatus { return a.engine(nil).ComposeCheck() }
func (a *App) GitStatus() care.DockerStatus     { return a.engine(nil).GitCheck() }
func (a *App) MDNSStatus() care.NameStatus      { return a.engine(nil).MDNSCheck() }
func (a *App) CareHealth() care.Health          { return a.engine(nil).Ping() }
func (a *App) BackupHealth() care.BackupStatus  { return a.engine(nil).BackupHealth() }

// AccessInfo tells the operator every way devices can reach the clinic — the
// LAN IP (works on every phone, including ones that can't resolve .local), the
// care.local name, and a QR code (PNG data URL) for the IP address so staff can
// scan instead of typing.
type AccessInfo struct {
	IP           string `json:"ip"`
	IPURL        string `json:"ip_url"`
	MDNSURL      string `json:"mdns_url"`
	MDNSResolves bool   `json:"mdns_resolves"` // does <name>.local actually resolve here?
	QRDataURL    string `json:"qr_data_url"`
}

func (a *App) AccessInfo() AccessInfo {
	cfg := a.loadConfig()
	name := cfg.MDNSName
	if name == "" {
		name = "care.local"
	}
	info := AccessInfo{MDNSURL: "http://" + name + "/"}
	// care.local only resolves if this computer advertises it (i.e. is named
	// "care"). Check, so the UI can lead with the LAN IP instead of a dead name.
	if _, err := net.LookupHost(strings.TrimSuffix(name, "/")); err == nil {
		info.MDNSResolves = true
	}
	if ip := care.LANIP(); ip != "" {
		info.IP = ip
		info.IPURL = "http://" + ip + "/"
		// The QR points at the IP — the address that works on every device,
		// including older Android phones that can't resolve .local at all.
		if png, err := qrcode.Encode(info.IPURL, qrcode.Medium, 220); err == nil {
			info.QRDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	return info
}

// SystemInfo surfaces the operational health a clinic box needs visible: free
// disk on the backup + data volumes, and the versions that are running.
type SystemInfo struct {
	AppVersion    string `json:"app_version"`
	BackendImage  string `json:"backend_image"`
	FrontendImage string `json:"frontend_image"`
	DiskFreeGB    int    `json:"disk_free_gb"`
	DiskLow       bool   `json:"disk_low"`
}

func (a *App) SystemInfo() SystemInfo {
	free := care.DiskFree(a.kitDir())
	gb := int(free / (1 << 30))
	be, fe := a.kitImageVersions()
	return SystemInfo{
		AppVersion:    a.version,
		BackendImage:  be,
		FrontendImage: fe,
		DiskFreeGB:    gb,
		DiskLow:       free > 0 && free < 5*(1<<30), // < 5 GB
	}
}

// kitImageVersions reads the pinned image tags from the installed versions.env.
func (a *App) kitImageVersions() (backend, frontend string) {
	b, err := os.ReadFile(filepath.Join(a.kitDir(), "versions.env"))
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if k, v, ok := strings.Cut(line, "="); ok {
			switch strings.TrimSpace(k) {
			case "BACKEND_IMAGE":
				backend = strings.TrimSpace(v)
			case "FRONTEND_IMAGE":
				frontend = strings.TrimSpace(v)
			}
		}
	}
	return backend, frontend
}

// Preflight bundles the pre-setup checks the wizard runs so a run can't fail 15
// minutes in on something knowable up front: Docker + its compose plugin, Git
// (when building locally), enough free disk, and that port 80 is available.
type Preflight struct {
	Docker        care.DockerStatus `json:"docker"`
	Compose       care.DockerStatus `json:"compose"`
	Git           care.DockerStatus `json:"git"`
	BuildsLocally bool              `json:"builds_locally"`
	DiskFreeGB    int               `json:"disk_free_gb"`
	DiskOK        bool              `json:"disk_ok"`
	Port80        bool              `json:"port80"`
}

func (a *App) Preflight() Preflight {
	e := a.engine(nil)
	builds := a.buildsLocally()
	// Local builds write git checkouts + docker build cache under the kit dir and
	// need noticeably more room than a pull; ask for more headroom then.
	needGB := uint64(8)
	if builds {
		needGB = 15
	}
	free := care.DiskFree(a.kitDir())
	return Preflight{
		Docker:        e.DockerCheck(),
		Compose:       e.ComposeCheck(),
		Git:           e.GitCheck(),
		BuildsLocally: builds,
		DiskFreeGB:    int(free / (1 << 30)),
		DiskOK:        free == 0 || free >= needGB*(1<<30), // 0 = couldn't read
		Port80:        care.PortFree("80"),
	}
}

// buildsLocally reports whether setup will build the CARE images from source
// (the default) vs pull prebuilt ones — read from the embedded kit's versions.env
// so the wizard knows before the kit is unpacked.
func (a *App) buildsLocally() bool {
	// Explicit process/env override wins (matches the engine's resolution).
	if v := os.Getenv("BUILD_FROM_SOURCE"); v != "" {
		return v == "1"
	}
	if b, err := fs.ReadFile(a.kit, "kit/versions.env"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "BUILD_FROM_SOURCE" {
				return strings.TrimSpace(v) == "1"
			}
		}
	}
	return true // default is build-from-source
}

// --- actions (async; stream logs, finish with a care-done event) ------------

var allowed = map[string]bool{
	"start": true, "stop": true, "restart": true,
	"rebuild-backend": true, "rebuild-frontend": true, "backup-now": true,
}

func (a *App) run(e *care.Engine, fn func() error, markSetup bool) {
	go func() {
		code := 0
		// WithLock serialises against the CLI, autostart, and a second app window
		// so two mutating actions never race the same compose project.
		if err := e.WithLock(fn); err != nil {
			wruntime.EventsEmit(a.ctx, "care-log", "error: "+err.Error())
			code = 1
		}
		if markSetup && code == 0 {
			cfg := a.loadConfig()
			cfg.SetupDone = true
			_ = a.saveConfig(cfg)
			wruntime.EventsEmit(a.ctx, "setup-done", true)
		}
		wruntime.EventsEmit(a.ctx, "care-done", code)
	}()
}

// CareAction runs one whitelisted action against the existing kit.
func (a *App) CareAction(action string) error {
	if !allowed[action] {
		return errString("action not allowed: " + action)
	}
	if _, err := os.Stat(filepath.Join(a.kitDir(), "docker-compose.yml")); err != nil {
		return errString("not set up yet — run the first-time setup")
	}
	e := a.engine(nil)
	a.run(e, actionFunc(e, action), false)
	return nil
}

func actionFunc(e *care.Engine, action string) func() error {
	switch action {
	case "start":
		return e.Start
	case "stop":
		return e.Stop
	case "restart":
		return e.Restart
	case "rebuild-backend":
		return e.RebuildBackend
	case "rebuild-frontend":
		return e.RebuildFrontend
	case "backup-now":
		return e.BackupNow
	}
	return func() error { return errString("unknown action") }
}

// RunSetup persists the wizard's choices, unpacks the kit, then runs setup+start.
func (a *App) RunSetup(mdnsName, adminPassword, installDir, backupDir string) error {
	mdns := strings.TrimSpace(mdnsName)
	if mdns == "" {
		mdns = "care.local"
	}
	host := strings.TrimSuffix(mdns, ".local")

	cfg := a.loadConfig()
	cfg.MDNSName = mdns
	if strings.TrimSpace(installDir) != "" {
		cfg.InstallDir = filepath.Join(strings.TrimSpace(installDir), "CARE Clinic")
	}
	if strings.TrimSpace(backupDir) != "" {
		cfg.BackupDir = filepath.Join(strings.TrimSpace(backupDir), "care-db-backups")
	}
	// A blank or default admin password guards real patient records on a shared
	// WiFi — refuse it. The wizard also enforces this, but never trust the client.
	adminPw := strings.TrimSpace(adminPassword)
	if len(adminPw) < 8 || strings.EqualFold(adminPw, "admin") {
		return errString("choose an admin password of at least 8 characters (not 'admin')")
	}

	if err := a.saveConfig(cfg); err != nil {
		return err
	}
	if _, err := a.ensureKit(); err != nil {
		return err
	}

	e := a.engine(map[string]string{
		"CARE_MDNS_NAME":      host,
		"CARE_ADMIN_PASSWORD": adminPw,
		"CARE_NO_MDNS":        "1", // the desktop app owns naming; don't sudo-rename here
	})
	a.run(e, func() error {
		if err := e.Setup(); err != nil {
			return err
		}
		return e.Start()
	}, true)
	return nil
}

func (a *App) CareStatus() (string, error) { return a.engine(nil).Status() }

// --- restore ----------------------------------------------------------------

// ListBackups returns the restorable points in the backup folder (newest first)
// for the panel's restore dropdown.
func (a *App) ListBackups() ([]care.Backup, error) {
	if _, err := os.Stat(filepath.Join(a.kitDir(), "docker-compose.yml")); err != nil {
		return nil, nil // not set up yet — no backups to offer
	}
	return a.engine(nil).ListBackups()
}

// ConfirmRestore shows a native yes/no dialog before a destructive restore, so
// the (irreversible) data replacement is never a single stray click.
func (a *App) ConfirmRestore(filesIncluded bool) bool {
	what := "the current database"
	if filesIncluded {
		what = "the current database and uploaded files"
	}
	sel, err := wruntime.MessageDialog(a.ctx, wruntime.MessageDialogOptions{
		Type:          wruntime.QuestionDialog,
		Title:         "Restore from backup?",
		Message:       "This replaces " + what + " with the selected backup and cannot be undone.\nCARE will be stopped during the restore, then restarted.\n\nContinue?",
		Buttons:       []string{"Restore", "Cancel"},
		DefaultButton: "Cancel",
	})
	return err == nil && sel == "Restore"
}

// RestoreBackup runs an async restore of the chosen dump (+ optional files
// archive), streaming logs and finishing with a care-done event.
func (a *App) RestoreBackup(dbDump, filesArchive string) error {
	if _, err := os.Stat(filepath.Join(a.kitDir(), "docker-compose.yml")); err != nil {
		return errString("not set up yet — run the first-time setup")
	}
	e := a.engine(nil)
	a.run(e, func() error { return e.Restore(dbDump, filesArchive) }, false)
	return nil
}

// --- uninstall --------------------------------------------------------------

// ConfirmUninstall shows a stern native warning before the (irreversible) teardown.
func (a *App) ConfirmUninstall(removeBackups bool) bool {
	msg := "This permanently deletes CARE and all of its data:\n" +
		"• every container and data volume (patient records + uploaded files)\n" +
		"• the installed files and downloaded source\n"
	if removeBackups {
		msg += "• your backups — there will be NO way to recover the data\n"
	} else {
		msg += "\nYour backups are kept.\n"
	}
	msg += "\nThis cannot be undone. Continue?"
	sel, err := wruntime.MessageDialog(a.ctx, wruntime.MessageDialogOptions{
		Type:          wruntime.WarningDialog,
		Title:         "Uninstall CARE Clinic?",
		Message:       msg,
		Buttons:       []string{"Uninstall", "Cancel"},
		DefaultButton: "Cancel",
	})
	return err == nil && sel == "Uninstall"
}

// RunUninstall tears the install down (async, streaming logs), then clears the
// app's own state — autostart entry and saved config — and signals the UI to
// reset to first-run via an "uninstalled" event.
func (a *App) RunUninstall(removeImages, removeBackups bool) error {
	e := a.engine(nil)
	go func() {
		err := e.WithLock(func() error {
			return e.Uninstall(care.UninstallOptions{
				RemoveImages:  removeImages,
				RemoveKit:     true,
				RemoveBackups: removeBackups,
			})
		})
		if err != nil {
			// Uninstall refused (e.g. Docker down) — do NOT clear app state, so the
			// user can fix the issue and retry without a wedged half-uninstall.
			wruntime.EventsEmit(a.ctx, "care-log", "error: "+err.Error())
			wruntime.EventsEmit(a.ctx, "care-done", 1)
			return
		}
		_ = a.SetAutostart(false)     // remove the login-item, if any
		_ = os.Remove(a.configPath()) // forget setup — next launch shows the wizard
		wruntime.EventsEmit(a.ctx, "care-log", "")
		wruntime.EventsEmit(a.ctx, "care-log", "✔ Uninstalled. This computer's name was not changed back.")
		wruntime.EventsEmit(a.ctx, "uninstalled", true)
	}()
	return nil
}

// --- env editing ------------------------------------------------------------

func (a *App) envPath(name string) (string, error) {
	switch name {
	case "backend":
		return filepath.Join(a.kitDir(), "backend.env"), nil
	case "frontend":
		return filepath.Join(a.kitDir(), "frontend.env"), nil
	}
	return "", errString("unknown env file: " + name)
}

func (a *App) ReadEnv(name string) (string, error) {
	p, err := a.envPath(name)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	return string(b), err
}

func (a *App) WriteEnv(name, content string) error {
	p, err := a.envPath(name)
	if err != nil {
		return err
	}
	return os.WriteFile(p, []byte(content), 0o644)
}

// --- misc UI helpers --------------------------------------------------------

func (a *App) OpenURL(url string) { wruntime.BrowserOpenURL(a.ctx, url) }

func (a *App) ChooseFolder(title string) string {
	dir, err := wruntime.OpenDirectoryDialog(a.ctx, wruntime.OpenDialogOptions{Title: title})
	if err != nil {
		return ""
	}
	return dir
}

func (a *App) WasAutostartLaunched() bool {
	for _, arg := range os.Args {
		if arg == "--autostart" {
			return true
		}
	}
	return false
}

type errString string

func (e errString) Error() string { return string(e) }
