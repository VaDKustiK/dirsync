package localfs

import (
	"errors"
	"os"
	"path/filepath"
)

// PlaceNew publishes a complete, app-owned staging file in the same approved
// directory. The caller retains ownership of the staging name and cleanup.
// A filesystem that cannot create a hard link returns an error.
func PlaceNew(root *os.Root, staged, destination string) error {
	if !simpleName(staged) || !simpleName(destination) {
		return errors.New("placement requires two names within the same folder")
	}
	info, err := root.Lstat(staged)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || isLink(info) {
		return errors.New("staging entry must be a regular file")
	}
	return root.Link(staged, destination)
}

func simpleName(name string) bool {
	return name != "." && filepath.IsLocal(name) && filepath.Base(name) == name
}
