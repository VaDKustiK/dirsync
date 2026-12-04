package localfs

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

type Entry struct {
	Path     string    `json:"path"`
	Kind     string    `json:"kind"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
	info     fs.FileInfo
}

type Issue struct {
	ID     int    `json:"id"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type Manifest struct {
	Entries []Entry `json:"entries"`
	Issues  []Issue `json:"issues"`
	limit   int
}

var ErrSnapshotLimit = errors.New("the folder exceeds the comparison entry limit")

// Scan records metadata under an already-approved root. Paths are relative
// to that root and use slash separators.
func Scan(ctx context.Context, root *os.Root) (Manifest, error) {
	return scan(ctx, root, 0)
}

func scan(ctx context.Context, root *os.Root, limit int) (Manifest, error) {
	manifest := Manifest{limit: limit}
	if err := manifest.walk(ctx, root, ".", nil, nil); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func (m *Manifest) walk(ctx context.Context, root *os.Root, relative string, expected fs.FileInfo, ancestors []fs.FileInfo) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	actual, err := root.Lstat(".")
	if err != nil {
		return m.directoryError(relative, err)
	}
	if expected != nil && !os.SameFile(expected, actual) {
		m.skip(relative, "Folder changed during the scan")
		return nil
	}
	for _, ancestor := range ancestors {
		if os.SameFile(ancestor, actual) {
			m.skip(relative, "Folder loop")
			return nil
		}
	}
	ancestors = append(ancestors, actual)

	reader, err := root.Open(".")
	if err != nil {
		return m.directoryError(relative, err)
	}
	defer reader.Close()

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		children, readErr := reader.ReadDir(128)
		for _, child := range children {
			if err := ctx.Err(); err != nil {
				return err
			}
			if m.limit > 0 && len(m.Entries)+len(m.Issues) >= m.limit {
				return ErrSnapshotLimit
			}
			if err := m.visit(ctx, root, relative, child.Name(), ancestors); err != nil {
				return err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return ctx.Err()
		}
		if readErr != nil {
			return m.directoryError(relative, readErr)
		}
	}
}

func (m *Manifest) visit(ctx context.Context, dir *os.Root, parent, name string, ancestors []fs.FileInfo) error {
	relative := path.Join(parent, name)
	if isStageName(name) {
		m.skip(relative, "DirSync staging entry")
		return nil
	}
	if !utf8.ValidString(name) {
		m.skip(relative, "Name is not valid UTF-8")
		return nil
	}
	info, err := dir.Lstat(name)
	if err != nil {
		m.skip(relative, "Entry is unavailable")
		return nil
	}
	if isLink(info) {
		m.skip(relative, "Link or reparse point")
		return nil
	}
	switch {
	case info.IsDir():
		m.Entries = append(m.Entries, Entry{Path: relative, Kind: "folder", Modified: info.ModTime()})
		child, err := dir.OpenRoot(name)
		if err != nil {
			return m.directoryError(relative, err)
		}
		defer child.Close()
		return m.walk(ctx, child, relative, info, ancestors)
	case info.Mode().IsRegular():
		m.Entries = append(m.Entries, Entry{Path: relative, Kind: "file", Size: info.Size(), Modified: info.ModTime(), info: info})
	default:
		m.skip(relative, "Unsupported file type")
	}
	return nil
}

func (m *Manifest) directoryError(relative string, err error) error {
	if relative == "." {
		return err
	}
	m.skip(relative, "Folder is unavailable")
	return nil
}

func (m *Manifest) skip(relative, reason string) {
	m.Issues = append(m.Issues, Issue{ID: len(m.Issues), Path: strings.ToValidUTF8(relative, "\uFFFD"), Reason: reason})
}
