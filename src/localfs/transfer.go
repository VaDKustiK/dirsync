package localfs

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type TransferItem struct {
	Path     string    `json:"path"`
	Kind     string    `json:"kind"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified,omitempty"`
	Digest   string    `json:"digest,omitempty"`
}

func (p *Preview) Selection(source Snapshot) []TransferItem {
	return p.transferItems(source, false)
}

func (p *Preview) Eligible(source Snapshot) []TransferItem {
	return p.transferItems(source, true)
}

func (p *Preview) transferItems(source Snapshot, all bool) []TransferItem {
	entries := make(map[string]Entry, len(source.Manifest.Entries))
	for _, item := range source.Manifest.Entries {
		entries[item.Path] = item
	}
	var result []TransferItem
	for i, row := range p.rows {
		if (all || p.selected[i]) && row.Status == missing {
			entry := entries[row.Path]
			result = append(result, TransferItem{entry.Path, entry.Kind, entry.Size, entry.Modified, source.Digests[row.Path]})
		}
	}
	return result
}

func (i TransferItem) Validate(target string) error {
	if i.Size < 0 || i.Path == "." || !fs.ValidPath(i.Path) ||
		(i.Kind != "file" && (i.Kind != "folder" || i.Size != 0)) ||
		incompatiblePath(i.Path, target) != "" || strings.ContainsFunc(i.Path, func(r rune) bool { return r == 0 }) {
		return errors.New("invalid transfer entry")
	}
	for _, part := range strings.Split(i.Path, "/") {
		if isStageName(part) {
			return errors.New("a transfer cannot use a DirSync staging name")
		}
	}
	if i.Digest != "" {
		if decoded, err := hex.DecodeString(i.Digest); err != nil || len(decoded) != sha256.Size {
			return errors.New("invalid file checksum")
		}
	}
	return nil
}

func (f ApprovedFolder) CheckSpace(size int64) error {
	root, err := f.open()
	if err != nil {
		return err
	}
	defer root.Close()
	free, err := availableSpace(root)
	if err != nil {
		return errors.New("could not check destination space")
	}
	if uint64(size) > free {
		return errors.New("insufficient destination disk space")
	}
	return nil
}

// openParent walks one component at a time and rejects links and reparse points.
func (f ApprovedFolder) openParent(relative string, create bool) (*os.Root, string, error) {
	localName, err := filepath.Localize(relative)
	if err != nil || relative == "." {
		return nil, "", errors.New("invalid relative transfer path")
	}
	root, err := f.open()
	if err != nil {
		return nil, "", err
	}
	parent := path.Dir(relative)
	if parent != "." {
		for _, part := range strings.Split(parent, "/") {
			info, err := root.Lstat(part)
			if create && errors.Is(err, fs.ErrNotExist) {
				if err = root.Mkdir(part, 0755); err == nil || errors.Is(err, fs.ErrExist) {
					info, err = root.Lstat(part)
				}
			}
			if err != nil || !info.IsDir() || isLink(info) {
				root.Close()
				return nil, "", errors.New("an unsafe or unavailable folder blocks the path")
			}
			next, err := root.OpenRoot(part)
			root.Close()
			if err != nil {
				return nil, "", err
			}
			current, err := next.Lstat(".")
			if err != nil || !os.SameFile(info, current) {
				next.Close()
				return nil, "", errors.New("a parent folder changed during the transfer")
			}
			root = next
		}
	}
	return root, filepath.Base(localName), nil
}

type SourceFile struct {
	root *os.Root
	file *os.File
	name string
	info fs.FileInfo
	read int64
	hash hash.Hash
	item TransferItem
}

func (f ApprovedFolder) OpenSource(item TransferItem) (*SourceFile, error) {
	if err := item.Validate(runtime.GOOS); err != nil || item.Kind != "file" {
		return nil, errors.New("invalid source file")
	}
	root, name, err := f.openParent(item.Path, false)
	if err != nil {
		return nil, err
	}
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || isLink(info) || info.Size() != item.Size || !info.ModTime().Equal(item.Modified) {
		root.Close()
		return nil, errors.New("the source file changed; compare again")
	}
	file, err := openForHash(root, name)
	if err != nil {
		root.Close()
		return nil, err
	}
	current, err := file.Stat()
	if err != nil || !sameSource(info, current) {
		file.Close()
		root.Close()
		return nil, errors.New("the source file changed; compare again")
	}
	return &SourceFile{root: root, file: file, name: name, info: info, hash: sha256.New(), item: item}, nil
}

func sameSource(old, current fs.FileInfo) bool {
	return current != nil && !isLink(current) && current.Mode().IsRegular() && os.SameFile(old, current) &&
		old.Size() == current.Size() && old.ModTime().Equal(current.ModTime())
}

func (s *SourceFile) ReadChunk(limit int) ([]byte, error) {
	buffer := make([]byte, min(int64(limit), s.item.Size-s.read))
	if _, err := io.ReadFull(s.file, buffer); err != nil {
		return nil, errors.New("the source file changed while reading")
	}
	s.read += int64(len(buffer))
	s.hash.Write(buffer)
	return buffer, nil
}

func (s *SourceFile) Finish() (string, error) {
	current, err := s.file.Stat()
	named, nameErr := s.root.Lstat(s.name)
	digest := hex.EncodeToString(s.hash.Sum(nil))
	if err != nil || nameErr != nil || !sameSource(s.info, current) || !sameSource(s.info, named) ||
		s.read != s.item.Size || (s.item.Digest != "" && !strings.EqualFold(s.item.Digest, digest)) {
		return "", errors.New("the source file changed while reading")
	}
	return digest, nil
}

func (s *SourceFile) Close() {
	s.file.Close()
	s.root.Close()
}

type StagedFile struct {
	base       ApprovedFolder
	parent     *os.Root
	file       *os.File
	info       fs.FileInfo
	item       TransferItem
	name, temp string
	written    int64
	hash       hash.Hash
	record     string
}

func (f ApprovedFolder) Stage(item TransferItem) (*StagedFile, error) {
	if err := item.Validate(runtime.GOOS); err != nil || item.Kind != "file" {
		return nil, errors.New("invalid destination file")
	}
	parent, name, err := f.openParent(item.Path, true)
	if err != nil {
		return nil, err
	}
	if _, err := parent.Lstat(name); !errors.Is(err, fs.ErrNotExist) {
		parent.Close()
		return nil, errors.New("the destination already exists or cannot be checked")
	}
	temp := ".dirsync-" + rand.Text() + ".partial"
	file, err := parent.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		parent.Close()
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		parent.Close()
		return nil, err
	}
	return &StagedFile{base: f, parent: parent, file: file, info: info, item: item, name: name, temp: temp, hash: sha256.New()}, nil
}

func (s *StagedFile) WriteChunk(data []byte) error {
	if len(data) == 0 || int64(len(data)) > s.item.Size-s.written {
		return errors.New("unexpected transfer length")
	}
	n, err := s.file.Write(data)
	s.written += int64(n)
	s.hash.Write(data[:n])
	return err
}

func (s *StagedFile) Commit(ctx context.Context, checksum string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	digest := hex.EncodeToString(s.hash.Sum(nil))
	if s.written != s.item.Size || !strings.EqualFold(checksum, digest) ||
		(s.item.Digest != "" && !strings.EqualFold(s.item.Digest, digest)) {
		return errors.New("the transferred file checksum or size did not match")
	}
	preserveModified(s.file, s.item.Modified)
	if err := s.file.Sync(); err != nil {
		return err
	}
	if err := s.file.Close(); err != nil {
		return err
	}
	parent, _, err := s.base.openParent(s.item.Path, false)
	if err != nil {
		return err
	}
	defer parent.Close()
	current, err := parent.Lstat(s.temp)
	if err != nil || !os.SameFile(s.info, current) || current.Size() != s.item.Size || isLink(current) {
		return errors.New("the temporary transfer file changed")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return PlaceNew(parent, s.temp, s.name)
}

func (s *StagedFile) Close() {
	s.file.Close()
	current, err := s.parent.Lstat(s.temp)
	if err == nil && os.SameFile(s.info, current) {
		err = s.parent.Remove(s.temp)
	} else if err == nil {
		err = errors.New("the staging entry changed")
	}
	if s.record != "" && (err == nil || errors.Is(err, fs.ErrNotExist)) {
		os.Remove(s.record)
	}
	s.parent.Close()
}

func (f ApprovedFolder) CreateFolder(item TransferItem) error {
	if err := item.Validate(runtime.GOOS); err != nil || item.Kind != "folder" {
		return errors.New("invalid destination folder")
	}
	parent, name, err := f.openParent(item.Path, true)
	if err != nil {
		return err
	}
	defer parent.Close()
	return parent.Mkdir(name, 0755)
}

func (f ApprovedFolder) CheckSourceFolder(item TransferItem) error {
	if err := item.Validate(runtime.GOOS); err != nil || item.Kind != "folder" {
		return errors.New("invalid source folder")
	}
	root, name, err := f.openParent(item.Path, false)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil || !info.IsDir() || isLink(info) {
		return errors.New("the source folder changed; compare again")
	}
	return nil
}
