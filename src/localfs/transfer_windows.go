package localfs

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

func preserveModified(file *os.File, modified time.Time) {
	if !modified.IsZero() {
		stamp := windows.NsecToFiletime(modified.UnixNano())
		_ = windows.SetFileTime(windows.Handle(file.Fd()), nil, nil, &stamp)
	}
}

func availableSpace(root *os.Root) (uint64, error) {
	name, err := windows.UTF16PtrFromString(root.Name())
	if err != nil {
		return 0, err
	}
	var free uint64
	err = windows.GetDiskFreeSpaceEx(name, &free, nil, nil)
	return free, err
}
