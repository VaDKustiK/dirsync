package localfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// RemoveAppData clears only known profile files and verifiable staging records.
// It never follows saved pair paths to remove directories.
func RemoveAppData(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || isLink(info) {
		return errors.New("application data is not a regular directory")
	}
	root, err := approve(dir)
	if err != nil {
		return err
	}
	defer root.Close()

	if staging, err := root.Lstat("staging"); err == nil {
		if isLink(staging) || !staging.IsDir() {
			return errors.New("the staging records directory has changed")
		}
		if err := RecoverStaging(filepath.Join(dir, "staging")); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	names := []string{"device.key", "trusted-devices.json", "directory-pairs.json"}
	for _, name := range names {
		info, err := root.Lstat(name)
		if err == nil && (!info.Mode().IsRegular() || isLink(info)) {
			return fmt.Errorf("the application data entry %s has changed", name)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	for _, name := range names {
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	// Leave directories and any files that are outside the profile allowlist.
	return nil
}
