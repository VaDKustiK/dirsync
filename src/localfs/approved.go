package localfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ApprovedFolder is stored on the device that owns the folder.
type ApprovedFolder struct {
	Path string `json:"path"`
	ID   string `json:"id"`
}

func ApproveFolder(name string) (ApprovedFolder, error) {
	path, err := filepath.Abs(name)
	if err != nil {
		return ApprovedFolder{}, fmt.Errorf("resolve selected folder path: %w", err)
	}
	root, err := approve(path)
	if err != nil {
		return ApprovedFolder{}, fmt.Errorf("open selected folder: %w", err)
	}
	defer root.Close()
	id, err := folderIdentity(root)
	if err != nil {
		return ApprovedFolder{}, fmt.Errorf("identify selected folder: %w", err)
	}
	return ApprovedFolder{Path: path, ID: id}, nil
}

func (f ApprovedFolder) open() (*os.Root, error) {
	if f.ID == "" || !filepath.IsAbs(f.Path) {
		return nil, errors.New("choose the folder again")
	}
	root, err := approve(f.Path)
	if err != nil {
		return nil, errors.New("the approved folder is unavailable; choose it again")
	}
	id, err := folderIdentity(root)
	if err != nil || id != f.ID {
		root.Close()
		return nil, errors.New("the approved folder has changed; choose it again")
	}
	return root, nil
}
