package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"runtime"
)

// Scope identifies the canonical folder and its ancestors without sharing
// native paths. It is exchanged only between instances on the same computer.
func (f ApprovedFolder) Scope() ([]string, error) {
	root, err := f.open()
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name, err := canonicalRoot(root)
	if err != nil {
		return nil, errors.New("could not resolve the folder to check for overlap")
	}
	var ancestry []string
	for {
		key := name
		if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
			key = pathKey(key)
		}
		digest := sha256.Sum256([]byte(key))
		ancestry = append(ancestry, hex.EncodeToString(digest[:16]))
		parent := filepath.Dir(name)
		if parent == name {
			return ancestry, nil
		}
		if len(ancestry) == 128 {
			return nil, errors.New("the folder path is too deeply nested to check for overlap")
		}
		name = parent
	}
}

func (f ApprovedFolder) CheckOverlap(other []string) error {
	if len(other) == 0 || len(other) > 128 {
		return errors.New("could not check both folder paths for overlap")
	}
	for _, id := range other {
		if data, err := hex.DecodeString(id); err != nil || len(data) != 16 {
			return errors.New("invalid folder overlap information")
		}
	}
	local, err := f.Scope()
	if err != nil {
		return err
	}
	for _, id := range other {
		if id == local[0] {
			return errors.New("choose separate folders that do not contain each other")
		}
	}
	for _, id := range local {
		if id == other[0] {
			return errors.New("choose separate folders that do not contain each other")
		}
	}
	return nil
}
