//go:build windows

package care

import (
	"os/exec"
	"syscall"
)

// HideWindow stops a child process (docker.exe, git.exe, reg.exe) from flashing
// its own console window. A Wails production build links with -H windowsgui and
// so has no console of its own; without this, every exec pops a black box on a
// non-technical operator's screen. CREATE_NO_WINDOW = 0x08000000.
func HideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
