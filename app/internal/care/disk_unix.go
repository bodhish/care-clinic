//go:build !windows

package care

import "golang.org/x/sys/unix"

// diskFree returns the bytes available to a non-root user on the filesystem
// holding path (0 on error).
func diskFree(path string) uint64 {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0
	}
	return st.Bavail * uint64(st.Bsize)
}
