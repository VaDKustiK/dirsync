package localfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveAppDataKeepsFoldersAndUnmanagedFiles(t *testing.T) {
	profile := t.TempDir()
	source := t.TempDir()
	fixtureFile(t, source, "keep.txt", "source contents")
	fixtureFile(t, profile, "device.key", "key")
	fixtureFile(t, profile, "trusted-devices.json", "{}")
	fixtureFile(t, profile, "directory-pairs.json", "{}")
	fixtureFile(t, profile, "unmanaged/keep.txt", "unmanaged contents")

	if err := RemoveAppData(profile); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"device.key", "trusted-devices.json", "directory-pairs.json"} {
		if _, err := os.Stat(filepath.Join(profile, name)); !os.IsNotExist(err) {
			t.Fatalf("profile file %q remains: %v", name, err)
		}
	}
	for name, expected := range map[string]string{
		filepath.Join(source, "keep.txt"):               "source contents",
		filepath.Join(profile, "unmanaged", "keep.txt"): "unmanaged contents",
	} {
		got, err := os.ReadFile(name)
		if err != nil || string(got) != expected {
			t.Fatalf("user file changed: %q %v", got, err)
		}
	}
}

func TestRemoveAppDataRejectsUnexpectedDirectory(t *testing.T) {
	profile := t.TempDir()
	fixtureFile(t, profile, "device.key/keep.txt", "user contents")
	fixtureFile(t, profile, "directory-pairs.json", "{}")
	if err := RemoveAppData(profile); err == nil {
		t.Fatal("cleanup accepted a directory in place of the device key")
	}
	if _, err := os.Stat(filepath.Join(profile, "directory-pairs.json")); err != nil {
		t.Fatal("cleanup started deleting state after an invalid entry", err)
	}
}
