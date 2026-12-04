package localfs

import (
	"context"
	"errors"
	"fmt"
	"os"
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

	roots   [2]*os.Root
	picking bool
	cancel  context.CancelFunc
	closed  bool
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
	s.mu.Lock()
	if s.closed || s.picking || s.cancel != nil {
		s.mu.Unlock()
		return ScanResult{}, errors.New("scan is unavailable right now")
	}
	roots := s.roots
	if roots[0] == nil || roots[1] == nil {
		s.mu.Unlock()
		return ScanResult{}, errors.New("choose both folders first")
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.cancel = nil
		s.mu.Unlock()
	}()

	source, err := Scan(ctx, roots[0])
	if err != nil {
		return ScanResult{}, fmt.Errorf("scan source: %w", err)
	}
	destination, err := Scan(ctx, roots[1])
	if err != nil {
		return ScanResult{}, fmt.Errorf("scan destination: %w", err)
	}
	return ScanResult{Source: summarize(source), Destination: summarize(destination)}, nil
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
