package pairs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"dirsync/src/devices"
	"dirsync/src/localfs"
)

type PairView struct {
	Pair
	Local     string        `json:"local"`
	Automatic AutomaticView `json:"automatic"`
}

type ShareView struct {
	ID        string `json:"id"`
	PeerID    string `json:"peerId"`
	PeerName  string `json:"peerName"`
	Name      string `json:"name"`
	Folder    string `json:"folder"`
	Automatic string `json:"automatic,omitempty"`
}

type View struct {
	Pairs    []PairView       `json:"pairs"`
	Shares   []ShareView      `json:"shares"`
	Pending  []ShareView      `json:"pending"`
	Transfer TransferView     `json:"transfer"`
	History  []TransferRecord `json:"history,omitempty"`
}

type pendingShare struct {
	ShareView
	session  uint64
	declined bool
}

type Service struct {
	dir     string
	devices *devices.Service
	send    devices.RequestFunc
	pick    func(string) (string, error)

	mu             sync.Mutex
	config         settings
	pending        map[string]pendingShare
	serving        map[string]folderScan
	scan           context.CancelFunc
	picking        bool
	closed         bool
	preview        *localfs.Preview
	previewID      string
	previewSeq     uint64
	source         localfs.Snapshot
	previewSession uint64
	previewMode    string
	outgoing       *transferRun
	incoming       *remoteTransfer
	transfer       TransferView
	automaticWork  string
	schedule       map[string]automaticSchedule
	stopSchedule   chan struct{}
}

func NewService(dir string, peerService *devices.Service, pick func(string) (string, error)) (*Service, error) {
	config, err := readSettings(dir)
	if err != nil {
		return nil, err
	}
	s := &Service{
		dir: dir, devices: peerService, pick: pick, config: config,
		pending: make(map[string]pendingShare), serving: make(map[string]folderScan),
		schedule: make(map[string]automaticSchedule), stopSchedule: make(chan struct{}),
	}
	s.send = devices.AttachRequests(peerService, s.handle, s.forget)
	go s.automaticLoop()
	return s, nil
}

func (s *Service) Status() View {
	device := s.devices.Status()
	s.mu.Lock()
	defer s.mu.Unlock()
	view := View{Pairs: []PairView{}, Shares: []ShareView{}, Pending: []ShareView{}}
	view.Transfer = s.transfer
	view.History = slices.Clone(s.config.History)
	for _, pair := range s.config.Pairs {
		view.Pairs = append(view.Pairs, PairView{pair.Pair, pair.Local.Path, s.automaticView(pair, device)})
	}
	for _, share := range s.config.Shares {
		role := ""
		if share.Automatic.Token != "" {
			role = "source"
			if share.Automatic.Push {
				role = "destination"
			}
		}
		view.Shares = append(view.Shares, ShareView{ID: share.ID, PeerID: share.PeerID, PeerName: share.PeerName,
			Name: share.Name, Folder: share.Folder.Path, Automatic: role})
	}
	for _, request := range s.pending {
		if device.Phase == "connected" && request.session == device.Session && !request.declined {
			view.Pending = append(view.Pending, request.ShareView)
		}
	}
	slices.SortFunc(view.Pairs, func(a, b PairView) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	for _, list := range [][]ShareView{view.Shares, view.Pending} {
		slices.SortFunc(list, func(a, b ShareView) int { return strings.Compare(a.Name+a.PeerID+a.ID, b.Name+b.PeerID+b.ID) })
	}
	return view
}

func (s *Service) CreatePair(name string) (string, error) {
	name, err := pairName(name)
	if err != nil {
		return "", err
	}
	device := s.devices.Status()
	if device.Phase != "connected" || device.Peer == nil || !device.Peer.Pairs {
		return "", errors.New("connect to a device that supports directory pairs first")
	}
	folder, err := s.choose("Choose local folder for the pair")
	if err != nil || folder.Path == "" {
		return "", err
	}
	id := newID()
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.copySettings()
	next.Pairs[id] = savedPair{Pair: Pair{
		ID: id, Name: name, PeerID: device.Peer.ID, PeerName: device.Peer.Name,
		LocalSource: true, Revision: 1,
	}, Local: folder}
	return id, s.save(next)
}

func (s *Service) RenamePair(id, name string) error {
	name, err := pairName(name)
	if err != nil {
		return err
	}
	return s.change(id, func(pair *savedPair) { pair.Name = name })
}

func (s *Service) ChangeLocalFolder(id string) error {
	folder, err := s.choose("Choose a replacement local folder")
	if err != nil || folder.Path == "" {
		return err
	}
	return s.change(id, func(pair *savedPair) {
		pair.Local = folder
		pair.Revision++
	})
}

func (s *Service) ReversePair(id string) error {
	return s.change(id, func(pair *savedPair) {
		pair.LocalSource = !pair.LocalSource
		pair.Revision++
	})
}

func (s *Service) change(id string, edit func(*savedPair)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan != nil || s.outgoing != nil {
		return errors.New("wait for the comparison or transfer to finish")
	}
	pair, ok := s.config.Pairs[id]
	if !ok {
		return errors.New("the directory pair no longer exists")
	}
	old := pair.Revision
	previous := pair
	edit(&pair)
	if old != pair.Revision {
		pair.Compared = Pair{}.Compared
		pair.invalidateAutomatic()
	}
	next := s.copySettings()
	next.Pairs[id] = pair
	if err := s.save(next); err != nil {
		return err
	}
	if old != pair.Revision {
		s.clearPreview(id)
		s.notifyAutomaticRevocation(previous)
	}
	return nil
}

func (s *Service) RemovePair(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scan != nil || s.outgoing != nil {
		return errors.New("wait for the comparison or transfer to finish")
	}
	next := s.copySettings()
	previous := next.Pairs[id]
	delete(next.Pairs, id)
	if err := s.save(next); err != nil {
		return err
	}
	s.clearPreview(id)
	delete(s.schedule, id)
	s.notifyAutomaticRevocation(previous)
	return nil
}

func (s *Service) choose(title string) (localfs.ApprovedFolder, error) {
	s.mu.Lock()
	if s.picking || s.closed {
		s.mu.Unlock()
		return localfs.ApprovedFolder{}, errors.New("folder selection is unavailable")
	}
	s.picking = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.picking = false
		s.mu.Unlock()
	}()
	name, err := s.pick(title)
	if err != nil || name == "" {
		return localfs.ApprovedFolder{}, err
	}
	return localfs.ApproveFolder(name)
}

func (s *Service) copySettings() settings {
	return settings{Pairs: maps.Clone(s.config.Pairs), Shares: maps.Clone(s.config.Shares), History: s.config.History}
}

func (s *Service) save(next settings) error {
	if s.closed {
		return errors.New("DirSync is closing")
	}
	if err := writeSettings(s.dir, next); err != nil {
		return err
	}
	s.config = next
	return nil
}

func (s *Service) clearPreview(id string) {
	if s.previewID == id {
		s.preview, s.previewID = nil, ""
		s.source = localfs.Snapshot{}
	}
}

func pairName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 120 || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return "", errors.New("enter a directory pair name of up to 120 bytes")
	}
	return name, nil
}

func newID() string {
	var id [16]byte
	rand.Read(id[:])
	return hex.EncodeToString(id[:])
}

func validPairID(id string) bool {
	_, err := hex.DecodeString(id)
	return len(id) == 32 && err == nil && id == strings.ToLower(id)
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		close(s.stopSchedule)
		s.closed = true
	}
	if s.scan != nil {
		s.scan()
	}
	for _, scan := range s.serving {
		scan.cancel()
	}
	if s.outgoing != nil {
		s.outgoing.cancel()
	}
	if s.incoming != nil {
		s.endRemote("cancelled", "DirSync closed.")
	}
	return nil
}
