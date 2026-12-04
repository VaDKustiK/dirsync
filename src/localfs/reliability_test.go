package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRecoverStagingPreservesPublishedAndReplacementFiles(t *testing.T) {
	for _, scenario := range []string{"interrupted", "published", "replaced"} {
		t.Run(scenario, func(t *testing.T) {
			folder := t.TempDir()
			journal := t.TempDir()
			approved, err := ApproveFolder(folder)
			if err != nil {
				t.Fatal(err)
			}
			data := []byte("verified data")
			staged, err := approved.Stage(TransferItem{Path: "result.txt", Kind: "file", Size: int64(len(data))})
			if err != nil {
				t.Fatal(err)
			}
			if err := staged.Track(journal); err != nil {
				t.Fatal(err)
			}
			bytes := data
			if scenario == "interrupted" {
				bytes = bytes[:3]
			}
			if err := staged.WriteChunk(bytes); err != nil {
				t.Fatal(err)
			}
			root := openFixture(t, folder)
			snapshot, err := Scan(t.Context(), root)
			if err != nil || len(snapshot.Entries) != 0 || len(snapshot.Issues) != 1 {
				t.Fatalf("partial transfer showed up as an eligible file: %+v %v", snapshot, err)
			}
			root.Close()
			if scenario == "published" {
				hash := sha256.Sum256(data)
				if err := staged.Commit(t.Context(), hex.EncodeToString(hash[:])); err != nil {
					t.Fatal(err)
				}
			}
			// Simulate a process exit before the normal staging cleanup.
			staged.file.Close()
			staged.parent.Close()
			temp := filepath.Join(folder, staged.temp)
			if scenario == "replaced" {
				if err := os.Rename(temp, filepath.Join(folder, "old-stage")); err != nil {
					t.Fatal(err)
				}
				fixtureFile(t, folder, staged.temp, "unrelated replacement")
			}
			err = RecoverStaging(journal)
			if scenario == "replaced" {
				body, readErr := os.ReadFile(temp)
				if err == nil || readErr != nil || string(body) != "unrelated replacement" {
					t.Fatalf("unexpected recovery: %v %q %v", err, body, readErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(temp); !os.IsNotExist(err) {
				t.Fatalf("stage remains after recovery: %v", err)
			}
			result, err := os.ReadFile(filepath.Join(folder, "result.txt"))
			if scenario == "published" && (err != nil || string(result) != string(data)) ||
				scenario == "interrupted" && !os.IsNotExist(err) {
				t.Fatalf("unexpected final entry: %q %v", result, err)
			}
		})
	}
}

func TestScanLargeDirectory(t *testing.T) {
	dir := t.TempDir()
	const count = 3000
	for i := range count {
		fixtureFile(t, dir, fmt.Sprintf("file-%05d.txt", i), "")
	}
	root := openFixture(t, dir)
	manifest, err := Scan(t.Context(), root)
	if err != nil || len(manifest.Entries) != count || len(manifest.Issues) != 0 {
		t.Fatalf("scan returned %d entries and %d issues: %v", len(manifest.Entries), len(manifest.Issues), err)
	}
	if _, err := scan(t.Context(), root, count-1); err != ErrSnapshotLimit {
		t.Fatalf("entry limit did not stop the scan: %v", err)
	}
}

func BenchmarkCompareLargeSnapshot(b *testing.B) {
	const count = 40_000
	source := Snapshot{Manifest: Manifest{Entries: make([]Entry, count)}}
	for i := range count {
		source.Manifest.Entries[i] = Entry{Path: fmt.Sprintf("file-%05d.txt", i), Kind: "file", Size: 16}
	}
	destination := Snapshot{Manifest: Manifest{Entries: source.Manifest.Entries[:count/2]}}
	b.ReportAllocs()
	for b.Loop() {
		preview, err := CompareSnapshots(b.Context(), source, destination, runtime.GOOS, false)
		if err != nil || preview.Page(1, "missing", "", 0).Counts["missing"] != count/2 {
			b.Fatal("incorrect comparison", err)
		}
	}
}
