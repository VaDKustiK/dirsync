package pairs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"dirsync/src/devices"
)

const automaticInterval = time.Minute

var errAutomaticApproval = errors.New("the other device needs to approve Automatic Sync again")

type AutomaticView struct {
	State string `json:"state"`
	Last  string `json:"last,omitempty"`
}

type automaticSchedule struct {
	session   uint64
	due       time.Time
	conflicts int
	skipped   int
	saveError string
}

func (p share) acceptsAutomatic(token string, push bool) bool {
	return token != "" && p.Automatic.Token == token && p.Automatic.Push == push
}

func (s *Service) automaticView(pair savedPair, device devices.Status) AutomaticView {
	view := AutomaticView{State: "manual", Last: pair.AutomaticLast}
	if err := s.schedule[pair.ID].saveError; err != "" {
		view.Last = err
	}
	switch {
	case s.outgoing != nil && s.outgoing.pair.ID == pair.ID && s.outgoing.offer.Setup && pair.Automatic.Token == "":
		view.State = "approval-pending"
	case pair.Automatic.NeedsApproval:
		view.State = "approval-needed"
	case pair.Automatic.Token == "":
	case pair.Automatic.Paused:
		view.State = "paused"
	case device.Phase != "connected" || device.Peer == nil || device.Peer.ID != pair.PeerID:
		view.State = "waiting"
	case s.automaticWork == pair.ID:
		view.State = "checking"
	case s.outgoing != nil && s.outgoing.pair.ID == pair.ID && s.outgoing.offer.Automatic != "":
		view.State = "syncing"
	default:
		view.State = "active"
	}
	return view
}

func (s *Service) EnableAutomatic(id string, revision uint64) error {
	device := s.devices.Status()
	connection, connected := devices.ConnectionContext(s.devices, device.Session)
	if !connected {
		return errors.New("connect to the device for this pair")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pair, exists := s.config.Pairs[id]
	if !exists || s.closed || s.scan != nil || s.outgoing != nil || s.incoming != nil {
		return errors.New("Automatic Sync is unavailable right now")
	}
	if device.Peer == nil || device.Peer.ID != pair.PeerID || s.previewID != id ||
		s.previewSeq != revision || s.preview == nil || s.previewSession != device.Session || pair.RemoteRevision == "" {
		return errors.New("run a new comparison before enabling Automatic Sync")
	}
	if pair.Automatic.Token != "" {
		return errors.New("Automatic Sync has already been approved for this pair")
	}
	items := s.preview.Eligible(s.source)
	var size int64
	if len(items) != 0 {
		var err error
		size, err = transferSize(items)
		if err != nil {
			return err
		}
	}
	pair.Automatic = automaticConsent{Token: newID(), Mode: s.previewMode}
	counts := s.preview.Page(0, "all", "", 0).Counts
	s.schedule[pair.ID] = automaticSchedule{conflicts: counts["conflict"], skipped: counts["skipped"]}
	s.launchTransfer(connection, device.Session, pair, items, size, pair.Automatic.Token, true)
	s.clearPreview(id)
	return nil
}

func (s *Service) rememberAutomatic(ctx context.Context, run *transferRun) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	current, exists := s.config.Pairs[run.pair.ID]
	if !exists || current.Revision != run.pair.Revision || current.Automatic.Token != "" {
		return errors.New("the pair changed before approval")
	}
	current.Automatic = run.pair.Automatic
	next := s.copySettings()
	next.Pairs[current.ID] = current
	if err := s.save(next); err != nil {
		return err
	}
	schedule := s.schedule[current.ID]
	schedule.session, schedule.due = run.session, time.Now().Add(automaticInterval)
	s.schedule[current.ID] = schedule
	return nil
}

func (s *Service) SetAutomatic(id, action string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setAutomatic(id, action)
}

func (s *Service) setAutomatic(id, action string) error {
	pair, exists := s.config.Pairs[id]
	if !exists || pair.Automatic.Token == "" && (action != "disable" || !pair.Automatic.NeedsApproval) {
		return errors.New("this pair has no Automatic Sync approval")
	}
	previous := pair
	switch action {
	case "pause":
		pair.Automatic.Paused = true
	case "resume":
		pair.Automatic.Paused = false
	case "disable":
		pair.Automatic = automaticConsent{}
		pair.AutomaticLast = ""
	default:
		return errors.New("invalid Automatic Sync action")
	}
	next := s.copySettings()
	next.Pairs[id] = pair
	if err := s.save(next); err != nil {
		return err
	}
	if action != "resume" {
		if s.automaticWork == id && s.scan != nil {
			s.scan()
		}
		if s.outgoing != nil && s.outgoing.pair.ID == id && s.outgoing.offer.Automatic != "" {
			s.outgoing.cancel()
		}
	}
	if action == "disable" {
		delete(s.schedule, id)
		s.notifyAutomaticRevocation(previous)
	}
	if action == "resume" {
		previous := s.schedule[id]
		previous.due = time.Time{}
		s.schedule[id] = previous
	}
	return nil
}

func (s *Service) notifyAutomaticRevocation(pair savedPair) {
	if pair.Automatic.Token == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			_, err := s.request(ctx, pair.PeerID, folderRequest{
				Op: "automatic-revoke", Pair: pair.ID, Automatic: pair.Automatic.Token,
			})
			if err == nil {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func (s *Service) RevokeSharedAutomatic(peer, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.revokeSharedAutomatic(keyFor(peer, id))
}

func (s *Service) revokeSharedAutomatic(key string) error {
	share, exists := s.config.Shares[key]
	if !exists || share.Automatic.Token == "" {
		return nil
	}
	next := s.copySettings()
	share.Automatic = sharedConsent{}
	next.Shares[key] = share
	if err := s.save(next); err != nil {
		return err
	}
	if scan := s.serving[key]; scan.automatic {
		scan.cancel()
	}
	if s.incoming != nil && s.incoming.key == key && s.incoming.offer.Automatic != "" {
		s.endRemote("cancelled", "Automatic Sync approval was revoked.")
	}
	return nil
}

func (s *Service) automaticLoop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopSchedule:
			return
		case now := <-ticker.C:
			s.automaticTick(now)
		}
	}
}

func (s *Service) automaticTick(now time.Time) {
	device := s.devices.Status()
	connection, connected := devices.ConnectionContext(s.devices, device.Session)
	if !connected || device.Peer == nil {
		return
	}
	s.mu.Lock()
	if s.closed || s.scan != nil || s.outgoing != nil || s.incoming != nil {
		s.mu.Unlock()
		return
	}
	var pair savedPair
	for id, candidate := range s.config.Pairs {
		last := s.schedule[id]
		if candidate.PeerID != device.Peer.ID || candidate.Automatic.Token == "" || candidate.Automatic.Paused ||
			(last.session == device.Session && last.due.After(now)) {
			continue
		}
		if pair.ID == "" || last.due.Before(s.schedule[pair.ID].due) {
			pair = candidate
		}
	}
	if pair.ID == "" {
		s.mu.Unlock()
		return
	}
	status := s.schedule[pair.ID]
	status.session, status.due = device.Session, now.Add(automaticInterval)
	s.schedule[pair.ID] = status
	ctx, cancel := context.WithCancel(connection)
	defer cancel()
	s.scan, s.automaticWork = cancel, pair.ID
	s.mu.Unlock()

	preview, source, _, err := s.comparePair(ctx, pair, device.Peer.OS, pair.Automatic.Mode, true)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scan, s.automaticWork = nil, ""
	current := s.config.Pairs[pair.ID]
	if s.closed || ctx.Err() != nil || current.Revision != pair.Revision || current.Automatic != pair.Automatic {
		return
	}
	if err != nil {
		s.recordAutomatic(pair, errors.Is(err, errAutomaticApproval), err.Error())
		return
	}
	items := preview.Eligible(source)
	counts := preview.Page(0, "all", "", 0).Counts
	status.conflicts, status.skipped = counts["conflict"], counts["skipped"]
	s.schedule[pair.ID] = status
	if len(items) == 0 {
		s.recordAutomatic(pair, false, fmt.Sprintf("No missing entries. %d conflicts, %d skipped.", counts["conflict"], counts["skipped"]))
		return
	}
	size, err := transferSize(items)
	if err != nil {
		s.recordAutomatic(pair, false, err.Error())
		return
	}
	s.launchTransfer(connection, device.Session, pair, items, size, pair.Automatic.Token, false)
}

func (s *Service) finishAutomatic(run *transferRun, lost bool, phase, message string) {
	current := s.config.Pairs[run.pair.ID]
	if current.Automatic.Token != run.offer.Automatic {
		return
	}
	if phase == "finished" {
		status := s.schedule[current.ID]
		message = fmt.Sprintf("%d completed, %d failed. %d conflicts, %d skipped.",
			s.transfer.Completed, s.transfer.Failed, status.conflicts, status.skipped)
	}
	s.recordAutomatic(current, lost, message)
}

func (s *Service) recordAutomatic(pair savedPair, lost bool, message string) {
	if !lost && pair.AutomaticLast == message {
		return
	}
	if lost {
		pair.invalidateAutomatic()
	}
	pair.AutomaticLast = message
	next := s.copySettings()
	next.Pairs[pair.ID] = pair
	entry := s.schedule[pair.ID]
	entry.saveError = ""
	if err := s.save(next); err != nil {
		entry.saveError = err.Error()
	}
	s.schedule[pair.ID] = entry
}
