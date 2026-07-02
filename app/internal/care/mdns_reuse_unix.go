//go:build !windows

package care

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// mdnsReuseControl lets our socket share UDP 5353 with the OS mDNS responder.
// macOS/Linux need BOTH SO_REUSEADDR and SO_REUSEPORT for a second listener on a
// multicast port; each joined socket then receives its own copy of group traffic.
func mdnsReuseControl(_, _ string, c syscall.RawConn) error {
	var serr error
	if err := c.Control(func(fd uintptr) {
		_ = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, 1)
		serr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	}); err != nil {
		return err
	}
	return serr
}
