//go:build windows

package driver

import "golang.org/x/sys/windows"

// DiskFree 回傳 dir 所在磁碟可用的位元組數；取不到時回傳 -1。
func DiskFree(dir string) int64 {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return -1
	}
	var free, total, all uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &all); err != nil {
		return -1
	}
	return int64(free)
}
