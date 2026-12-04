package localfs

import (
	"fmt"
	"os"
	"syscall"
)

func fileBirth(_ *os.File, stat *syscall.Stat_t) string {
	return fmt.Sprintf(":%x:%x", stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec)
}
