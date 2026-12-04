package pairs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectSameHostOverlappingRoots(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.Mkdir(nested, 0700); err != nil {
		t.Fatal(err)
	}
	a := startTestDevice(t, t.TempDir(), root, "Alpha")
	b := startTestDevice(t, t.TempDir(), nested, "Bravo")
	_, remote := connect(t, a, b, true)
	id, err := a.pairs.CreatePair("Overlap")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.pairs.RequestFolder(t.Context(), id, "request"); err != nil {
		t.Fatal(err)
	}
	if err := b.pairs.ApproveFolder(remote.Peer.ID, id); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := a.pairs.CompareFolders(t.Context(), id, "quick"); err == nil || !strings.Contains(err.Error(), "do not contain each other") {
			t.Fatalf("overlapping folders were accepted: %v", err)
		}
		if err := a.pairs.ReversePair(id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLargeFileAndLocalHistory(t *testing.T) {
	a, b, id := approvedTestPair(t)
	const size = 24 << 20
	content := bytes.Repeat([]byte("a"), size)
	sample(t, a.folder, "large.bin", string(content))
	revision := selectTransfer(t, a.pairs, id, "large.bin")
	if err := a.pairs.StartTransfer(id, revision); err != nil {
		t.Fatal(err)
	}
	pending := waitTransfer(t, b.pairs, "approval")
	if err := b.pairs.RespondTransfer(pending.ID, true); err != nil {
		t.Fatal(err)
	}
	finished := waitTransfer(t, a.pairs, "finished")
	got, err := os.ReadFile(filepath.Join(b.folder, "large.bin"))
	if err != nil || !bytes.Equal(got, content) || finished.Copied != size || finished.Completed != 1 {
		t.Fatalf("large transfer failed: %+v %v", finished, err)
	}
	config, err := readSettings(a.dir)
	if err != nil || len(config.History) != 1 || config.History[0].Outcome != "finished" {
		t.Fatalf("missing saved history: %+v %v", config.History, err)
	}
	if err := a.pairs.ClearHistory(); err != nil {
		t.Fatal(err)
	}
	config, err = readSettings(a.dir)
	if err != nil || len(config.History) != 0 || len(config.Pairs) != 1 {
		t.Fatalf("unexpected settings after clearing history: %+v %v", config, err)
	}
	if text := a.pairs.DiagnosticSummary(); strings.Contains(text, a.folder) || strings.Contains(text, "large.bin") {
		t.Fatal("diagnostic summary included a local path or filename")
	}
}
