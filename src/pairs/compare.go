package pairs

import (
	"context"
	"errors"
	"runtime"
	"time"

	"dirsync/src/localfs"
)

func (s *Service) CompareFolders(parent context.Context, id, mode string) (localfs.ComparisonPage, error) {
	if mode != "quick" && mode != "verified" {
		return localfs.ComparisonPage{}, errors.New("invalid comparison mode")
	}
	device := s.devices.Status()
	s.mu.Lock()
	pair, exists := s.config.Pairs[id]
	if s.closed || s.scan != nil || s.outgoing != nil || s.incoming != nil || !exists {
		s.mu.Unlock()
		return localfs.ComparisonPage{}, errors.New("comparison is unavailable")
	}
	if device.Phase != "connected" || device.Peer == nil || device.Peer.ID != pair.PeerID {
		s.mu.Unlock()
		return localfs.ComparisonPage{}, errors.New("connect to the device for this pair")
	}
	ctx, cancel := context.WithCancel(parent)
	s.scan = cancel
	s.preview, s.previewID = nil, ""
	s.source = localfs.Snapshot{}
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		s.scan = nil
		s.mu.Unlock()
	}()
	verified := mode == "verified"
	remote, err := s.request(ctx, pair.PeerID, folderRequest{Op: "scan", Pair: id, Verified: verified})
	if err != nil {
		return localfs.ComparisonPage{}, err
	}
	if remote.State != "approved" {
		return localfs.ComparisonPage{}, errors.New("the other device needs to approve a folder for this pair")
	}
	local, err := pair.Local.Snapshot(ctx, verified)
	if err != nil {
		return localfs.ComparisonPage{}, err
	}
	source, destination, target := local, *remote.Snapshot, device.Peer.OS
	if !pair.LocalSource {
		source, destination, target = destination, source, runtime.GOOS
	}
	preview, err := localfs.CompareSnapshots(ctx, source, destination, target, verified)
	if err != nil {
		return localfs.ComparisonPage{}, err
	}
	currentDevice := s.devices.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return localfs.ComparisonPage{}, err
	}
	if currentDevice.Phase != "connected" || currentDevice.Session != device.Session || s.config.Pairs[id].Revision != pair.Revision {
		return localfs.ComparisonPage{}, errors.New("the pair or connection changed; run a new comparison")
	}
	updateRemote(&pair, remote)
	pair.Compared = time.Now()
	next := s.copySettings()
	next.Pairs[id] = pair
	if err := s.save(next); err != nil {
		return localfs.ComparisonPage{}, err
	}
	s.previewSeq++
	s.preview, s.previewID = preview, id
	s.source, s.previewSession = source, device.Session
	return preview.Page(s.previewSeq, "all", "", 0), nil
}

func (s *Service) ComparisonPage(revision uint64, filter, query string, page int) (localfs.ComparisonPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preview == nil || s.previewSeq != revision {
		return localfs.ComparisonPage{}, errors.New("run a new comparison")
	}
	return s.preview.Page(revision, filter, query, page), nil
}

func (s *Service) SelectPreviewItems(revision uint64, id int, selected bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.preview == nil || s.previewSeq != revision {
		return errors.New("run a new comparison")
	}
	return s.preview.Select(id, selected)
}

func (s *Service) CancelScan() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan != nil {
		s.scan()
	}
}
