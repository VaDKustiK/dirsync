package pairs

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const historyLimit = 20

// TransferRecord keeps a local summary without filenames or folder paths.
type TransferRecord struct {
	ID        string    `json:"id"`
	Ended     time.Time `json:"ended"`
	Outcome   string    `json:"outcome"`
	Automatic bool      `json:"automatic"`
	Completed int       `json:"completed"`
	Failed    int       `json:"failed"`
}

func (s *Service) rememberTransfer() {
	if s.closed || s.transfer.ID == "" {
		return
	}
	view := s.transfer
	next := s.copySettings()
	row := TransferRecord{view.ID, time.Now(), view.Phase, view.Automatic, view.Completed, view.Failed}
	next.History = append([]TransferRecord{row}, next.History[:min(len(next.History), historyLimit-1)]...)
	if err := s.save(next); err != nil && s.transfer.Message == "" {
		s.transfer.Message = "The result could not be saved to transfer history."
	}
}

func (s *Service) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copySettings()
	next.History = nil
	return s.save(next)
}

func (s *Service) DiagnosticSummary() string {
	status := s.devices.Status()
	var remaining int
	if entries, err := os.ReadDir(filepath.Join(s.dir, "staging")); err == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".partial.json") {
				remaining++
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("DirSync diagnostic summary\nPlatform: %s/%s\nGo: %s\nOnline: %t\nConnection: %s\nSaved pairs: %d\nTransfer state: %s\nStaging records: %d\n",
		runtime.GOOS, runtime.GOARCH, runtime.Version(), status.Online, status.Phase, len(s.config.Pairs), s.transfer.Phase, remaining)
}

func (s *Service) HasActiveTransfer() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outgoing != nil || s.incoming != nil
}
