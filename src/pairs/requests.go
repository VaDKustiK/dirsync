package pairs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"strings"

	"dirsync/src/devices"
	"dirsync/src/localfs"
)

type folderRequest struct {
	Op        string   `json:"op"`
	Pair      string   `json:"pair"`
	Name      string   `json:"name,omitempty"`
	Verified  bool     `json:"verified,omitempty"`
	Automatic string   `json:"automatic,omitempty"`
	Revision  string   `json:"revision,omitempty"`
	Push      bool     `json:"push,omitempty"`
	Scope     []string `json:"scope,omitempty"`
}

type folderResponse struct {
	State    string            `json:"state"`
	Folder   string            `json:"folder,omitempty"`
	Revision string            `json:"revision,omitempty"`
	Snapshot *localfs.Snapshot `json:"snapshot,omitempty"`
}

type folderScan struct {
	cancel    context.CancelFunc
	automatic bool
}

func keyFor(peerID, pairID string) string { return peerID + "/" + pairID }

func (s *Service) RequestFolder(ctx context.Context, id, op string) (string, error) {
	if op != "request" && op != "replace" && op != "status" {
		return "", errors.New("invalid folder request")
	}
	s.mu.Lock()
	pair, ok := s.config.Pairs[id]
	s.mu.Unlock()
	if !ok {
		return "", errors.New("the directory pair no longer exists")
	}
	result, err := s.request(ctx, pair.PeerID, folderRequest{Op: op, Pair: id, Name: pair.Name})
	if err != nil {
		return "", err
	}
	if result.State == "approved" || result.State == "unapproved" {
		s.mu.Lock()
		defer s.mu.Unlock()
		current, exists := s.config.Pairs[id]
		if !exists {
			return "", errors.New("the directory pair no longer exists")
		}
		if updateRemote(&current, result) {
			next := s.copySettings()
			next.Pairs[id] = current
			if err := s.save(next); err != nil {
				return "", err
			}
			s.clearPreview(id)
		}
	}
	return result.State, nil
}

func updateRemote(pair *savedPair, result folderResponse) bool {
	if pair.RemoteRevision == result.Revision && pair.Remote == result.Folder {
		return false
	}
	pair.RemoteRevision, pair.Remote = result.Revision, result.Folder
	pair.invalidateAutomatic()
	pair.Revision++
	pair.Compared = Pair{}.Compared
	return true
}

func (s *Service) request(ctx context.Context, peer string, request folderRequest) (folderResponse, error) {
	var response folderResponse
	payload, err := json.Marshal(request)
	if err != nil {
		return response, err
	}
	reply, err := s.send(ctx, peer, payload)
	if err != nil {
		return response, err
	}
	if err := json.Unmarshal(reply, &response); err != nil {
		return response, errors.New("invalid directory pair response")
	}
	switch response.State {
	case "approved":
		if !validPairID(response.Revision) || len(response.Folder) == 0 || len(response.Folder) > 1024 ||
			(request.Op == "scan") != (response.Snapshot != nil) {
			return folderResponse{}, errors.New("invalid approved folder response")
		}
	case "pending", "declined", "unapproved", "automatic-unapproved":
		if response.Revision != "" || response.Folder != "" || response.Snapshot != nil {
			return folderResponse{}, errors.New("unexpected folder data")
		}
	default:
		return folderResponse{}, errors.New("invalid folder approval status")
	}
	return response, nil
}

func (s *Service) handle(ctx context.Context, peer devices.Peer, session uint64, data []byte) ([]byte, error) {
	var envelope struct {
		Transfer string `json:"transfer"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, errors.New("invalid request")
	}
	if envelope.Transfer != "" {
		return s.handleTransfer(ctx, peer, session, data)
	}
	if len(data) > 8<<10 {
		return nil, errors.New("invalid directory pair request")
	}
	var request folderRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil || !validPairID(request.Pair) || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("invalid directory pair request")
	}
	key := keyFor(peer.ID, request.Pair)
	if request.Op == "scan" {
		device := s.devices.Status()
		return s.snapshot(ctx, key, request, device.Session == session && device.SameHost)
	}
	if request.Op == "automatic-revoke" {
		s.mu.Lock()
		defer s.mu.Unlock()
		share, exists := s.config.Shares[key]
		if !exists || share.Automatic.Token == "" || share.Automatic.Token != request.Automatic {
			return json.Marshal(folderResponse{State: "automatic-unapproved"})
		}
		if err := s.revokeSharedAutomatic(key); err != nil {
			return nil, err
		}
		return json.Marshal(folderResponse{State: "automatic-unapproved"})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || ctx.Err() != nil {
		return nil, context.Canceled
	}
	approval, approved := s.config.Shares[key]
	current, exists := s.pending[key]
	switch request.Op {
	case "status":
	case "request", "replace":
		name, err := pairName(request.Name)
		if err != nil {
			return nil, err
		}
		if !approved || request.Op == "replace" {
			for stale, request := range s.pending {
				if request.session != session {
					delete(s.pending, stale)
				}
			}
			if _, exists := s.pending[key]; !exists && len(s.pending) >= 32 {
				return nil, errors.New("too many pending folder requests")
			}
			current = pendingShare{ShareView: ShareView{
				ID: request.Pair, PeerID: peer.ID, PeerName: peer.Name, Name: name,
			}, session: session}
			s.pending[key], exists = current, true
		}
	default:
		return nil, errors.New("unknown directory pair request")
	}
	if exists && current.session == session {
		if current.declined {
			return json.Marshal(folderResponse{State: "declined"})
		}
		return json.Marshal(folderResponse{State: "pending"})
	}
	if !approved {
		return json.Marshal(folderResponse{State: "unapproved"})
	}
	return json.Marshal(approval.response())
}

func (a share) response() folderResponse {
	return folderResponse{State: "approved", Folder: filepath.Base(a.Folder.Path), Revision: a.Revision}
}

func (s *Service) snapshot(ctx context.Context, key string, request folderRequest, sameHost bool) ([]byte, error) {
	s.mu.Lock()
	approval, approved := s.config.Shares[key]
	if s.closed || ctx.Err() != nil {
		s.mu.Unlock()
		return nil, context.Canceled
	}
	if request.Automatic != "" && (!approved || approval.Revision != request.Revision ||
		!approval.acceptsAutomatic(request.Automatic, request.Push)) {
		s.mu.Unlock()
		return json.Marshal(folderResponse{State: "automatic-unapproved"})
	}
	if !approved {
		s.mu.Unlock()
		return json.Marshal(folderResponse{State: "unapproved"})
	}
	if _, busy := s.serving[key]; busy {
		s.mu.Unlock()
		return nil, errors.New("the approved folder is already being scanned")
	}
	scanCtx, cancel := context.WithCancel(ctx)
	s.serving[key] = folderScan{cancel: cancel, automatic: request.Automatic != ""}
	s.mu.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		delete(s.serving, key)
		s.mu.Unlock()
	}()

	if sameHost && len(request.Scope) != 0 {
		if err := approval.Folder.CheckOverlap(request.Scope); err != nil {
			return nil, err
		}
	}
	snapshot, err := approval.Folder.Snapshot(scanCtx, request.Verified)
	if err != nil {
		if scanCtx.Err() != nil {
			return nil, errors.New("the remote comparison was cancelled")
		}
		if errors.Is(err, localfs.ErrSnapshotLimit) {
			return nil, err
		}
		// Avoid returning OS errors that may contain a local absolute path.
		return nil, errors.New("the remote folder could not be scanned; ask its owner to check the folder or approve it again")
	}
	result := approval.response()
	result.Snapshot = &snapshot
	body, err := json.Marshal(result)
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.config.Shares[key]
	if request.Automatic != "" && (!current.acceptsAutomatic(request.Automatic, request.Push) || current.Revision != approval.Revision) {
		return json.Marshal(folderResponse{State: "automatic-unapproved"})
	}
	if scanCtx.Err() != nil || current.Revision != approval.Revision {
		return nil, errors.New("the remote folder approval changed")
	}
	return body, err
}

func (s *Service) ApproveFolder(peer, id string) error {
	key := keyFor(peer, id)
	device := s.devices.Status()
	s.mu.Lock()
	pending, ok := s.pending[key]
	s.mu.Unlock()
	if !ok || pending.declined || device.Phase != "connected" || pending.session != device.Session {
		return errors.New("the folder request is no longer active")
	}
	folder, err := s.choose("Choose a folder to share with " + pending.PeerName)
	if err != nil || folder.Path == "" {
		return err
	}
	device = s.devices.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pending[key] != pending || device.Phase != "connected" || device.Session != pending.session {
		return errors.New("the folder request is no longer active")
	}
	next := s.copySettings()
	next.Shares[key] = share{ID: id, PeerID: peer, PeerName: pending.PeerName, Name: pending.Name, Folder: folder, Revision: newID()}
	if err := s.save(next); err != nil {
		return err
	}
	delete(s.pending, key)
	s.cancelShare(key)
	return nil
}

func (s *Service) DeclineFolder(peer, id string) error {
	key := keyFor(peer, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.pending[key]
	if !ok {
		return errors.New("the folder request is no longer active")
	}
	pending.declined = true
	s.pending[key] = pending
	return nil
}

func (s *Service) RevokeFolder(peer, id string) error {
	key := keyFor(peer, id)
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copySettings()
	delete(next.Shares, key)
	if err := s.save(next); err != nil {
		return err
	}
	delete(s.pending, key)
	s.cancelShare(key)
	return nil
}

func (s *Service) forget(peer string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copySettings()
	for key, grant := range next.Shares {
		if grant.PeerID == peer {
			delete(next.Shares, key)
		}
	}
	for key, pair := range next.Pairs {
		if pair.PeerID == peer {
			updateRemote(&pair, folderResponse{})
			next.Pairs[key] = pair
		}
	}
	if err := s.save(next); err != nil {
		return err
	}
	for key := range s.pending {
		if strings.HasPrefix(key, peer+"/") {
			delete(s.pending, key)
		}
	}
	for key, scan := range s.serving {
		if strings.HasPrefix(key, peer+"/") {
			scan.cancel()
		}
	}
	if s.config.Pairs[s.previewID].PeerID == peer {
		s.clearPreview(s.previewID)
	}
	if s.incoming != nil && strings.HasPrefix(s.incoming.key, peer+"/") {
		s.endRemote("cancelled", "Device trust was removed.")
	}
	return nil
}

func (s *Service) cancelShare(key string) {
	if scan, exists := s.serving[key]; exists {
		scan.cancel()
	}
	if s.incoming != nil && s.incoming.key == key {
		s.endRemote("cancelled", "Folder approval changed.")
	}
}
