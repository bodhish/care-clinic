package care

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DockerStatus reports whether the Docker daemon is reachable.
type DockerStatus struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// DockerCheck is the one prerequisite the app can't bundle.
func (e *Engine) DockerCheck() DockerStatus {
	cmd := exec.Command("docker", "version", "--format", "{{.Server.Version}}")
	cmd.Env = e.baseEnv()
	HideWindow(cmd)
	out, err := cmd.Output()
	switch {
	case err == nil:
		return DockerStatus{OK: true, Message: "Docker " + strings.TrimSpace(string(out))}
	case isNotFound(err):
		return DockerStatus{OK: false, Message: "Docker not found — install Docker Desktop to continue."}
	default:
		return DockerStatus{OK: false, Message: "Docker is installed but not running — start Docker Desktop."}
	}
}

// ComposeCheck verifies the `docker compose` (v2) plugin is present. A daemon
// installed as bare docker.io / docker-ce without the compose plugin passes
// DockerCheck but fails every action; this catches it up front.
func (e *Engine) ComposeCheck() DockerStatus {
	cmd := exec.Command("docker", "compose", "version", "--short")
	cmd.Env = e.baseEnv()
	HideWindow(cmd)
	out, err := cmd.Output()
	if err == nil {
		return DockerStatus{OK: true, Message: "Docker Compose " + strings.TrimSpace(string(out))}
	}
	return DockerStatus{OK: false, Message: "The Docker Compose plugin is missing — install the docker-compose-plugin package (or update Docker Desktop)."}
}

func isNotFound(err error) bool {
	return strings.Contains(err.Error(), "executable file not found") ||
		strings.Contains(err.Error(), "cannot find the file")
}

// Health reports whether the app answers on :80 (through Caddy → backend /ping/).
type Health struct {
	Active bool   `json:"active"`
	Code   int    `json:"code"`
	Detail string `json:"detail"`
}

// Ping hits http://localhost/ping/ with a short timeout.
func (e *Engine) Ping() Health {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://localhost/ping/")
	if err != nil {
		return Health{Active: false, Code: 0, Detail: "nothing answering on :80"}
	}
	defer resp.Body.Close()
	if resp.StatusCode == 200 {
		return Health{Active: true, Code: 200, Detail: "healthy"}
	}
	return Health{Active: false, Code: resp.StatusCode, Detail: "HTTP " + strings.TrimSpace(resp.Status)}
}

// GitCheck reports whether git is available (only needed for BUILD_FROM_SOURCE).
func (e *Engine) GitCheck() DockerStatus {
	cmd := exec.Command("git", "--version")
	cmd.Env = e.baseEnv()
	HideWindow(cmd)
	out, err := cmd.Output()
	if err == nil {
		return DockerStatus{OK: true, Message: strings.TrimSpace(string(out))}
	}
	return DockerStatus{OK: false, Message: "Git not found — only needed when building CARE from source."}
}

// PortFree reports whether a TCP port on the host is available to bind. Setup
// binds :80 (Caddy) and :9100 (MinIO); a pre-existing web server on :80 (common
// on donated Windows boxes) would otherwise fail only after the whole start.
func PortFree(port string) bool {
	ln, err := net.Listen("tcp", "0.0.0.0:"+port)
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// LANIP returns the server's primary LAN IPv4 (the one a phone on the same WiFi
// would reach it on), or "" if it can't be determined. Uses a UDP dial to a
// non-routable target — no packets are sent; it just picks the outbound iface.
func LANIP() string {
	conn, err := net.Dial("udp", "192.168.255.255:9")
	if err == nil {
		defer conn.Close()
		if a, ok := conn.LocalAddr().(*net.UDPAddr); ok && a.IP.To4() != nil && !a.IP.IsLoopback() {
			return a.IP.String()
		}
	}
	// Fallback: first non-loopback private IPv4 on any interface.
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() && ipnet.IP.IsPrivate() {
			return ipnet.IP.String()
		}
	}
	return ""
}

// DiskFree returns the bytes free on the volume holding path (0 if unknown).
// Setup pulls/builds multi-GB images and Postgres grows over time, so the UI
// warns before the disk fills.
func DiskFree(path string) uint64 {
	for path != "" {
		if _, err := os.Stat(path); err == nil {
			break
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	return diskFree(path)
}

// BackupStatus is the machine-readable health the backup sidecar writes.
type BackupStatus struct {
	LastRun       string `json:"last_run"` // RFC3339, or "" if never
	Status        string `json:"status"`   // "ok" | "fail" | "unknown"
	Message       string `json:"message"`
	RetentionDays int    `json:"retention_days"`
	AgeHours      int    `json:"age_hours"` // hours since last_run (-1 if unknown)
	Stale         bool   `json:"stale"`     // last run older than ~2 daily cycles
}

// BackupHealth reads status.json from the backup folder so the panel can surface
// a stuck/failed backup instead of it hiding in container logs for weeks.
func (e *Engine) BackupHealth() BackupStatus {
	bs := BackupStatus{Status: "unknown", AgeHours: -1}
	b, err := os.ReadFile(filepath.Join(e.backupDir(), "status.json"))
	if err != nil {
		bs.Message = "no backup has run yet"
		return bs
	}
	_ = json.Unmarshal(b, &bs)
	if t, err := time.Parse(time.RFC3339, bs.LastRun); err == nil {
		age := time.Since(t)
		bs.AgeHours = int(age.Hours())
		bs.Stale = age > 50*time.Hour // > ~2 daily cycles
	}
	if bs.Status == "" {
		bs.Status = "unknown"
	}
	return bs
}

// NameStatus reports whether this machine is reachable as <name>.local, with a
// per-OS "how" the wizard shows when it isn't.
type NameStatus struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
	How     string `json:"how"`
}

// MDNSCheck verifies the server advertises <name>.local. It is INFORMATIONAL
// now (not a hard install gate): the frontend is host-relative, so devices that
// can't resolve .local reach the box by its LAN IP (which the app shows). Older
// Android phones in particular can't resolve .local at all.
func (e *Engine) MDNSCheck() NameStatus {
	name := e.mdnsName() // e.g. "care"
	full := name + ".local"
	switch runtime.GOOS {
	case "darwin":
		cur, _ := e.capture("scutil", "--get", "LocalHostName")
		if strings.EqualFold(cur, name) {
			return NameStatus{OK: true, Message: "This Mac is '" + full + "'"}
		}
		return NameStatus{OK: false,
			Message: "Not set (current name: '" + cur + "'). Devices can still use the IP below.",
			How:     "Optional: System Settings → General → Sharing → Local hostname → " + name + ". Or just use the server IP the app shows."}
	case "linux":
		cur, _ := e.capture("hostname")
		if strings.EqualFold(cur, name) {
			return NameStatus{OK: true, Message: "Hostname is '" + name + "' (" + full + ")"}
		}
		return NameStatus{OK: false,
			Message: "Hostname is '" + cur + "'. Devices can still use the IP below.",
			How:     "Optional: sudo hostnamectl set-hostname " + name + " && sudo systemctl enable --now avahi-daemon."}
	case "windows":
		if _, err := net.LookupHost(full); err == nil {
			return NameStatus{OK: true, Message: full + " resolves"}
		}
		return NameStatus{OK: false,
			Message: full + " isn't set up. Devices can still use the IP below.",
			How:     "Optional: set the WiFi network to Private and allow mDNS (UDP 5353). Or just share the server IP the app shows."}
	}
	return NameStatus{OK: false, Message: "unsupported OS"}
}
