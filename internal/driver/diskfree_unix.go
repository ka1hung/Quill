//go:build !windows

package driver

import "golang.org/x/sys/unix"

// DiskFree 回傳 dir 所在磁碟可用的位元組數；取不到時回傳 -1。
func DiskFree(dir string) int64 {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return -1
	}
	return int64(st.Bavail) * int64(st.Bsize)
}
