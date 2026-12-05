package pairs

import (
	"errors"
	"os"
	"runtime"

	"dirsync/src/localfs"
)

func (s *Service) InstallationPlatform() string {
	if runtime.GOOS == "linux" && os.Getenv("APPIMAGE") != "" {
		return "appimage"
	}
	return runtime.GOOS
}

// RemoveLocalData is called after explicit confirmation. The desktop exits on
// success so that the next launch starts with a fresh identity and settings.
func (s *Service) RemoveLocalData() error {
	s.mu.Lock()
	if s.closed || s.scan != nil || len(s.serving) != 0 || s.outgoing != nil || s.incoming != nil || s.picking {
		s.mu.Unlock()
		return errors.New("finish any comparison or transfer before removing app data")
	}
	s.closed = true
	close(s.stopSchedule)
	s.mu.Unlock()
	if err := s.devices.ServiceShutdown(); err != nil {
		return err
	}
	return localfs.RemoveAppData(s.dir)
}
