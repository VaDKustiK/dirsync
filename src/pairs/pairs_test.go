package pairs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dirsync/src/devices"
)

type testDevice struct {
	dir     string
	folder  string
	devices *devices.Service
	pairs   *Service
}

func startTestDevice(t *testing.T, dir, folder, name string) testDevice {
	t.Helper()
	d := devices.NewService(devices.Config{
		Dir: dir, Name: name, Version: "test", Listen: "127.0.0.1:0", NoDiscovery: true,
	})
	pairs, err := NewService(dir, d, func(string) (string, error) {
		return folder, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		d.Stop()
		pairs.ServiceShutdown()
	})
	return testDevice{dir, folder, d, pairs}
}

func await(t *testing.T, d *devices.Service, condition func(devices.Status) bool) devices.Status {
	t.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		status := d.Status()
		if condition(status) {
			return status
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("unexpected device state: %+v", d.Status())
	return devices.Status{}
}

func connect(t *testing.T, a, b testDevice, first bool) (devices.Status, devices.Status) {
	t.Helper()
	if err := a.devices.Connect(b.devices.Status().Addresses[0], ""); err != nil {
		t.Fatal(err)
	}
	if first {
		for _, d := range []*devices.Service{a.devices, b.devices} {
			status := await(t, d, func(status devices.Status) bool { return status.Phase == "pairing" })
			if err := d.Respond(status.Session, true); err != nil {
				t.Fatal(err)
			}
		}
	}
	connected := func(status devices.Status) bool { return status.Phase == "connected" }
	return await(t, a.devices, connected), await(t, b.devices, connected)
}

func sample(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDirectoryPairScopeAndPersistence(t *testing.T) {
	aDir, aRoot := t.TempDir(), t.TempDir()
	bDir, bRoot := t.TempDir(), t.TempDir()
	sample(t, aRoot, "local.txt", "local")
	sample(t, bRoot, "remote.txt", "remote")
	sample(t, aRoot, "same.txt", "same")
	sample(t, bRoot, "same.txt", "same")
	sample(t, aRoot, "clash.txt", "one")
	sample(t, bRoot, "clash.txt", "two")
	a := startTestDevice(t, aDir, aRoot, "Alpha")
	b := startTestDevice(t, bDir, bRoot, "Bravo")
	alpha, bravo := connect(t, a, b, true)
	pingCtx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id, err := a.pairs.CreatePair("Documents")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.CompareFolders(pingCtx, id, "quick"); err == nil {
		t.Fatal("device trust alone allowed a folder scan")
	}
	if state, err := a.pairs.RequestFolder(pingCtx, id, "request"); err != nil || state != "pending" {
		t.Fatalf("sending request: %s %v", state, err)
	}
	if pending := b.pairs.Status().Pending; len(pending) != 1 || pending[0].Folder != "" {
		t.Fatalf("unexpected incoming folder request: %+v", pending)
	}
	if err := b.pairs.ApproveFolder(bravo.Peer.ID, id); err != nil {
		t.Fatal(err)
	}
	if state, err := a.pairs.RequestFolder(pingCtx, id, "status"); err != nil || state != "approved" {
		t.Fatalf("checking approval: %s %v", state, err)
	}
	if info := a.pairs.Status().Pairs[0]; info.Remote != filepath.Base(bRoot) || info.Local != aRoot {
		t.Fatalf("unexpected folder labels: %+v", info)
	}
	payload, err := json.Marshal(map[string]any{"op": "scan", "pair": id, "path": bDir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.send(pingCtx, alpha.Peer.ID, payload); err == nil {
		t.Fatal("a request with a peer-chosen path was accepted")
	}
	if alternate, err := a.pairs.CreatePair("Other Documents"); err != nil {
		t.Fatal(err)
	} else if _, err := a.pairs.CompareFolders(pingCtx, alternate, "quick"); err == nil {
		t.Fatal("folder approval leaked into another pair")
	}
	quick, err := a.pairs.CompareFolders(pingCtx, id, "quick")
	if err != nil || quick.Counts["missing"] != 1 || quick.Counts["unverified"] != 2 {
		t.Fatalf("quick comparison: %+v %v", quick.Counts, err)
	}
	verified, err := a.pairs.CompareFolders(pingCtx, id, "verified")
	if err != nil || verified.Counts["missing"] != 1 || verified.Counts["matching"] != 1 || verified.Counts["conflict"] != 1 {
		t.Fatalf("verified comparison: %+v %v", verified.Counts, err)
	}
	if err := a.pairs.ReversePair(id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.ComparisonPage(verified.Revision, "all", "", 0); err == nil {
		t.Fatal("reversing direction left the old preview active")
	}
	reversed, err := a.pairs.CompareFolders(pingCtx, id, "verified")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range reversed.Rows {
		if row.Path == "remote.txt" && row.Status != "missing" {
			t.Fatalf("reversed result: %+v", row)
		}
	}
	a.devices.Stop()
	b.devices.Stop()
	a = startTestDevice(t, aDir, aRoot, "Alpha")
	b = startTestDevice(t, bDir, bRoot, "Bravo")
	_, bravo = connect(t, a, b, false)
	if state, err := a.pairs.RequestFolder(pingCtx, id, "status"); err != nil || state != "approved" {
		t.Fatalf("persisted approval: %s %v", state, err)
	}
	if err := b.pairs.RevokeFolder(bravo.Peer.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.CompareFolders(pingCtx, id, "quick"); err == nil {
		t.Fatal("revoked approval allowed scanning")
	}
	if err := a.pairs.RemovePair(id); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(aRoot, "local.txt"), filepath.Join(bRoot, "remote.txt")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
	}
}

func TestApprovalRejectsReplacedDirectory(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "selected")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	d := startTestDevice(t, t.TempDir(), folder, "Alpha")
	approved, err := d.pairs.choose("test folder")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder, filepath.Join(dir, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := approved.Snapshot(t.Context(), false); err == nil {
		t.Fatal("a replacement directory inherited an approval")
	}
}
