//go:build linux || darwin

package localfs

import (
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func preserveModified(file *os.File, modified time.Time) {
	if !modified.IsZero() {
		stamp := unix.NsecToTimeval(modified.UnixNano())
		_ = unix.Futimes(int(file.Fd()), []unix.Timeval{stamp, stamp})
	}
}

func availableSpace(root *os.Root) (uint64, error) {
	dir, err := root.Open(".")
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	var status unix.Statfs_t
	if err := unix.Fstatfs(int(dir.Fd()), &status); err != nil {
		return 0, err
	}
	return uint64(status.Bavail) * uint64(status.Bsize), nil
}
