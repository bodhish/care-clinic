// Command care is the terminal entrypoint to the CARE clinic engine — the Go
// replacement for care.sh. It runs the same engine the desktop app uses.
//
//	care setup | start | stop | restart | rebuild-backend | rebuild-frontend |
//	     status | backup-now | list-backups | restore <dump> [files.tar.gz] |
//	     uninstall [--images] [--backups] --yes
//
// The kit dir defaults to the current directory (override with CARE_CLINIC_DIR).
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"care-clinic/app/internal/care"
)

// version is stamped by the release pipeline via -ldflags "-X main.version=...".
var version = "dev"

// readOnly commands don't mutate the stack, so they skip the cross-process lock
// (they can run while a long setup/start is in progress).
var readOnly = map[string]bool{"status": true, "list-backups": true, "version": true}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	cmd := os.Args[1]
	if cmd == "version" {
		fmt.Println("care (CARE Clinic engine) " + version)
		return
	}

	kit := os.Getenv("CARE_CLINIC_DIR")
	if kit == "" {
		kit, _ = os.Getwd()
	}
	care.FixPath()
	e := &care.Engine{
		Kit: kit,
		Log: func(s string) { fmt.Println(s) },
	}

	// Mutating actions take the machine-wide lock so the CLI can't race the
	// desktop app / autostart on the same compose project.
	action := func() error { return dispatch(e, cmd, os.Args[2:]) }
	var err error
	if readOnly[cmd] {
		err = action()
	} else {
		err = e.WithLock(action)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func dispatch(e *care.Engine, cmd string, args []string) error {
	switch cmd {
	case "setup":
		return e.Setup()
	case "start":
		return e.Start()
	case "stop":
		return e.Stop()
	case "restart":
		return e.Restart()
	case "rebuild-backend":
		return e.RebuildBackend()
	case "rebuild-frontend":
		return e.RebuildFrontend()
	case "status":
		out, err := e.Status()
		if err == nil {
			fmt.Print(out)
		}
		return err
	case "backup-now":
		return e.BackupNow()
	case "list-backups":
		return listBackups(e)
	case "restore":
		return restore(e, args)
	case "uninstall":
		return uninstall(e, args)
	default:
		usage()
		os.Exit(1)
		return nil
	}
}

// listBackups prints the restorable points, newest first.
func listBackups(e *care.Engine) error {
	backups, err := e.ListBackups()
	if err != nil {
		return err
	}
	if len(backups) == 0 {
		fmt.Println("No backups found. Run `care backup-now` or wait for the daily backup.")
		return nil
	}
	fmt.Println("Restore one with: care restore <dump>")
	for _, b := range backups {
		fmt.Printf("  %-32s  %s\n", b.DBDump, b.Label)
	}
	return nil
}

// restore replays a backup. The files archive is optional: if omitted, the
// same-timestamp files-*.tar.gz is paired automatically when one exists.
func restore(e *care.Engine, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: care restore <care-*.dump> [files-*.tar.gz]")
	}
	dump, files := args[0], ""
	if len(args) >= 2 {
		files = args[1]
	} else if backups, err := e.ListBackups(); err == nil {
		// Match on basename — the operator may tab-complete a full path, while
		// ListBackups returns bare filenames.
		want := filepath.Base(dump)
		for _, b := range backups {
			if b.DBDump == want {
				files = b.FilesArchive
			}
		}
	}
	return e.Restore(dump, files)
}

// uninstall tears the install down. It removes the containers and ALL data
// volumes, so it refuses to run without an explicit --yes (there's no prompt).
func uninstall(e *care.Engine, args []string) error {
	opts := care.UninstallOptions{RemoveKit: true} // the source-repo guard protects a dev checkout
	yes := false
	for _, a := range args {
		switch a {
		case "--images":
			opts.RemoveImages = true
		case "--backups":
			opts.RemoveBackups = true
		case "--yes", "-y":
			yes = true
		default:
			return fmt.Errorf("unknown flag %q — usage: care uninstall [--images] [--backups] --yes", a)
		}
	}
	if !yes {
		fmt.Println("This removes CARE's containers and ALL data volumes (patient records + files).")
		fmt.Println("It also removes the installed files and downloaded source.")
		if opts.RemoveImages {
			fmt.Println("  + Docker images")
		}
		if opts.RemoveBackups {
			fmt.Println("  + the backup folder (recovery data — no way back after this)")
		} else {
			fmt.Println("  (backups are kept — pass --backups to remove them too)")
		}
		fmt.Println("\nRe-run with --yes to proceed.")
		return nil
	}
	return e.Uninstall(opts)
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: care [setup|start|stop|restart|rebuild-backend|rebuild-frontend|status|backup-now|list-backups|restore <dump> [files.tar.gz]|uninstall [--images] [--backups] --yes]")
}
