//go:build windows

package care

import "golang.org/x/sys/windows"

// diskFree returns the bytes available to the caller on the volume holding path
// (0 on error).
func diskFree(path string) uint64 {
	var freeForCaller, total, totalFree uint64
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	if err := windows.GetDiskFreeSpaceEx(p, &freeForCaller, &total, &totalFree); err != nil {
		return 0
	}
	return freeForCaller
}
