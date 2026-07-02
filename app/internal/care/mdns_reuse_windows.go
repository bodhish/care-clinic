//go:build windows

package care

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// mdnsReuseControl lets our socket share UDP 5353 with the Windows built-in mDNS
// responder (dnscache). Windows has no SO_REUSEPORT; SO_REUSEADDR alone permits
// binding a multicast port that's already in use and receiving group traffic.
func mdnsReuseControl(_, _ string, c syscall.RawConn) error {
	var serr error
	if err := c.Control(func(fd uintptr) {
		serr = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_REUSEADDR, 1)
	}); err != nil {
		return err
	}
	return serr
}
