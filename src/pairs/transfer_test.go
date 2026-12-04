package pairs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dirsync/src/localfs"
)

func approvedTestPair(t *testing.T) (testDevice, testDevice, string) {
	t.Helper()
	a := startTestDevice(t, t.TempDir(), t.TempDir(), "Alpha")
	b := startTestDevice(t, t.TempDir(), t.TempDir(), "Bravo")
	_, remote := connect(t, a, b, true)
	id, err := a.pairs.CreatePair("Sync test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.RequestFolder(t.Context(), id, "request"); err != nil {
		t.Fatal(err)
	}
	if err := b.pairs.ApproveFolder(remote.Peer.ID, id); err != nil {
		t.Fatal(err)
	}
	return a, b, id
}

func waitTransfer(t *testing.T, s *Service, state string) TransferView {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		view := s.Status().Transfer
		if view.Phase == state {
			return view
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("wanted %q, got %+v", state, s.Status().Transfer)
	return TransferView{}
}

func selectTransfer(t *testing.T, s *Service, id string, names ...string) uint64 {
	t.Helper()
	page, err := s.CompareFolders(t.Context(), id, "verified")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StartTransfer(id, page.Revision); err == nil {
		t.Fatal("transfer started without selected items")
	}
	selected := 0
	for _, row := range page.Rows {
		for _, name := range names {
			if row.Path == name {
				if err := s.SelectPreviewItems(page.Revision, row.ID, true); err != nil {
					t.Fatal(err)
				}
				selected++
			}
		}
	}
	if selected != len(names) {
		t.Fatalf("only found %d of %d entries", selected, len(names))
	}
	return page.Revision
}

func TestManualSyncCopiesSelectedFilesInBothDirections(t *testing.T) {
	a, b, id := approvedTestPair(t)
	data := bytes.Repeat([]byte("multi-chunk file\n"), transferChunk/4)
	if err := os.Mkdir(filepath.Join(a.folder, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	sample(t, a.folder, "nested/selected.bin", string(data))
	sample(t, a.folder, "zero.bin", "")
	if err := os.Mkdir(filepath.Join(a.folder, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2024, 6, 15, 11, 30, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(a.folder, "nested/selected.bin"), stamp, stamp); err != nil {
		t.Fatal(err)
	}
	sample(t, a.folder, "unselected.txt", "leave it here")
	sample(t, a.folder, "late.txt", "source content")
	sample(t, b.folder, "return.txt", "copy in the other direction")
	revision := selectTransfer(t, a.pairs, id, "nested/selected.bin", "late.txt", "zero.bin", "empty")
	sample(t, b.folder, "late.txt", "new destination content")
	if err := a.pairs.StartTransfer(id, revision); err != nil {
		t.Fatal(err)
	}
	pending := waitTransfer(t, b.pairs, "approval")
	if _, err := os.Stat(filepath.Join(b.folder, "nested")); !os.IsNotExist(err) {
		t.Fatal("the recipient wrote files before the owner approved")
	}
	items, err := b.pairs.TransferSelection(pending.ID, 0)
	if err != nil || len(items) != 4 {
		t.Fatalf("wrong proposal: %+v %v", items, err)
	}
	if err := b.pairs.RespondTransfer(pending.ID, true); err != nil {
		t.Fatal(err)
	}
	result := waitTransfer(t, a.pairs, "finished")
	if result.Completed != 3 || result.Failed != 1 {
		t.Fatalf("wrong transfer result: %+v", result)
	}
	read := func(dir, name string) []byte {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return content
	}
	if !bytes.Equal(data, read(b.folder, "nested/selected.bin")) ||
		!bytes.Equal(data, read(a.folder, "nested/selected.bin")) ||
		string(read(b.folder, "late.txt")) != "new destination content" {
		t.Fatal("copy changed source bytes or overwrote a destination file")
	}
	if _, err := os.Stat(filepath.Join(b.folder, "unselected.txt")); !os.IsNotExist(err) {
		t.Fatal("an unselected file was copied")
	}
	info, err := os.Stat(filepath.Join(b.folder, "nested/selected.bin"))
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatalf("copied file timestamp: %v %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(b.folder, "empty")); err != nil || !info.IsDir() {
		t.Fatalf("empty folder was not copied: %v %v", info, err)
	}
	if len(read(b.folder, "zero.bin")) != 0 {
		t.Fatal("zero-byte file gained contents")
	}
	if err := a.pairs.ReversePair(id); err != nil {
		t.Fatal(err)
	}
	revision = selectTransfer(t, a.pairs, id, "return.txt")
	if err := a.pairs.StartTransfer(id, revision); err != nil {
		t.Fatal(err)
	}
	pending = waitTransfer(t, b.pairs, "approval")
	if err := b.pairs.RespondTransfer(pending.ID, true); err != nil {
		t.Fatal(err)
	}
	result = waitTransfer(t, a.pairs, "finished")
	if result.Completed != 1 || result.Failed != 0 || !bytes.Equal(read(a.folder, "return.txt"), read(b.folder, "return.txt")) {
		t.Fatalf("wrong reverse result: %+v", result)
	}
}

func TestManualSyncCleansUpInterruptedAndInvalidFiles(t *testing.T) {
	for _, stop := range []string{"cancel", "disconnect", "checksum"} {
		t.Run(stop, func(t *testing.T) {
			a, b, id := approvedTestPair(t)
			if _, err := a.pairs.RequestFolder(t.Context(), id, "status"); err != nil {
				t.Fatal(err)
			}
			pair := a.pairs.config.Pairs[id]
			run := &transferRun{pair: pair, offer: transferRequest{Run: newID()}}
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			send := func(request transferRequest) error {
				_, err := a.pairs.exchangeTransfer(ctx, run, request)
				return err
			}
			offer := transferRequest{Op: "offer", Pair: id, Revision: pair.RemoteRevision, Push: true,
				Items: []localfs.TransferItem{{Path: "file.bin", Kind: "file", Size: 8}}}
			unsafe := offer
			unsafe.Items = []localfs.TransferItem{{Path: "../outside.bin", Kind: "file", Size: 8}}
			if err := send(unsafe); err == nil {
				t.Fatal("an outside-root path was accepted")
			}
			if err := send(offer); err != nil {
				t.Fatal(err)
			}
			if err := send(transferRequest{Op: "begin"}); err == nil {
				t.Fatal("the remote device permitted a write before approval")
			}
			if err := b.pairs.RespondTransfer(run.offer.Run, true); err != nil {
				t.Fatal(err)
			}
			if err := send(transferRequest{Op: "begin", Index: 1}); err == nil {
				t.Fatal("an entry outside the approved selection was accepted")
			}
			if err := send(transferRequest{Op: "begin"}); err != nil {
				t.Fatal(err)
			}
			if err := send(transferRequest{Op: "chunk", Data: []byte("test")}); err != nil {
				t.Fatal(err)
			}
			switch stop {
			case "cancel":
				if err := send(transferRequest{Op: "cancel"}); err != nil {
					t.Fatal(err)
				}
				waitTransfer(t, b.pairs, "cancelled")
			case "disconnect":
				a.devices.Disconnect()
				waitTransfer(t, b.pairs, "interrupted")
			case "checksum":
				if err := send(transferRequest{Op: "chunk", Data: []byte("test")}); err != nil {
					t.Fatal(err)
				}
				wrong := sha256.Sum256([]byte("wrong"))
				if err := send(transferRequest{Op: "finish", Digest: hex.EncodeToString(wrong[:])}); err == nil {
					t.Fatal("corrupted content passed verification")
				}
			}
			files, err := os.ReadDir(b.folder)
			if err != nil || len(files) != 0 {
				t.Fatalf("interrupted file was left behind: %v %v", files, err)
			}
		})
	}
}
