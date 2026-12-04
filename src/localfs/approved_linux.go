package localfs

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func fileBirth(file *os.File, _ *syscall.Stat_t) string {
	var stat unix.Statx_t
	if err := unix.Statx(int(file.Fd()), "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &stat); err != nil || stat.Mask&unix.STATX_BTIME == 0 {
		return ""
	}
	return fmt.Sprintf(":%x:%x", stat.Btime.Sec, stat.Btime.Nsec)
}
