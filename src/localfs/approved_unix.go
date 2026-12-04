//go:build linux || darwin

package localfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func canonicalRoot(root *os.Root) (string, error) {
	return filepath.EvalSymlinks(root.Name())
}

func folderIdentity(root *os.Root) (string, error) {
	dir, err := root.Open(".")
	if err != nil {
		return "", err
	}
	defer dir.Close()
	return fileIdentity(dir)
}

func fileIdentity(file *os.File) (string, error) {
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errors.New("could not identify the selected folder")
	}
	return fmt.Sprintf("%x:%x%s", stat.Dev, stat.Ino, fileBirth(file, stat)), nil
}
