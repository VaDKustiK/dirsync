package localfs

import (
	"io/fs"
	"os"
	"syscall"
)

func isLink(info fs.FileInfo) bool {
	attributes, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&fs.ModeSymlink != 0 || (ok && attributes.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0)
}

func openForHash(root *os.Root, name string) (*os.File, error) {
	return root.Open(name)
}
