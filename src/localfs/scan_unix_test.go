//go:build linux || darwin

package localfs

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestScanSkipsUnsupportedFile(t *testing.T) {
	dir := t.TempDir()
	listener, err := net.Listen("unix", filepath.Join(dir, "socket"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	manifest, err := Scan(context.Background(), openFixture(t, dir))
	if err != nil || len(manifest.Entries) != 0 || len(manifest.Issues) != 1 {
		t.Fatalf("got manifest %+v and error %v", manifest, err)
	}
}

func TestScanReportsInvalidUTF8(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "invalid-\xff")
	if err := os.WriteFile(filename, []byte("data"), 0o600); err != nil {
		t.Skipf("filesystem rejects invalid UTF-8 names: %v", err)
	}
	manifest, err := Scan(context.Background(), openFixture(t, dir))
	if err != nil || len(manifest.Entries) != 0 || len(manifest.Issues) != 1 {
		t.Fatalf("got manifest %+v and error %v", manifest, err)
	}
}
