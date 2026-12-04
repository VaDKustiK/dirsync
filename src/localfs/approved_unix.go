//go:build linux || darwin

package localfs

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func folderIdentity(root *os.Root) (string, error) {
	info, err := root.Stat(".")
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("could not identify the selected folder")
	}
	return fmt.Sprintf("%x:%x%s", stat.Dev, stat.Ino, folderBirth(root, stat)), nil
}
