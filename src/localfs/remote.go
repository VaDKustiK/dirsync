package localfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
)

const snapshotLimit = 50_000

type Snapshot struct {
	Manifest Manifest          `json:"manifest"`
	Digests  map[string]string `json:"digests,omitempty"`
}

func (f ApprovedFolder) Snapshot(ctx context.Context, verified bool) (Snapshot, error) {
	root, err := f.open()
	if err != nil {
		return Snapshot{}, err
	}
	defer root.Close()
	manifest, err := scan(ctx, root, snapshotLimit)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot := Snapshot{Manifest: manifest}
	if verified {
		snapshot.Digests = make(map[string]string)
		for _, entry := range manifest.Entries {
			if err := ctx.Err(); err != nil {
				return Snapshot{}, err
			}
			if entry.Kind == "file" {
				if digest, err := hashFile(ctx, root, entry); err == nil {
					snapshot.Digests[entry.Path] = hex.EncodeToString(digest[:])
				}
			}
		}
	}
	return snapshot, ctx.Err()
}

func (s Snapshot) validate(ctx context.Context) error {
	if len(s.Manifest.Entries)+len(s.Manifest.Issues) > snapshotLimit || len(s.Digests) > len(s.Manifest.Entries) {
		return errors.New("folder metadata exceeds the comparison entry limit")
	}
	entries := make(map[string]string, len(s.Manifest.Entries))
	for _, entry := range s.Manifest.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !fs.ValidPath(entry.Path) || entry.Path == "." || entry.Size < 0 ||
			(entry.Kind != "file" && entry.Kind != "folder") || entries[entry.Path] != "" {
			return errors.New("invalid file metadata from the connected device")
		}
		entries[entry.Path] = entry.Kind
	}
	for _, issue := range s.Manifest.Issues {
		if !fs.ValidPath(issue.Path) || issue.Path == "." {
			return errors.New("invalid skipped entry from the connected device")
		}
	}
	for path, digest := range s.Digests {
		var decoded [sha256.Size]byte
		if len(digest) != hex.EncodedLen(len(decoded)) || entries[path] != "file" {
			return errors.New("invalid file digest from the connected device")
		}
		if _, err := hex.Decode(decoded[:], []byte(digest)); err != nil {
			return errors.New("invalid file digest from the connected device")
		}
	}
	return nil
}

type ComparisonPage = resultPage

type Preview struct {
	*transferPreview
}

func CompareSnapshots(ctx context.Context, source, destination Snapshot, targetOS string, verified bool) (*Preview, error) {
	if err := source.validate(ctx); err != nil {
		return nil, err
	}
	if err := destination.validate(ctx); err != nil {
		return nil, err
	}
	opts := compareOptions{targetOS: targetOS}
	if verified {
		opts.verify = func(_ context.Context, a, b Entry) (bool, error) {
			left, hasLeft := source.Digests[a.Path]
			right, hasRight := destination.Digests[b.Path]
			if !hasLeft || !hasRight {
				return false, errors.New("file digest unavailable")
			}
			return left == right, nil
		}
	}
	rows, err := compareManifests(ctx, source.Manifest, destination.Manifest, opts)
	if err != nil {
		return nil, err
	}
	return &Preview{newPreview(rows)}, nil
}

func (p *Preview) Page(revision uint64, filter, query string, number int) ComparisonPage {
	return p.page(revision, filter, query, number)
}

func (p *Preview) Select(id int, selected bool) error {
	return p.selectRow(id, selected)
}
