package pairs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dirsync/src/devices"
	"dirsync/src/localfs"
)

func awaitAutomatic(t *testing.T, s *Service, id, want string) {
	t.Helper()
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		for _, pair := range s.Status().Pairs {
			if pair.ID == id && pair.Automatic.State == want {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("wanted automatic state %s; got %+v", want, s.Status())
}

func beginAutomatic(t *testing.T, a, b testDevice, id string) TransferView {
	t.Helper()
	page, err := a.pairs.CompareFolders(t.Context(), id, "quick")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.pairs.EnableAutomatic(id, page.Revision); err != nil {
		t.Fatal(err)
	}
	offer := waitTransfer(t, b.pairs, "approval")
	if !offer.Automatic {
		t.Fatal("the peer did not receive an automatic approval proposal")
	}
	return offer
}

func checkFile(t *testing.T, dir, name string, present bool) {
	t.Helper()
	full := filepath.Join(dir, name)
	if !present {
		if _, err := os.Stat(full); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s should be absent, got %v", name, err)
		}
		return
	}
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); {
		data, err := os.ReadFile(full)
		if err == nil && string(data) == name {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s was not copied correctly", name)
}

func TestAutomaticSyncApprovalPauseAndReconnect(t *testing.T) {
	a, b, id := approvedTestPair(t)
	sample(t, a.folder, "first.txt", "first.txt")
	offer := beginAutomatic(t, a, b, id)
	checkFile(t, b.folder, "first.txt", false)
	if err := b.pairs.RespondTransfer(offer.ID, true); err != nil {
		t.Fatal(err)
	}
	checkFile(t, b.folder, "first.txt", true)
	awaitAutomatic(t, a.pairs, id, "active")
	sample(t, a.folder, "scheduled.txt", "scheduled.txt")
	a.pairs.automaticTick(time.Now().Add(automaticInterval))
	checkFile(t, b.folder, "scheduled.txt", true)
	awaitAutomatic(t, a.pairs, id, "active")

	if err := a.pairs.SetAutomatic(id, "pause"); err != nil {
		t.Fatal(err)
	}
	sample(t, a.folder, "paused.txt", "paused.txt")
	a.pairs.automaticTick(time.Now().Add(2 * automaticInterval))
	checkFile(t, b.folder, "paused.txt", false)
	a.devices.Stop()
	b.devices.Stop()
	a.pairs.ServiceShutdown()
	b.pairs.ServiceShutdown()
	a = startTestDevice(t, a.dir, a.folder, "Alpha")
	b = startTestDevice(t, b.dir, b.folder, "Bravo")
	connect(t, a, b, false)
	awaitAutomatic(t, a.pairs, id, "paused")
	a.pairs.automaticTick(time.Now())
	checkFile(t, b.folder, "paused.txt", false)
	if err := a.pairs.SetAutomatic(id, "resume"); err != nil {
		t.Fatal(err)
	}
	a.pairs.automaticTick(time.Now())
	checkFile(t, b.folder, "paused.txt", true)
	awaitAutomatic(t, a.pairs, id, "active")
	a.devices.Disconnect()
	awaitAutomatic(t, a.pairs, id, "waiting")
	await(t, b.devices, func(status devices.Status) bool { return status.Phase == "idle" })
	sample(t, a.folder, "reconnected.txt", "reconnected.txt")
	checkFile(t, b.folder, "reconnected.txt", false)
	// The listener rate-limits new handshakes to one every 250 ms.
	time.Sleep(275 * time.Millisecond)
	connect(t, a, b, false)
	// The live scheduler notices the new session before the usual scan is due.
	checkFile(t, b.folder, "reconnected.txt", true)
	awaitAutomatic(t, a.pairs, id, "active")
	if err := a.pairs.ReversePair(id); err != nil {
		t.Fatal(err)
	}
	awaitAutomatic(t, a.pairs, id, "approval-needed")
	sample(t, b.folder, "wrong-direction.txt", "wrong-direction.txt")
	a.pairs.automaticTick(time.Now().Add(2 * automaticInterval))
	checkFile(t, a.folder, "wrong-direction.txt", false)
}

func TestAutomaticSyncWithEmptyPreviewAndRevokedScope(t *testing.T) {
	a, b, id := approvedTestPair(t)
	offer := beginAutomatic(t, a, b, id)
	entries, err := b.pairs.TransferSelection(offer.ID, 0)
	if err != nil || entries == nil || len(entries) != 0 || offer.Total != 0 {
		t.Fatalf("invalid empty setup: %+v %v %+v", entries, err, offer)
	}
	if err := b.pairs.RespondTransfer(offer.ID, true); err != nil {
		t.Fatal(err)
	}
	awaitAutomatic(t, a.pairs, id, "active")
	a.pairs.mu.Lock()
	pair := a.pairs.config.Pairs[id]
	a.pairs.mu.Unlock()
	flip := folderRequest{Op: "scan", Pair: id, Automatic: pair.Automatic.Token, Revision: pair.RemoteRevision, Push: !pair.LocalSource}
	reply, err := a.pairs.request(t.Context(), pair.PeerID, flip)
	if err != nil || reply.State != "automatic-unapproved" || reply.Snapshot != nil {
		t.Fatalf("wrong-direction automatic scan was allowed: %+v %v", reply, err)
	}
	run := &transferRun{pair: pair, offer: transferRequest{Run: newID()}}
	_, err = a.pairs.exchangeTransfer(t.Context(), run, transferRequest{
		Op: "offer", Pair: id, Revision: pair.RemoteRevision, Automatic: pair.Automatic.Token,
		Push: !pair.LocalSource, Items: []localfs.TransferItem{{Path: "unauthorized.txt", Kind: "file"}},
	})
	if !errors.Is(err, errAutomaticApproval) {
		t.Fatalf("wrong-direction automatic transfer returned %v", err)
	}
	share := b.pairs.Status().Shares[0]
	_, err = a.pairs.exchangeTransfer(t.Context(), run, transferRequest{
		Op: "offer", Pair: id, Revision: pair.RemoteRevision, Automatic: pair.Automatic.Token, Push: pair.LocalSource,
		Items: []localfs.TransferItem{{Path: "staged.txt", Kind: "file", Size: 12}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []transferRequest{{Op: "begin"}, {Op: "chunk", Data: []byte("partial")}} {
		if _, err := a.pairs.exchangeTransfer(t.Context(), run, request); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.pairs.RevokeSharedAutomatic(share.PeerID, id); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(b.folder); err != nil || len(entries) != 0 {
		t.Fatalf("revocation left staged or published files: %+v %v", entries, err)
	}
	sample(t, a.folder, "revoked.txt", "revoked.txt")
	a.pairs.automaticTick(time.Now().Add(automaticInterval))
	awaitAutomatic(t, a.pairs, id, "approval-needed")
	checkFile(t, b.folder, "revoked.txt", false)
	// The existing folder authorization still permits a user-requested preview.
	if _, err := a.pairs.CompareFolders(t.Context(), id, "quick"); err != nil {
		t.Fatal(err)
	}
}
