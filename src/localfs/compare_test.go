package localfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestComparisonStatusesWithRealFiles(t *testing.T) {
	ctx := t.Context()
	source, destination := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{
		"shared.txt": "same", "different.txt": "AB", "size.txt": "longer", "missing.txt": "new",
		"blocked/child.txt": "child", "file-to-folder": "local file", "folder-start/new.txt": "new",
	} {
		fixtureFile(t, source, name, body)
	}
	for name, body := range map[string]string{
		"shared.txt": "same", "different.txt": "CD", "size.txt": "-", "only.txt": "keep",
		"blocked": "file", "file-to-folder/keep.txt": "keep",
	} {
		fixtureFile(t, destination, name, body)
	}
	roots := [2]*os.Root{openFixture(t, source), openFixture(t, destination)}
	src, dst, err := scanPair(ctx, roots)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"quick", "verified"} {
		t.Run(mode, func(t *testing.T) {
			opts := compareOptions{probe: func(name string) (status, string) {
				return probeDestination(roots[1], name)
			}}
			want := map[string]status{
				"shared.txt": unverified, "different.txt": unverified, "size.txt": conflict,
				"missing.txt": missing, "only.txt": destinationOnly, "blocked": conflict,
				"blocked/child.txt": conflict, "file-to-folder": conflict,
				"folder-start": missing, "folder-start/new.txt": missing,
				"file-to-folder/keep.txt": destinationOnly,
			}
			if mode == "verified" {
				opts.verify = func(ctx context.Context, a, b Entry) (bool, error) {
					return verifyFiles(ctx, roots, a, b)
				}
				want["shared.txt"] = matching
				want["different.txt"] = conflict
			}
			rows, err := compareManifests(ctx, src, dst, opts)
			if err != nil {
				t.Fatal(err)
			}
			assertStatuses(t, rows, want)
		})
	}
}

func TestComparisonBlocksAliasesAndUnavailableParents(t *testing.T) {
	source := Manifest{Entries: []Entry{
		{Path: "Music", Kind: "folder"}, {Path: "Music/new.txt", Kind: "file"},
		{Path: "ø.txt", Kind: "file"}, {Path: "Ø.TXT", Kind: "file"},
		{Path: "café.txt", Kind: "file"}, {Path: "unsupported/inside.txt", Kind: "file"},
		{Path: "CON.txt", Kind: "file"}, {Path: "ordinary./inside.txt", Kind: "file"},
		{Path: "../escape.txt", Kind: "file"}, {Path: "real.txt", Kind: "file"},
	}}
	destination := Manifest{
		Entries: []Entry{{Path: "music", Kind: "folder"}, {Path: "cafe\u0301.txt", Kind: "file"}},
		Issues:  []Issue{{Path: "unsupported", Reason: "Link or reparse point"}},
	}
	rows, err := compareManifests(t.Context(), source, destination, compareOptions{targetOS: "windows"})
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, rows, map[string]status{
		"Music": conflict, "Music/new.txt": conflict, "ø.txt": conflict, "Ø.TXT": conflict,
		"café.txt": conflict, "unsupported": skipped, "unsupported/inside.txt": skipped,
		"CON.txt": skipped, "ordinary./inside.txt": skipped, "../escape.txt": skipped, "real.txt": missing,
	})
}

func TestVerifiedFileChangedAfterScan(t *testing.T) {
	source, destination := t.TempDir(), t.TempDir()
	fixtureFile(t, source, "changed.txt", "old")
	fixtureFile(t, destination, "changed.txt", "old")
	roots := [2]*os.Root{openFixture(t, source), openFixture(t, destination)}
	ctx := t.Context()
	a, b, err := scanPair(ctx, roots)
	if err != nil {
		t.Fatal(err)
	}
	fixtureFile(t, source, "changed.txt", "new size")
	rows, err := compareManifests(ctx, a, b, compareOptions{verify: func(ctx context.Context, a, b Entry) (bool, error) {
		return verifyFiles(ctx, roots, a, b)
	}})
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, rows, map[string]status{"changed.txt": unverified})
}

func TestDestinationAppearingAfterScanIsIneligible(t *testing.T) {
	dir := t.TempDir()
	root := openFixture(t, dir)
	fixtureFile(t, dir, "occupied", "existing")
	src := Manifest{Entries: []Entry{{Path: "occupied", Kind: "file"}}}
	rows, err := compareManifests(t.Context(), src, Manifest{}, compareOptions{probe: func(name string) (status, string) {
		return probeDestination(root, name)
	}})
	if err != nil {
		t.Fatal(err)
	}
	assertStatuses(t, rows, map[string]status{"occupied": conflict})
}

func TestPreviewPaginationAndSelection(t *testing.T) {
	rows := []comparisonRow{
		{Path: "music", Kind: "folder", Status: matching},
		{Path: "music/new.txt", Kind: "file", Size: 5, Status: missing},
		{Path: "music/old.txt", Kind: "file", Size: 90, Status: conflict},
		{Path: "music-more/new.txt", Kind: "file", Size: 11, Status: missing},
		{Path: "extra", Kind: "file", Status: destinationOnly},
	}
	for i := range 5000 {
		rows = append(rows, comparisonRow{Path: fmt.Sprintf("bulk/%05d.txt", i), Kind: "file", Size: 2, Status: missing})
	}
	p := newPreview(rows)
	query := p.page(1, "all", "MUSIC", 0)
	if len(query.Rows) != 4 || query.Rows[0].Path != "music" || !query.Rows[0].CanSelect {
		t.Fatalf("unexpected search result: %+v", query.Rows)
	}
	conflicts := p.page(1, "conflict", "", 0)
	if len(conflicts.Rows) != 1 || conflicts.Rows[0].CanSelect {
		t.Fatalf("unexpected conflict result: %+v", conflicts.Rows)
	}
	if err := p.selectRow(conflicts.Rows[0].ID, true); err == nil {
		t.Fatal("conflict was selectable")
	}
	if err := p.selectRow(query.Rows[0].ID, true); err != nil || p.totals.Files != 1 || p.totals.Bytes != 5 {
		t.Fatalf("subtree selection: %+v, %v", p.totals, err)
	}
	if err := p.selectRow(-1, true); err != nil || p.totals.Files != 5002 || p.totals.Bytes != 10016 {
		t.Fatalf("bulk selection: %+v, %v", p.totals, err)
	}
	last := p.page(1, "missing", "", 999)
	if last.Pages != 101 || last.Page != 100 || len(last.Rows) != 2 || !last.Rows[0].Selected {
		t.Fatalf("unexpected last page: %+v", last)
	}
	if err := p.selectRow(-1, false); err != nil || p.totals != (selectionTotals{}) {
		t.Fatalf("clear selection: %+v, %v", p.totals, err)
	}
}

func TestComparisonRequiresCurrentSnapshot(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	fixtureFile(t, src, "new.txt", "one")
	s := NewService(func(side string) (string, error) {
		if side == "source" {
			return src, nil
		}
		return dst, nil
	})
	t.Cleanup(func() { s.ServiceShutdown() })
	for _, side := range []string{"source", "destination"} {
		if _, err := s.SelectFolder(side); err != nil {
			t.Fatal(err)
		}
	}
	first, err := s.CompareFolders(t.Context(), "quick")
	if err != nil || len(first.Rows) != 1 {
		t.Fatalf("first result: %+v, %v", first, err)
	}
	if _, err := s.SelectFolder("source"); err != nil {
		t.Fatal(err)
	}
	if err := s.SelectPreviewItems(first.Revision, first.Rows[0].ID, true); err == nil {
		t.Fatal("folder change kept the old selection valid")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.CompareFolders(ctx, "verified"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled comparison: %v", err)
	}
}

func assertStatuses(t *testing.T, rows []comparisonRow, want map[string]status) {
	t.Helper()
	if len(rows) != len(want) {
		t.Fatalf("got %d rows, want %d: %+v", len(rows), len(want), rows)
	}
	for _, row := range rows {
		if row.Status != want[row.Path] {
			t.Errorf("%s: got %s (%s), want %s", row.Path, row.Status, row.Reason, want[row.Path])
		}
	}
}
