// Ambient types for the Wails bridge that the runtime injects on window.
// Go methods (main.App) are exposed as window.go.main.App.<Method> returning Promises;
// events go through window.runtime.

export {};

type DockerStatus = { ok: boolean; message: string };
type NameStatus = { ok: boolean; message: string; how: string };
type Health = { active: boolean; code: number; detail: string };
type AppState = { setup_done: boolean; mdns_name: string; docker: DockerStatus };
type Backup = {
  db_dump: string;
  files_archive: string;
  label: string;
  manual: boolean;
  size_bytes: number;
};
type Preflight = {
  docker: DockerStatus;
  compose: DockerStatus;
  git: DockerStatus;
  builds_locally: boolean;
  disk_free_gb: number;
  disk_ok: boolean;
  port80: boolean;
};
type AccessInfo = { ip: string; ip_url: string; mdns_url: string; mdns_resolves: boolean; qr_data_url: string };
type SystemInfo = {
  app_version: string;
  backend_image: string;
  frontend_image: string;
  disk_free_gb: number;
  disk_low: boolean;
};
type BackupStatus = {
  last_run: string;
  status: string;
  message: string;
  retention_days: number;
  age_hours: number;
  stale: boolean;
};

declare global {
  interface Window {
    go: {
      main: {
        App: {
          GetState(): Promise<AppState>;
          DockerStatus(): Promise<DockerStatus>;
          ComposeStatus(): Promise<DockerStatus>;
          GitStatus(): Promise<DockerStatus>;
          MDNSStatus(): Promise<NameStatus>;
          CareHealth(): Promise<Health>;
          Preflight(): Promise<Preflight>;
          AccessInfo(): Promise<AccessInfo>;
          SystemInfo(): Promise<SystemInfo>;
          BackupHealth(): Promise<BackupStatus>;
          AppVersion(): Promise<string>;
          CareAction(action: string): Promise<void>;
          CareStatus(): Promise<string>;
          RunSetup(
            mdnsName: string,
            adminPassword: string,
            installDir: string,
            backupDir: string,
          ): Promise<void>;
          ReadEnv(name: string): Promise<string>;
          WriteEnv(name: string, content: string): Promise<void>;
          ListBackups(): Promise<Backup[] | null>;
          ConfirmRestore(filesIncluded: boolean): Promise<boolean>;
          RestoreBackup(dbDump: string, filesArchive: string): Promise<void>;
          ConfirmUninstall(removeBackups: boolean): Promise<boolean>;
          RunUninstall(removeImages: boolean, removeBackups: boolean): Promise<void>;
          OpenURL(url: string): Promise<void>;
          ChooseFolder(title: string): Promise<string>;
          WasAutostartLaunched(): Promise<boolean>;
          AutostartEnabled(): Promise<boolean>;
          SetAutostart(on: boolean): Promise<void>;
        };
      };
    };
    runtime: {
      EventsOn(event: string, cb: (...data: any[]) => void): () => void;
      EventsEmit(event: string, ...data: any[]): void;
    };
  }
}
