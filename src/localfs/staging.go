package localfs

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func isStageName(name string) bool {
	token, ok := strings.CutPrefix(name, ".dirsync-")
	if !ok {
		return false
	}
	token, ok = strings.CutSuffix(token, ".partial")
	if !ok || len(token) != 26 {
		return false
	}
	for _, char := range token {
		if !(char >= 'A' && char <= 'Z') && !(char >= '2' && char <= '7') {
			return false
		}
	}
	return true
}

type stagingRecord struct {
	Folder   ApprovedFolder `json:"folder"`
	Relative string         `json:"relative"`
	ParentID string         `json:"parentId"`
	FileID   string         `json:"fileId"`
	Temp     string         `json:"temp"`
}

// Track persists the identity of the exclusive staging file before any
// contents arrive. Startup recovery never discovers candidates by filename alone.
func (s *StagedFile) Track(dir string) error {
	parentID, err := folderIdentity(s.parent)
	if err != nil {
		return err
	}
	fileID, err := fileIdentity(s.file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	record := stagingRecord{s.base, s.item.Path, parentID, fileID, s.temp}
	file, err := os.CreateTemp(dir, ".record-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := errors.Join(json.NewEncoder(file).Encode(record), file.Sync(), file.Close()); err != nil {
		return err
	}
	name := filepath.Join(dir, s.temp+".json")
	if err := os.Rename(file.Name(), name); err != nil {
		return err
	}
	s.record = name
	return nil
}

// RecoverStaging runs after the single-instance lock is acquired, before
// the application opens its window or starts listening for peers.
func RecoverStaging(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed bool
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".partial.json") {
			continue
		}
		name := filepath.Join(dir, entry.Name())
		if err := recoverRecord(name, entry.Name()); err != nil {
			failed = true
		}
	}
	if failed {
		return errors.New("some interrupted transfer files could not be recovered")
	}
	return nil
}

func recoverRecord(name, base string) error {
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	var record stagingRecord
	info, err := file.Stat()
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() > 128<<10 {
			err = errors.New("invalid staging record")
		} else {
			err = json.NewDecoder(file).Decode(&record)
		}
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	if record.Temp+".json" != base || !isStageName(record.Temp) ||
		record.ParentID == "" || record.FileID == "" || record.Relative == "." || !fs.ValidPath(record.Relative) {
		return errors.New("invalid staging record")
	}
	parent, _, err := record.Folder.openParent(record.Relative, false)
	if err != nil {
		return err
	}
	defer parent.Close()
	id, err := folderIdentity(parent)
	if err != nil || id != record.ParentID {
		return errors.New("the destination folder changed")
	}
	if err := recoverFile(parent, record.Temp, record.FileID); err != nil {
		return err
	}
	return os.Remove(name)
}

func recoverFile(parent *os.Root, name, recordedID string) error {
	before, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil || !before.Mode().IsRegular() || isLink(before) {
		return errors.New("the staging entry changed")
	}
	file, err := openForHash(parent, name)
	if err != nil {
		return err
	}
	id, err := fileIdentity(file)
	check, checkErr := file.Stat()
	file.Close()
	after, afterErr := parent.Lstat(name)
	if err != nil || checkErr != nil || afterErr != nil || id != recordedID ||
		!os.SameFile(before, check) || !os.SameFile(before, after) || isLink(after) {
		return errors.New("the staging entry changed")
	}
	return parent.Remove(name)
}
