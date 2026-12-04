package devices

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sergereinov/mdns"
)

func onlineDevice(t *testing.T, name string) *Service {
	t.Helper()
	service := NewService(Config{Dir: t.TempDir(), Name: name, Version: "test", Listen: "127.0.0.1:0", NoDiscovery: true})
	t.Cleanup(func() { service.ServiceShutdown() })
	if err := service.Start(); err != nil {
		t.Fatal(err)
	}
	return service
}

func waitStatus(t *testing.T, service *Service, check func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		view := service.Status()
		if check(view) {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("unexpected status: %+v", view)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func phase(want string) func(Status) bool {
	return func(view Status) bool { return view.Phase == want }
}

func connectPair(t *testing.T, a, b *Service) (Status, Status) {
	t.Helper()
	if err := a.Connect(b.Status().Addresses[0], ""); err != nil {
		t.Fatal(err)
	}
	left, right := waitStatus(t, a, phase("pairing")), waitStatus(t, b, phase("pairing"))
	if left.Code == "" || left.Code != right.Code || left.Peer.ID == right.Peer.ID {
		t.Fatalf("unexpected pairing information: %+v, %+v", left, right)
	}
	return left, right
}

func TestMutualPairingReconnectAndForget(t *testing.T) {
	a, b := onlineDevice(t, "First"), onlineDevice(t, "Second")
	left, right := connectPair(t, a, b)
	if err := a.Respond(left.Session, true); err != nil {
		t.Fatal(err)
	}
	awaiting := waitStatus(t, a, phase("waiting"))
	if len(awaiting.Trusted) != 0 || len(b.Status().Trusted) != 0 {
		t.Fatal("a single approval created a trusted peer")
	}
	if err := b.Respond(right.Session, true); err != nil {
		t.Fatal(err)
	}
	for _, device := range []*Service{a, b} {
		status := waitStatus(t, device, phase("connected"))
		if len(status.Trusted) != 1 || !status.Peer.Trusted {
			t.Fatalf("paired device was not trusted: %+v", status)
		}
	}
	a.Disconnect()
	waitStatus(t, a, phase("idle"))
	waitStatus(t, b, phase("idle"))

	// Reopening the second device renews the certificate with the same key.
	b.Stop()
	if err := b.Start(); err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(b.Status().Addresses[0], left.Peer.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, a, phase("connected"))
	waitStatus(t, b, phase("connected"))
	if err := a.Forget(left.Peer.ID); err != nil {
		t.Fatal(err)
	}
	disconnected := waitStatus(t, a, phase("idle"))
	waitStatus(t, b, phase("idle"))
	if len(disconnected.Trusted) != 0 {
		t.Fatal("forgotten identity remains trusted")
	}
	stored, err := loadTrusted(a.config.Dir)
	if err != nil || len(stored) != 0 {
		t.Fatalf("forget did not persist: %v, %v", stored, err)
	}
	time.Sleep(250 * time.Millisecond)
	pairAgain, _ := connectPair(t, a, b)
	if pairAgain.Code == left.Code {
		t.Fatal("a new session reused an earlier verification code")
	}
}

func TestPairingRejectionDoesNotPersistTrust(t *testing.T) {
	a, b := onlineDevice(t, "First"), onlineDevice(t, "Second")
	_, right := connectPair(t, a, b)
	if err := b.Respond(right.Session, false); err != nil {
		t.Fatal(err)
	}
	for _, device := range []*Service{a, b} {
		status := waitStatus(t, device, phase("idle"))
		if len(status.Trusted) != 0 || status.Message == "" {
			t.Fatalf("unexpected rejection state: %+v", status)
		}
	}
}

func TestChangedIdentityIsRejected(t *testing.T) {
	a, replacement := onlineDevice(t, "First"), onlineDevice(t, "Replacement")
	saved, err := loadIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Connect(replacement.Status().Addresses[0], saved.id); err != nil {
		t.Fatal(err)
	}
	status := waitStatus(t, a, phase("idle"))
	if !strings.Contains(status.Message, "identity changed") || len(status.Trusted) != 0 {
		t.Fatalf("unexpected identity mismatch state: %+v", status)
	}
}

func TestDirectoryRequestBeforeApprovalIsRejected(t *testing.T) {
	server := onlineDevice(t, "Server")
	client, err := loadIdentity(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.DialTimeout("tcp", server.Status().Addresses[0], dialTimeout)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	conn := tls.Client(raw, client.tlsConfig(true, ""))
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()
	if err := conn.HandshakeContext(ctx); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReaderSize(conn, frameLimit)
	hello := message{Type: "hello", Name: "Unknown", OS: "test", Version: "test", Port: 1}
	if _, _, err := exchangeHello(conn, reader, hello, true); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, server, phase("pairing"))
	if err := json.NewEncoder(conn).Encode(message{Type: "scan"}); err != nil {
		t.Fatal(err)
	}
	status := waitStatus(t, server, phase("idle"))
	if len(status.Trusted) != 0 {
		t.Fatal("unexpected request created a trusted session")
	}
	if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, reader); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("connection did not close: %v", err)
	}
}

func TestDiscoveryRejectsInvalidIdentityAndAddress(t *testing.T) {
	id := strings.Repeat("ab", 32)
	entry := &mdns.ServiceEntry{
		AddrV4: net.ParseIP("192.168.1.20"), Port: 47584,
		InfoFields: []string{"id=" + id, "name=First", "os=windows", "version=0.1.0"},
	}
	peer, ok := discoveryPeer(entry, false)
	if !ok || peer.Trusted || peer.Address != "192.168.1.20:47584" {
		t.Fatalf("bad discovery result: %+v, %v", peer, ok)
	}
	entry.AddrV4 = net.ParseIP("127.0.0.1")
	if _, ok := discoveryPeer(entry, false); ok {
		t.Fatal("a LAN discovery record redirected to loopback")
	}
	if _, ok := discoveryPeer(entry, true); !ok {
		t.Fatal("explicit loopback discovery rejected a local test device")
	}
	entry.AddrV4 = net.ParseIP("192.168.1.20")
	entry.InfoFields[0] = "id=invalid"
	if _, ok := discoveryPeer(entry, false); ok {
		t.Fatal("discovery accepted an invalid identity")
	}
}

func TestDeviceIdentityIsCreatedOnce(t *testing.T) {
	dir := t.TempDir()
	identities := make(chan identity, 2)
	var workers sync.WaitGroup
	for range 2 {
		workers.Go(func() {
			device, err := loadIdentity(dir)
			if err != nil {
				t.Error(err)
			}
			identities <- device
		})
	}
	workers.Wait()
	if first, second := <-identities, <-identities; first.id == "" || first.id != second.id {
		t.Fatal("concurrent starts generated different identities")
	}
}

func TestProtocolRejectsOversizedMessage(t *testing.T) {
	reader := bufio.NewReaderSize(strings.NewReader(strings.Repeat("x", frameLimit+1)+"\n"), frameLimit)
	if _, err := readMessage(reader); !errors.Is(err, bufio.ErrBufferFull) {
		t.Fatalf("oversized message returned %v", err)
	}
}
