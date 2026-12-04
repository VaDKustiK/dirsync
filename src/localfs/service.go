package localfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
)

const previewLimit = 50

type Summary struct {
	Files   int     `json:"files"`
	Folders int     `json:"folders"`
	Skipped int     `json:"skipped"`
	Entries []Entry `json:"entries"`
	Issues  []Issue `json:"issues"`
}

type ScanResult struct {
	Source      Summary `json:"source"`
	Destination Summary `json:"destination"`
}

// Service owns two session-only authorizations. Paths can enter it only
// through the native picker passed at app startup.
type Service struct {
	pick func(side string) (string, error)
	mu   sync.Mutex

	roots    [2]*os.Root
	picking  bool
	cancel   context.CancelFunc
	closed   bool
	preview  *transferPreview
	revision uint64
}

func NewService(pick func(side string) (string, error)) *Service {
	return &Service{pick: pick}
}

func (s *Service) SelectFolder(side string) (string, error) {
	var slot int
	switch side {
	case "source":
		slot = 0
	case "destination":
		slot = 1
	default:
		return "", errors.New("invalid folder role")
	}
	s.mu.Lock()
	if s.closed || s.picking || s.cancel != nil {
		s.mu.Unlock()
		return "", errors.New("folder selection is unavailable right now")
	}
	s.picking = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.picking = false
		s.mu.Unlock()
	}()

	name, err := s.pick(side)
	if err != nil || name == "" {
		return "", err
	}
	root, err := approve(name)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		root.Close()
		return "", errors.New("DirSync is closing")
	}
	if old := s.roots[slot]; old != nil {
		old.Close()
	}
	s.roots[slot] = root
	s.preview = nil
	return name, nil
}

func approve(name string) (*os.Root, error) {
	expected, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !expected.IsDir() || isLink(expected) {
		return nil, errors.New("choose a folder that is not a link")
	}
	root, err := os.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	actual, err := root.Lstat(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	if !os.SameFile(expected, actual) {
		root.Close()
		return nil, errors.New("folder changed during selection")
	}
	return root, nil
}

func (s *Service) ScanFolders(parent context.Context) (ScanResult, error) {
	ctx, roots, finish, err := s.beginScan(parent)
	if err != nil {
		return ScanResult{}, err
	}
	defer finish()
	source, destination, err := scanPair(ctx, roots)
	if err != nil {
		return ScanResult{}, err
	}
	return ScanResult{Source: summarize(source), Destination: summarize(destination)}, nil
}

func (s *Service) beginScan(parent context.Context) (context.Context, [2]*os.Root, func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.picking || s.cancel != nil {
		return nil, [2]*os.Root{}, nil, errors.New("scan is unavailable right now")
	}
	roots := s.roots
	if roots[0] == nil || roots[1] == nil {
		return nil, [2]*os.Root{}, nil, errors.New("choose both folders first")
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.preview = nil
	return ctx, roots, func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}, nil
}

func scanPair(ctx context.Context, roots [2]*os.Root) (Manifest, Manifest, error) {
	source, err := Scan(ctx, roots[0])
	if err != nil {
		return Manifest{}, Manifest{}, fmt.Errorf("scan source: %w", err)
	}
	destination, err := Scan(ctx, roots[1])
	if err != nil {
		return Manifest{}, Manifest{}, fmt.Errorf("scan destination: %w", err)
	}
	return source, destination, nil
}

func (s *Service) CompareFolders(parent context.Context, mode string) (resultPage, error) {
	if mode != "quick" && mode != "verified" {
		return resultPage{}, errors.New("invalid comparison mode")
	}
	ctx, roots, finish, err := s.beginScan(parent)
	if err != nil {
		return resultPage{}, err
	}
	defer finish()
	source, destination, err := scanPair(ctx, roots)
	if err != nil {
		return resultPage{}, err
	}
	options := compareOptions{targetOS: runtime.GOOS, probe: func(name string) (status, string) {
		return probeDestination(roots[1], name)
	}}
	if mode == "verified" {
		options.verify = func(ctx context.Context, a, b Entry) (bool, error) {
			return verifyFiles(ctx, roots, a, b)
		}
	}
	rows, err := compareManifests(ctx, source, destination, options)
	if err != nil {
		return resultPage{}, err
	}
	preview := newPreview(rows)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return resultPage{}, err
	}
	s.revision++
	s.preview = preview
	return preview.page(s.revision, "all", "", 0), nil
}

func (s *Service) ComparisonPage(revision uint64, filter, query string, page int) (resultPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preview == nil || revision != s.revision {
		return resultPage{}, errors.New("run a new comparison")
	}
	return s.preview.page(revision, filter, query, page), nil
}

func (s *Service) SelectPreviewItems(revision uint64, id int, selected bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preview == nil || revision != s.revision {
		return errors.New("run a new comparison")
	}
	return s.preview.selectRow(id, selected)
}

func (s *Service) CancelScan() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.preview = nil
	if s.cancel != nil {
		s.cancel()
	}
	var err error
	for _, root := range s.roots {
		if root != nil {
			err = errors.Join(err, root.Close())
		}
	}
	s.roots = [2]*os.Root{}
	return err
}

func summarize(m Manifest) Summary {
	summary := Summary{
		Skipped: len(m.Issues),
		Entries: append([]Entry{}, m.Entries[:min(previewLimit, len(m.Entries))]...),
		Issues:  append([]Issue{}, m.Issues[:min(previewLimit, len(m.Issues))]...),
	}
	for _, entry := range m.Entries {
		if entry.Kind == "folder" {
			summary.Folders++
		} else {
			summary.Files++
		}
	}
	return summary
}
