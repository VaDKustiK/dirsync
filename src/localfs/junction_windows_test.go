package localfs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestScanSkipsWindowsJunction(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	fixtureFile(t, outside, "private.txt", "outside")
	junction := filepath.Join(dir, "junction")
	if output, err := exec.Command("cmd.exe", "/d", "/c", "mklink", "/J", junction, outside).CombinedOutput(); err != nil {
		t.Fatalf("create test junction: %v: %s", err, output)
	}
	t.Cleanup(func() { os.Remove(junction) })
	root := openFixture(t, dir)
	manifest, err := Scan(context.Background(), root)
	if err != nil || len(manifest.Entries) != 0 || len(manifest.Issues) != 1 {
		t.Fatalf("got manifest %+v and error %v", manifest, err)
	}
	if approved, err := approve(junction); err == nil {
		approved.Close()
		t.Fatal("approved a junction")
	}
	if file, err := root.Open(filepath.Join("junction", "private.txt")); err == nil {
		file.Close()
		t.Fatal("the rooted open resolved a junction outside the approved folder")
	}
}
