//go:build !windows

package localfs

import (
	"io/fs"
	"os"
	"syscall"
)

func isLink(info fs.FileInfo) bool {
	return info.Mode()&fs.ModeSymlink != 0
}

func openForHash(root *os.Root, name string) (*os.File, error) {
	// A concurrent replacement with a FIFO must not block verification.
	return root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
