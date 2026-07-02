// CARE Clinic control app — one window, two views (installer → panel), driven by
// the Go bridge (window.go.main.App) and Wails events (window.runtime).

const App = window.go.main.App;
const on = (event: string, cb: (...data: any[]) => void) => window.runtime.EventsOn(event, cb);

const $ = <T extends HTMLElement>(sel: string): T => {
  const el = document.querySelector<T>(sel);
  if (!el) throw new Error(`missing element: ${sel}`);
  return el;
};

type Backup = { db_dump: string; files_archive: string; label: string; manual: boolean; size_bytes: number };
type State = "running" | "partial" | "stopped" | "unknown";

let phase: "setup" | "panel" = "setup";

const wizard = $<HTMLDivElement>("#wizard");
const panel = $<HTMLDivElement>("#panel");
function showView(v: "wizard" | "panel"): void {
  wizard.hidden = v !== "wizard";
  panel.hidden = v !== "panel";
}

// Route streamed log lines to whichever view is visible.
const wlog = $<HTMLPreElement>("#wizard-log");
const logEl = $<HTMLPreElement>("#log");
function append(line: string): void {
  const el = panel.hidden ? wlog : logEl;
  el.textContent += line + "\n";
  el.scrollTop = el.scrollHeight;
}

// ===========================================================================
// Installer view — Docker preflight + a required admin password
// ===========================================================================
const install = $<HTMLButtonElement>("#install");
const dirPath = $<HTMLSpanElement>("#dirPath");
const backupPath = $<HTMLSpanElement>("#backupPath");

const dockerDot = $<HTMLSpanElement>("#dockerDot");
const dockerMsg = $<HTMLSpanElement>("#dockerMsg");
const preflightMsg = $<HTMLParagraphElement>("#preflightMsg");
const mdnsMsg = $<HTMLSpanElement>("#mdnsMsg");
const mdnsHow = $<HTMLParagraphElement>("#mdnsHow");
const adminpw = $<HTMLInputElement>("#adminpw");
const adminpw2 = $<HTMLInputElement>("#adminpw2");
const pwMsg = $<HTMLParagraphElement>("#pwMsg");

let installDir = "";
let backupDir = "";
let dockerOk = false;

function setDot(el: HTMLElement, ok: boolean): void {
  el.className = "dot " + (ok ? "running" : "stopped");
}

// The password is the one thing the operator must get right; validate as they type.
function passwordProblem(): string {
  const pw = adminpw.value;
  if (pw.length < 8) return "Password must be at least 8 characters.";
  if (pw.toLowerCase() === "admin") return "Pick something other than 'admin'.";
  if (pw !== adminpw2.value) return "The two passwords don't match.";
  return "";
}

function gate(): void {
  const pwProblem = passwordProblem();
  install.disabled = !(dockerOk && pwProblem === "");
  if (!dockerOk) {
    $("#install-note").textContent = "Start Docker Desktop, then Re-check.";
  } else if (pwProblem) {
    $("#install-note").textContent = pwProblem;
  } else {
    $("#install-note").textContent = "";
  }
}

// Preflight = Docker + compose plugin + free disk + port 80, all before a
// 5-minute setup can fail on something knowable up front.
async function checkDocker(): Promise<void> {
  dockerMsg.textContent = "checking…";
  preflightMsg.textContent = "";
  const p = await App.Preflight();
  dockerOk = p.docker.ok;
  setDot(dockerDot, p.docker.ok);
  dockerMsg.textContent = p.docker.message;

  const notes: string[] = [];
  if (p.docker.ok && !p.compose.ok) {
    dockerOk = false; // compose plugin missing → nothing will work
    notes.push(p.compose.message);
  }
  if (p.docker.ok && p.builds_locally && !p.git.ok) {
    dockerOk = false; // building CARE from source needs Git
    notes.push("Git is required to build CARE — install Git, then Re-check. (Only needed because this build compiles CARE locally so you can add plugins.)");
  }
  if (p.docker.ok && !p.disk_ok) {
    const need = p.builds_locally ? 15 : 8;
    notes.push(`Low disk space (${p.disk_free_gb} GB free) — CARE needs ~${need} GB to ${p.builds_locally ? "build" : "install"}. Free some space first.`);
  }
  if (p.docker.ok && !p.port80) {
    notes.push("Port 80 is already in use by another program — CARE needs it. Close the other web server (e.g. Skype, IIS) first.");
  }
  preflightMsg.textContent = notes.join("  ");
  gate();
}

async function checkMDNS(): Promise<void> {
  mdnsMsg.textContent = "checking…";
  const d = await App.MDNSStatus();
  mdnsMsg.textContent = d.message;
  mdnsHow.textContent = d.ok
    ? "Devices can reach the clinic at http://care.local — and always by the server's IP."
    : d.how;
}

$("#check-docker").addEventListener("click", () => void checkDocker());
$("#check-mdns").addEventListener("click", () => void checkMDNS());
adminpw.addEventListener("input", gate);
adminpw2.addEventListener("input", gate);

$("#choose-dir").addEventListener("click", () => {
  void (async () => {
    const sel = await App.ChooseFolder("Choose install folder");
    if (sel) {
      installDir = sel;
      dirPath.textContent = sel;
    }
  })();
});

$("#choose-backup").addEventListener("click", () => {
  void (async () => {
    const sel = await App.ChooseFolder("Choose backup folder");
    if (sel) {
      backupDir = sel;
      backupPath.textContent = sel;
    }
  })();
});

install.addEventListener("click", () => {
  if (install.disabled) return;
  void (async () => {
    // Re-verify Docker at the moment of install — it could have stopped since
    // the last check.
    install.disabled = true;
    $("#install-note").textContent = "Re-checking Docker…";
    await checkDocker();
    const pwProblem = passwordProblem();
    if (!dockerOk || pwProblem) {
      $("#install-note").textContent = pwProblem || "Docker isn't ready — fix the issue above and try again.";
      return;
    }

    install.disabled = true;
    $("#wizard-console").hidden = false;
    append("Starting one-time setup… (clones + builds CARE from source; 10–20 minutes the first time, needs internet once)");
    phase = "setup";
    void App.RunSetup("care.local", adminpw.value, installDir, backupDir).catch((e) =>
      append(`error: ${String(e)}`),
    );
  })();
});

// ===========================================================================
// Panel view — .env  <->  form
// ===========================================================================
type Entry = { kind: "comment" | "blank" | "kv"; raw?: string; key?: string; value?: string; isNew?: boolean };

function parseEnv(text: string): Entry[] {
  const lines = text.split(/\r?\n/);
  if (lines.length && lines[lines.length - 1] === "") lines.pop();
  return lines.map((line): Entry => {
    if (line.trim() === "") return { kind: "blank" };
    if (line.trimStart().startsWith("#")) return { kind: "comment", raw: line };
    const m = line.match(/^([A-Za-z_][A-Za-z0-9_]*)=(.*)$/);
    if (m) return { kind: "kv", key: m[1], value: m[2] };
    return { kind: "comment", raw: line };
  });
}

function serializeEnv(entries: Entry[]): string {
  const out = entries
    .map((e) => {
      if (e.kind === "comment") return e.raw ?? "";
      if (e.kind === "blank") return "";
      if (!e.key || e.key.trim() === "") return null;
      return `${e.key}=${e.value ?? ""}`;
    })
    .filter((l): l is string => l !== null);
  return out.join("\n") + "\n";
}

class EnvEditor {
  entries: Entry[] = [];
  constructor(
    private name: "backend" | "frontend",
    private container: HTMLElement,
  ) {}

  async load(): Promise<void> {
    try {
      this.entries = parseEnv(await App.ReadEnv(this.name));
    } catch (e) {
      this.entries = [{ kind: "comment", raw: `# could not read ${this.name}.env: ${String(e)}` }];
    }
    this.render();
  }

  render(): void {
    this.container.innerHTML = "";
    this.entries.forEach((e, idx) => {
      if (e.kind !== "kv") return;
      const row = document.createElement("div");
      row.className = "env-row";

      if (e.isNew) {
        const k = document.createElement("input");
        k.type = "text";
        k.placeholder = "NEW_KEY";
        k.value = e.key ?? "";
        k.className = "env-key-input";
        k.addEventListener("input", () => (this.entries[idx].key = k.value));
        row.appendChild(k);
      } else {
        const label = document.createElement("label");
        label.className = "env-key";
        label.textContent = e.key ?? "";
        row.appendChild(label);
      }

      const v = document.createElement("input");
      v.type = "text";
      v.value = e.value ?? "";
      v.className = "env-val-input";
      v.spellcheck = false;
      v.addEventListener("input", () => (this.entries[idx].value = v.value));
      row.appendChild(v);

      if (e.isNew) {
        const rm = document.createElement("button");
        rm.className = "ghost env-remove";
        rm.textContent = "×";
        rm.title = "remove";
        rm.addEventListener("click", () => {
          this.entries.splice(idx, 1);
          this.render();
        });
        row.appendChild(rm);
      }
      this.container.appendChild(row);
    });
  }

  add(): void {
    this.entries.push({ kind: "kv", key: "", value: "", isNew: true });
    this.render();
  }

  async save(): Promise<void> {
    await App.WriteEnv(this.name, serializeEnv(this.entries));
  }
}

const beEditor = new EnvEditor("backend", $("#be-form"));
const feEditor = new EnvEditor("frontend", $("#fe-form"));

// ===========================================================================
// Panel view — buttons + status
// ===========================================================================
const statusText = $<HTMLSpanElement>("#statusText");
const statusDot = $<HTMLSpanElement>("#dot");
const openLink = $<HTMLAnchorElement>("#openLink");
const autostartCb = $<HTMLInputElement>("#autostart");
const dockerBanner = $<HTMLDivElement>("#docker-banner");

let busy = false;
let lastState: State = "unknown";
let mdnsName = "care.local";

const restoreSelect = $<HTMLSelectElement>("#restore-select");
const uninstallImages = $<HTMLInputElement>("#uninstall-images");
const uninstallBackups = $<HTMLInputElement>("#uninstall-backups");
let backups: Backup[] = [];

const buttons = {
  start: $<HTMLButtonElement>("#btn-start"),
  stop: $<HTMLButtonElement>("#btn-stop"),
  restart: $<HTMLButtonElement>("#btn-restart"),
  rebuild: $<HTMLButtonElement>("#btn-rebuild-frontend"),
  backup: $<HTMLButtonElement>("#btn-backup-now"),
  beSave: $<HTMLButtonElement>("#be-save"),
  feSave: $<HTMLButtonElement>("#fe-save"),
  beAdd: $<HTMLButtonElement>("#be-add"),
  feAdd: $<HTMLButtonElement>("#fe-add"),
  restoreRun: $<HTMLButtonElement>("#restore-run"),
  restoreRefresh: $<HTMLButtonElement>("#restore-refresh"),
  uninstall: $<HTMLButtonElement>("#uninstall-run"),
};

function disableAll(): void {
  Object.values(buttons).forEach((b) => (b.disabled = true));
}

function applyState(state: State): void {
  const running = state === "running";
  const partial = state === "partial";
  const stopped = state === "stopped";
  buttons.start.disabled = busy || running || partial;
  buttons.stop.disabled = busy || stopped;
  buttons.restart.disabled = busy || stopped;
  buttons.backup.disabled = busy || stopped;
  buttons.rebuild.disabled = busy;
  buttons.beSave.disabled = busy;
  buttons.feSave.disabled = busy;
  buttons.beAdd.disabled = busy;
  buttons.feAdd.disabled = busy;
  buttons.restoreRefresh.disabled = busy;
  restoreSelect.disabled = busy;
  buttons.restoreRun.disabled = busy || restoreSelect.value === "";
  buttons.uninstall.disabled = busy;
  uninstallImages.disabled = busy;
  uninstallBackups.disabled = busy;

  statusDot.className = "dot " + (running ? "running" : partial ? "partial" : stopped ? "stopped" : "");
  statusText.textContent = running
    ? `running · reachable on the WiFi`
    : partial
      ? "starting / partial…"
      : stopped
        ? "stopped"
        : "checking…";
}

async function refresh(): Promise<void> {
  if (busy || panel.hidden) return;
  // Surface the #1 day-2 problem: Docker not running.
  try {
    const d = await App.DockerStatus();
    if (!d.ok) {
      dockerBanner.hidden = false;
      dockerBanner.textContent = "⚠ " + d.message;
    } else {
      dockerBanner.hidden = true;
    }
  } catch {
    /* ignore */
  }

  let state: State;
  try {
    const h = await App.CareHealth();
    if (h.active) {
      state = "running";
    } else {
      let ps = "";
      try {
        ps = await App.CareStatus();
      } catch {
        ps = "";
      }
      state = ps.trim() ? "partial" : "stopped";
    }
  } catch {
    state = "stopped";
  }
  lastState = state;
  applyState(state);
}

function setBusy(b: boolean): void {
  busy = b;
  if (b) disableAll();
  else applyState(lastState);
}

async function run(action: string): Promise<void> {
  if (busy) return;
  setBusy(true);
  append(`\n— ${actionLabel(action)} —`);
  try {
    await App.CareAction(action);
  } catch (e) {
    append(`error: ${String(e)}`);
    setBusy(false);
  }
}

function actionLabel(action: string): string {
  switch (action) {
    case "start": return "Starting CARE";
    case "stop": return "Stopping CARE";
    case "restart": return "Restarting CARE";
    case "rebuild-frontend": return "Updating the app";
    case "backup-now": return "Backing up now";
    default: return action;
  }
}

buttons.start.addEventListener("click", () => void run("start"));
buttons.stop.addEventListener("click", () => void run("stop"));
buttons.restart.addEventListener("click", () => void run("restart"));
buttons.rebuild.addEventListener("click", () => void run("rebuild-frontend"));
buttons.backup.addEventListener("click", () => void run("backup-now"));
buttons.beAdd.addEventListener("click", () => beEditor.add());
buttons.feAdd.addEventListener("click", () => feEditor.add());

buttons.beSave.addEventListener("click", () => {
  if (busy) return;
  void (async () => {
    try {
      await beEditor.save();
      append("\nsaved backend.env");
      await run("start");
    } catch (e) {
      append(`error saving backend.env: ${String(e)}`);
    }
  })();
});

buttons.feSave.addEventListener("click", () => {
  if (busy) return;
  void (async () => {
    try {
      await feEditor.save();
      append("\nsaved frontend.env");
      await run("rebuild-frontend");
    } catch (e) {
      append(`error saving frontend.env: ${String(e)}`);
    }
  })();
});

// ---- access card (IP + QR + name) -----------------------------------------
async function loadAccess(): Promise<void> {
  try {
    const a = await App.AccessInfo();
    $("#access-local").textContent = "http://localhost/";
    $("#access-ip").textContent = a.ip_url || "(no LAN connection detected)";
    // Only present care.local as usable if it actually resolves (this computer is
    // named "care"). Otherwise say so, so nobody is sent to a dead address.
    const mdns = $("#access-mdns");
    const mdnsRow = $("#access-mdns-row");
    if (a.mdns_resolves) {
      mdns.textContent = a.mdns_url;
      mdnsRow.classList.remove("access-off");
    } else {
      mdns.textContent = `${a.mdns_url} — not set up (use the address above)`;
      mdnsRow.classList.add("access-off");
    }
    const qr = $<HTMLImageElement>("#access-qr");
    if (a.qr_data_url) {
      qr.src = a.qr_data_url;
      qr.hidden = false;
    } else {
      qr.hidden = true;
    }
  } catch {
    /* ignore */
  }
}

// ---- health strip (backup / disk / versions) ------------------------------
async function loadHealth(): Promise<void> {
  try {
    const b = await App.BackupHealth();
    const dot = $("#backup-dot");
    const txt = $("#backup-health");
    if (b.status === "ok" && !b.stale) {
      dot.className = "health-dot ok";
      txt.textContent = `backups: healthy${b.age_hours >= 0 ? ` (${b.age_hours}h ago)` : ""}`;
    } else if (b.status === "unknown") {
      dot.className = "health-dot";
      txt.textContent = "backups: none yet";
    } else {
      dot.className = "health-dot " + (b.status === "fail" ? "bad" : "warn");
      txt.textContent = `backups: ${b.stale ? "overdue" : "failing"} — check the backup drive`;
    }
  } catch {
    /* ignore */
  }
  try {
    const s = await App.SystemInfo();
    const dd = $("#disk-dot");
    dd.className = "health-dot " + (s.disk_low ? "warn" : "ok");
    $("#disk-health").textContent = `disk: ${s.disk_free_gb} GB free`;
    $("#version-health").textContent = `version: ${s.app_version}`;
  } catch {
    /* ignore */
  }
}

// ---- restore from backup --------------------------------------------------
async function loadBackups(): Promise<void> {
  try {
    backups = (await App.ListBackups()) ?? []; // Go may return JSON null when empty
  } catch {
    backups = [];
  }
  restoreSelect.innerHTML = "";
  if (backups.length === 0) {
    restoreSelect.appendChild(new Option("No backups found", ""));
  } else {
    restoreSelect.appendChild(new Option("Choose a backup to restore…", ""));
    for (const b of backups) restoreSelect.appendChild(new Option(b.label, b.db_dump));
  }
  applyState(lastState); // refresh the Restore button's enabled state
}

async function runRestore(): Promise<void> {
  if (busy) return;
  const dump = restoreSelect.value;
  const b = backups.find((x) => x.db_dump === dump);
  if (!b) return;
  const ok = await App.ConfirmRestore(b.files_archive !== "");
  if (!ok) return;
  setBusy(true);
  append(`\n— Restoring from ${b.label} (a safety backup is taken first) —`);
  try {
    await App.RestoreBackup(b.db_dump, b.files_archive);
  } catch (e) {
    append(`error: ${String(e)}`);
    setBusy(false);
  }
}

restoreSelect.addEventListener("change", () => applyState(lastState));
buttons.restoreRefresh.addEventListener("click", () => void loadBackups());
buttons.restoreRun.addEventListener("click", () => void runRestore());

// ---- uninstall (danger zone) ----------------------------------------------
async function runUninstall(): Promise<void> {
  if (busy) return;
  const rmBackups = uninstallBackups.checked;
  const ok = await App.ConfirmUninstall(rmBackups);
  if (!ok) return;
  setBusy(true);
  append(`\n— Uninstalling everything —`);
  try {
    await App.RunUninstall(uninstallImages.checked, rmBackups);
  } catch (e) {
    append(`error: ${String(e)}`);
    setBusy(false);
  }
}
buttons.uninstall.addEventListener("click", () => void runUninstall());

$("#clear-log").addEventListener("click", () => {
  logEl.textContent = "";
});

openLink.addEventListener("click", (e) => {
  e.preventDefault();
  void App.OpenURL(openLink.href);
});

autostartCb.addEventListener("change", () => {
  void (async () => {
    const want = autostartCb.checked;
    try {
      await App.SetAutostart(want);
      append(want ? "\nStart at login: ON" : "\nStart at login: OFF");
    } catch (e) {
      append(`autostart error: ${String(e)}`);
    }
    await syncAutostart();
  })();
});

async function syncAutostart(): Promise<void> {
  try {
    autostartCb.checked = await App.AutostartEnabled();
  } catch {
    /* ignore */
  }
}

// ===========================================================================
// Events
// ===========================================================================
on("care-log", (line: string) => append(line));
on("care-done", (code: number) => {
  if (phase === "setup") {
    if (code !== 0) {
      append(`\n✖ Setup failed (exit ${code}). Fix the issue above and try again.`);
      install.disabled = false;
    }
    return; // success path handled by setup-done
  }
  append(`— done (exit ${code}) —`);
  setBusy(false);
  void refresh();
  void loadBackups();
  void loadHealth();
  void loadAccess();
});
on("setup-done", () => {
  append("\n✔ Setup complete — opening the control panel…");
  phase = "panel";
  showView("panel");
  void bootPanel();
});
on("uninstalled", () => {
  append("\n✔ Uninstalled — resetting to first-run setup…");
  setTimeout(() => window.location.reload(), 1800);
});

// ===========================================================================
// Boot
// ===========================================================================
async function bootPanel(): Promise<void> {
  const state = await App.GetState();
  mdnsName = state.mdns_name || "care.local";
  // The "Open" button runs on the SERVER machine, so it opens localhost — which
  // always works. care.local only resolves if this computer is named "care"
  // (most aren't), and phones use the LAN IP shown in the access card below.
  openLink.href = "http://localhost/";
  openLink.textContent = "Open on this computer ↗";

  await beEditor.load();
  await feEditor.load();
  await loadAccess();
  await loadHealth();
  await loadBackups();
  await refresh();
  await syncAutostart();

  try {
    if (await App.WasAutostartLaunched()) {
      // At login Docker Desktop usually isn't ready yet — wait for it (up to ~2
      // min) before trying to start, instead of a single doomed attempt.
      const h = await App.CareHealth();
      if (!h.active && !busy) {
        append("\nLaunched at startup — waiting for Docker, then starting CARE…");
        if (await waitForDocker(24, 5000)) {
          await run("start");
        } else {
          append("Docker didn't become ready — start it, then click Start.");
        }
      }
    }
  } catch {
    /* ignore */
  }
}

async function waitForDocker(tries: number, delayMs: number): Promise<boolean> {
  for (let i = 0; i < tries; i++) {
    try {
      if ((await App.DockerStatus()).ok) return true;
    } catch {
      /* ignore */
    }
    await new Promise((r) => setTimeout(r, delayMs));
  }
  return false;
}

async function boot(): Promise<void> {
  const state = await App.GetState();
  if (state.setup_done) {
    phase = "panel";
    showView("panel");
    await bootPanel();
  } else {
    phase = "setup";
    showView("wizard");
    await checkDocker();
    void checkMDNS();
  }
}

void boot();
setInterval(() => {
  void refresh();
}, 5_000);
setInterval(() => {
  if (!panel.hidden && !busy) void loadHealth();
}, 60_000);
