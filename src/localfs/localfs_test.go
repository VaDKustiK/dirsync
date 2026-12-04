package localfs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func fixtureFile(t *testing.T, root, name, body string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func openFixture(t *testing.T, dir string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func TestScanNestedMetadata(t *testing.T) {
	dir := t.TempDir()
	fixtureFile(t, dir, "one/two/café.txt", "hello")
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest, err := Scan(context.Background(), openFixture(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if len(manifest.Entries) != 4 || len(manifest.Issues) != 0 {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}
	for _, entry := range manifest.Entries {
		if entry.Path == "one/two/café.txt" && entry.Kind == "file" && entry.Size == 5 && !entry.Modified.IsZero() {
			return
		}
	}
	t.Fatalf("missing file metadata: %+v", manifest)
}

func TestScanCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	root := openFixture(t, t.TempDir())
	if m, err := Scan(ctx, root); !errors.Is(err, context.Canceled) || len(m.Entries) != 0 {
		t.Fatalf("got manifest %+v and error %v", m, err)
	}
}

func TestScanSkipsLinks(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	fixtureFile(t, outside, "private.txt", "outside")
	if err := os.Symlink(outside, filepath.Join(dir, "outside")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "loop")); err != nil {
		t.Fatal(err)
	}
	root := openFixture(t, dir)
	manifest, err := Scan(context.Background(), root)
	if err != nil || len(manifest.Entries) != 0 || len(manifest.Issues) != 2 {
		t.Fatalf("got manifest %+v and error %v", manifest, err)
	}
	if approved, err := approve(filepath.Join(dir, "outside")); err == nil {
		approved.Close()
		t.Fatal("approved a symbolic link")
	}
	if f, err := root.Open(filepath.Join("outside", "private.txt")); err == nil {
		f.Close()
		t.Fatal("root allowed access outside the approved folder")
	}
}

func TestPlaceNewDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	fixtureFile(t, dir, "staged", "new file")
	fixtureFile(t, dir, "existing", "original")
	root := openFixture(t, dir)
	if err := PlaceNew(root, "staged", "existing"); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected a conflict, got %v", err)
	}
	if err := PlaceNew(root, "staged", "copied"); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"staged": "new file", "copied": "new file", "existing": "original"} {
		got, err := root.ReadFile(name)
		if err != nil || string(got) != want {
			t.Fatalf("%s: got %q, %v", name, got, err)
		}
	}
	if err := PlaceNew(root, "staged", "../escaped"); err == nil {
		t.Fatal("accepted a path outside the approved root")
	}
}

func TestPlaceNewConcurrentConflict(t *testing.T) {
	dir := t.TempDir()
	fixtureFile(t, dir, "staged-a", "A")
	fixtureFile(t, dir, "staged-b", "B")
	root := openFixture(t, dir)
	var workers sync.WaitGroup
	outcomes := make(chan error, 2)
	start := make(chan struct{})
	for _, staged := range []string{"staged-a", "staged-b"} {
		workers.Go(func() {
			<-start
			outcomes <- PlaceNew(root, staged, "new")
		})
	}
	close(start)
	workers.Wait()
	close(outcomes)

	var successes int
	for err := range outcomes {
		switch {
		case err == nil:
			successes++
		case !errors.Is(err, fs.ErrExist):
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("expected one successful placement, got %d", successes)
	}
	data, err := root.ReadFile("new")
	if err != nil || (string(data) != "A" && string(data) != "B") {
		t.Fatalf("unexpected destination contents %q: %v", data, err)
	}
}

func TestServiceRequiresApprovedFolders(t *testing.T) {
	source, destination := t.TempDir(), t.TempDir()
	fixtureFile(t, source, "from-source.txt", "payload")
	service := NewService(func(side string) (string, error) {
		if side == "source" {
			return source, nil
		}
		return destination, nil
	})
	t.Cleanup(func() { service.ServiceShutdown() })
	if _, err := service.SelectFolder(source); err == nil {
		t.Fatal("service accepted a pathname from the frontend")
	}
	if _, err := service.ScanFolders(context.Background()); err == nil {
		t.Fatal("scan started without approved folders")
	}
	for _, side := range []string{"source", "destination"} {
		if _, err := service.SelectFolder(side); err != nil {
			t.Fatal(err)
		}
	}
	result, err := service.ScanFolders(context.Background())
	if err != nil || result.Source.Files != 1 || result.Destination.Files != 0 {
		t.Fatalf("got %+v, %v", result, err)
	}
}

func TestStagedFileDoesNotReplaceLateDestination(t *testing.T) {
	dir := t.TempDir()
	root, err := ApproveFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	content := []byte("staged contents")
	transfer, err := root.Stage(TransferItem{Path: "result", Kind: "file", Size: int64(len(content))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(transfer.Close)
	if err := transfer.WriteChunk(content); err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, dir, "result", "late destination")
	digest := sha256.Sum256(content)
	if err := transfer.Commit(t.Context(), hex.EncodeToString(digest[:])); err == nil {
		t.Fatal("commit replaced an existing destination")
	} else if !errors.Is(err, fs.ErrExist) {
		t.Fatalf("expected a no-clobber failure, got %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "result"))
	if err != nil || string(got) != "late destination" {
		t.Fatalf("the late destination changed: %q %v", got, err)
	}
}
