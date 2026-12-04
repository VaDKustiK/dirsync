package devices

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"maps"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Peer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	OS      string `json:"os"`
	Version string `json:"version"`
	Address string `json:"address"`
	Trusted bool   `json:"trusted"`
	Pairs   bool   `json:"pairs"`
}

type Status struct {
	Online     bool     `json:"online"`
	Name       string   `json:"name"`
	Addresses  []string `json:"addresses"`
	Discovered []Peer   `json:"discovered"`
	Trusted    []Peer   `json:"trusted"`
	Phase      string   `json:"phase"`
	Session    uint64   `json:"session"`
	Peer       *Peer    `json:"peer,omitempty"`
	Code       string   `json:"code,omitempty"`
	Message    string   `json:"message,omitempty"`
	Discovery  string   `json:"discovery,omitempty"`
	SameHost   bool     `json:"-"`
}

type Config struct {
	Dir         string
	Name        string
	Version     string
	Listen      string
	NoDiscovery bool
}

type availability struct {
	ctx       context.Context
	cancel    context.CancelFunc
	listener  net.Listener
	identity  identity
	hello     message
	addresses []string
}

type session struct {
	id        uint64
	ctx       context.Context
	cancel    context.CancelFunc
	decisions chan bool
	phase     string
	peer      *Peer
	code      string
	channel   *peerChannel
	sameHost  bool
}

// Service owns the listener and at most one connection.
type Service struct {
	config   Config
	mu       sync.Mutex
	on       *availability
	active   *session
	next     uint64
	closed   bool
	handler  RequestHandler
	onForget func(string) error

	trusted    map[string]Peer
	discovered []Peer
	notice     string
	discovery  string
}

func NewService(config Config) *Service {
	if config.Name == "" {
		config.Name, _ = os.Hostname()
	}
	if !validLabel(config.Name, 100) {
		config.Name = "DirSync"
	}
	if config.Listen == "" {
		config.Listen = ":0"
	}
	return &Service{config: config}
}

func (s *Service) Start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("DirSync is closing")
	}
	if s.on != nil {
		return nil
	}
	id, err := loadIdentity(s.config.Dir)
	if err != nil {
		return err
	}
	trusted, err := loadTrusted(s.config.Dir)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", s.config.Listen)
	if err != nil {
		return err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithCancel(context.Background())
	on := &availability{
		ctx: ctx, cancel: cancel, listener: listener, identity: id,
		addresses: localAddresses(listener.Addr().(*net.TCPAddr)),
		hello:     message{Type: "hello", Name: s.config.Name, OS: runtime.GOOS, Version: s.config.Version, Port: port, Pairs: s.handler != nil},
	}
	s.on, s.trusted = on, trusted
	s.notice = ""
	go s.accept(on)
	if s.config.NoDiscovery {
		s.discovery = "Discovery disabled for this instance."
	} else {
		s.discovery = "Looking for local devices…"
		go s.discover(on)
	}
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Service) stopLocked() {
	if s.on != nil {
		s.on.cancel()
		s.on.listener.Close()
		s.on = nil
	}
	if s.active != nil {
		s.active.cancel()
		s.active = nil
	}
	s.discovered, s.notice, s.discovery = nil, "", ""
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.stopLocked()
	return nil
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	view := Status{Name: s.config.Name}
	view.Message, view.Discovery = s.notice, s.discovery
	view.Addresses, view.Discovered, view.Trusted = []string{}, []Peer{}, []Peer{}
	if s.on != nil {
		view.Online = true
		view.Addresses = append(view.Addresses, s.on.addresses...)
	}
	for _, peer := range s.discovered {
		_, peer.Trusted = s.trusted[peer.ID]
		view.Discovered = append(view.Discovered, peer)
	}
	for _, peer := range s.trusted {
		peer.Trusted = true
		view.Trusted = append(view.Trusted, peer)
	}
	slices.SortFunc(view.Trusted, func(a, b Peer) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	if current := s.active; current != nil {
		view.Phase, view.Session, view.Code = current.phase, current.id, current.code
		view.SameHost = current.sameHost
		if current.peer != nil {
			peer := *current.peer
			_, peer.Trusted = s.trusted[peer.ID]
			view.Peer = &peer
		}
	} else {
		view.Phase = "idle"
	}
	return view
}

func (s *Service) reserve(on *availability) *session {
	s.next++
	ctx, cancel := context.WithCancel(on.ctx)
	current := &session{id: s.next, ctx: ctx, cancel: cancel, decisions: make(chan bool, 1), phase: "connecting"}
	s.active, s.notice = current, ""
	return current
}

func (s *Service) Connect(address, expected string) error {
	address = strings.TrimSpace(address)
	host, port, err := net.SplitHostPort(address)
	number, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || !validLabel(host, 255) || strings.ContainsAny(host, "/\\ ") || portErr != nil || number == 0 {
		return errors.New("enter a hostname or IP address followed by a valid port")
	}
	if expected != "" && !validID(expected) {
		return errors.New("invalid expected device identity")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	on := s.on
	if on == nil || s.active != nil {
		return errors.New("go online and close the current connection first")
	}
	if pinned := s.identityAt(address); pinned != "" {
		if expected != "" && pinned != expected {
			return errors.New("the advertised identity differs from the device saved for this address")
		}
		expected = pinned
	}
	current := s.reserve(on)
	go func() {
		dialer := net.Dialer{Timeout: dialTimeout}
		conn, err := dialer.DialContext(current.ctx, "tcp", address)
		if err == nil {
			err = s.run(on, current, conn, true, expected, address)
		}
		s.finish(current, err)
	}()
	return nil
}

func (s *Service) identityAt(address string) string {
	for id, peer := range s.trusted {
		if strings.EqualFold(peer.Address, address) {
			return id
		}
	}
	return ""
}

func (s *Service) accept(on *availability) {
	var nextInbound time.Time
	for {
		conn, err := on.listener.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		if s.on != on || s.active != nil || time.Now().Before(nextInbound) {
			s.mu.Unlock()
			conn.Close()
			continue
		}
		nextInbound = time.Now().Add(250 * time.Millisecond)
		current := s.reserve(on)
		s.mu.Unlock()
		go func() {
			s.finish(current, s.run(on, current, conn, false, "", ""))
		}()
	}
}

func (s *Service) run(on *availability, current *session, raw net.Conn, outgoing bool, expected, address string) error {
	defer raw.Close()
	stop := context.AfterFunc(current.ctx, func() { raw.Close() })
	defer stop()
	config := on.identity.tlsConfig(outgoing, expected)
	conn := tls.Server(raw, config)
	if outgoing {
		conn = tls.Client(raw, config)
	}
	if err := conn.SetDeadline(time.Now().Add(dialTimeout)); err != nil {
		return err
	}
	if err := conn.HandshakeContext(current.ctx); err != nil {
		return err
	}
	state := conn.ConnectionState()
	id := fingerprint(state.PeerCertificates[0])
	s.mu.Lock()
	_, trusted := s.trusted[id]
	s.mu.Unlock()

	reader := bufio.NewReaderSize(conn, frameLimit)
	hello := on.hello
	hello.Known = trusted
	peer, peerKnows, err := exchangeHello(conn, reader, hello, outgoing)
	if err != nil {
		return err
	}
	if outgoing {
		peer.Address = address
	}
	code, err := pairingCode(state)
	if err != nil {
		return err
	}
	mutualTrust := trusted && peerKnows
	s.mu.Lock()
	if pin := s.identityAt(peer.Address); pin != "" && pin != peer.ID {
		s.mu.Unlock()
		return errors.New("the device identity changed")
	}
	current.peer = &peer
	if !mutualTrust {
		current.phase, current.code = "pairing", code
	}
	s.mu.Unlock()
	pairCtx, cancel := context.WithTimeout(current.ctx, pairTimeout)
	defer cancel()
	deadline, _ := pairCtx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	if err := exchangeApproval(pairCtx, conn, reader, current.decisions, mutualTrust); err != nil {
		return err
	}

	s.mu.Lock()
	if s.active != current || current.ctx.Err() != nil {
		s.mu.Unlock()
		return context.Canceled
	}
	if saved, ok := s.trusted[id]; !ok || saved != peer {
		next := maps.Clone(s.trusted)
		next[id] = peer
		if err := saveTrusted(s.config.Dir, next); err != nil {
			s.mu.Unlock()
			return err
		}
		s.trusted = next
	}
	channel := newPeerChannel(current.ctx, conn, peer.Pairs && on.hello.Pairs)
	current.channel, current.phase, current.code = channel, "connected", ""
	current.sameHost = isLocalAddress(raw.RemoteAddr())
	s.mu.Unlock()
	return channel.run(reader, outgoing, func(ctx context.Context, body []byte) ([]byte, error) {
		return s.handler(ctx, peer, current.id, body)
	})
}

func isLocalAddress(address net.Addr) bool {
	tcp, ok := address.(*net.TCPAddr)
	if !ok {
		return false
	}
	if tcp.IP.IsLoopback() {
		return true
	}
	interfaces, _ := net.InterfaceAddrs()
	for _, candidate := range interfaces {
		if network, ok := candidate.(*net.IPNet); ok && network.IP.Equal(tcp.IP) {
			return true
		}
	}
	return false
}

func (s *Service) Respond(sessionID uint64, approve bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.active
	if current == nil || current.id != sessionID || current.phase != "pairing" {
		return errors.New("the pairing request is no longer active")
	}
	current.phase = "waiting"
	current.decisions <- approve
	return nil
}

func (s *Service) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		s.active.cancel()
	}
}

func (s *Service) Forget(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.trusted[id]; !exists {
		return nil
	}
	if s.onForget != nil {
		if err := s.onForget(id); err != nil {
			return err
		}
	}
	next := maps.Clone(s.trusted)
	delete(next, id)
	if err := saveTrusted(s.config.Dir, next); err != nil {
		return err
	}
	s.trusted = next
	if s.active != nil && (s.active.peer == nil || s.active.peer.ID == id) {
		s.active.cancel()
	}
	return nil
}

func (s *Service) finish(current *session, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != current {
		return
	}
	if current.ctx.Err() == nil && err != nil {
		if current.phase == "connected" {
			s.notice = "The device disconnected."
		} else {
			s.notice = err.Error()
		}
	}
	current.cancel()
	s.active = nil
}
