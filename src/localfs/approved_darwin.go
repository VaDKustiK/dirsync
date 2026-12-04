package localfs

import (
	"fmt"
	"os"
	"syscall"
)

func folderBirth(_ *os.Root, stat *syscall.Stat_t) string {
	return fmt.Sprintf(":%x:%x", stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec)
}
