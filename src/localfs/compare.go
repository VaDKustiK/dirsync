package localfs

import (
	"context"
	"io/fs"
	"path"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

type status string

const (
	missing         status = "missing"
	matching        status = "matching"
	unverified      status = "unverified"
	conflict        status = "conflict"
	destinationOnly status = "destination-only"
	skipped         status = "skipped"
)

type comparisonRow struct {
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Size   int64  `json:"size"`
	Status status `json:"status"`
	Reason string `json:"reason,omitempty"`
	Side   string `json:"side,omitempty"`
}

type pathMatch struct {
	entry     Entry
	collision bool
}

type manifestIndex struct {
	paths  map[string]pathMatch
	issues map[string]bool
}

var foldPath = cases.Fold()

func pathKey(name string) string {
	// Keep the exact names for display and file operations. The folded key
	// discovers aliases without accepting one spelling in place of another.
	uppercase := false
	for i := range len(name) {
		char := name[i]
		if char >= 0x80 {
			return norm.NFC.String(foldPath.String(norm.NFC.String(name)))
		}
		uppercase = uppercase || char >= 'A' && char <= 'Z'
	}
	if uppercase {
		return strings.ToLower(name)
	}
	return name
}

func indexManifest(ctx context.Context, m Manifest) (manifestIndex, error) {
	index := manifestIndex{paths: make(map[string]pathMatch, len(m.Entries)), issues: make(map[string]bool, len(m.Issues))}
	for _, e := range m.Entries {
		if err := ctx.Err(); err != nil {
			return manifestIndex{}, err
		}
		key := pathKey(e.Path)
		previous, exists := index.paths[key]
		if exists {
			previous.collision = true
			index.paths[key] = previous
		} else {
			index.paths[key] = pathMatch{entry: e}
		}
	}
	for _, issue := range m.Issues {
		index.issues[pathKey(issue.Path)] = true
	}
	return index, ctx.Err()
}

type compareOptions struct {
	targetOS string
	verify   func(context.Context, Entry, Entry) (bool, error)
	probe    func(string) (status, string)
}

func compareManifests(ctx context.Context, source, destination Manifest, opts compareOptions) ([]comparisonRow, error) {
	src, err := indexManifest(ctx, source)
	if err != nil {
		return nil, err
	}
	dst, err := indexManifest(ctx, destination)
	if err != nil {
		return nil, err
	}
	rows := make([]comparisonRow, 0, max(len(source.Entries), len(destination.Entries)))
	for _, entry := range source.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key := pathKey(entry.Path)
		if src.issues[key] || dst.issues[key] {
			continue
		}
		state, reason := classify(ctx, entry, src, dst, opts)
		rows = append(rows, comparisonRow{Path: entry.Path, Kind: entry.Kind, Size: entry.Size, Status: state, Reason: reason})
	}
	for _, entry := range destination.Entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if entry.Path == "." || !fs.ValidPath(entry.Path) {
			rows = append(rows, comparisonRow{Path: entry.Path, Status: skipped, Reason: "Invalid relative path", Side: "Destination"})
			continue
		}
		key := pathKey(entry.Path)
		if _, exists := src.paths[key]; exists || src.issues[key] || dst.issues[key] {
			continue
		}
		state, reason := destinationOnly, ""
		if hasSkippedParent(entry.Path, src) {
			state, reason = skipped, "A source parent folder was skipped during scanning"
		}
		rows = append(rows, comparisonRow{Path: entry.Path, Kind: entry.Kind, Size: entry.Size, Status: state, Reason: reason})
	}
	for _, side := range []struct {
		name   string
		issues []Issue
	}{{"Source", source.Issues}, {"Destination", destination.Issues}} {
		for _, issue := range side.issues {
			rows = append(rows, comparisonRow{Path: issue.Path, Status: skipped, Reason: issue.Reason, Side: side.name})
		}
	}
	return rows, ctx.Err()
}

func classify(ctx context.Context, entry Entry, src, dst manifestIndex, opts compareOptions) (status, string) {
	key := pathKey(entry.Path)
	if reason := incompatiblePath(entry.Path, opts.targetOS); reason != "" {
		return skipped, reason
	}
	if src.paths[key].collision {
		return conflict, "Several source names differ only by case or Unicode spelling"
	}
	peer, exists := dst.paths[key]
	if exists && (peer.collision || peer.entry.Path != entry.Path) {
		return conflict, "A destination name differs only by case or Unicode spelling"
	}
	for parent := path.Dir(entry.Path); parent != "."; parent = path.Dir(parent) {
		key := pathKey(parent)
		if src.issues[key] || dst.issues[key] {
			return skipped, "A parent folder was skipped during scanning"
		}
		if src.paths[key].collision {
			return conflict, "A source parent folder has a name collision"
		}
		if match, ok := dst.paths[key]; ok && (match.collision || match.entry.Path != parent || match.entry.Kind != "folder") {
			return conflict, "A destination entry blocks a parent folder"
		}
	}
	if !exists {
		if opts.probe != nil {
			return opts.probe(entry.Path)
		}
		return missing, ""
	}
	if entry.Kind != peer.entry.Kind {
		return conflict, "A file and folder occupy the same path"
	}
	if entry.Kind == "folder" {
		return matching, ""
	}
	if entry.Size != peer.entry.Size {
		return conflict, "File sizes differ"
	}
	if opts.verify == nil {
		return unverified, "Contents have not been checked"
	}
	equal, err := opts.verify(ctx, entry, peer.entry)
	if err != nil {
		return unverified, "A file changed or could not be read"
	}
	if !equal {
		return conflict, "File contents differ"
	}
	return matching, ""
}

func hasSkippedParent(name string, index manifestIndex) bool {
	for parent := path.Dir(name); parent != "."; parent = path.Dir(parent) {
		if index.issues[pathKey(parent)] {
			return true
		}
	}
	return false
}

func incompatiblePath(name, targetOS string) string {
	if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, 0) {
		return "Invalid relative path"
	}
	for component := range strings.SplitSeq(name, "/") {
		switch targetOS {
		case "windows":
			if strings.ContainsAny(component, `<>:"\|?*`) ||
				strings.ContainsFunc(component, func(r rune) bool { return r < 32 }) ||
				strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") ||
				isWindowsDeviceName(component) || utf16Units(component) > 255 {
				return "Name is incompatible with Windows"
			}
		case "darwin":
			if utf16Units(component) > 255 {
				return "Filename is too long"
			}
		default:
			if len(component) > 255 {
				return "Filename is too long"
			}
		}
	}
	return ""
}

func utf16Units(text string) int {
	count := 0
	for _, r := range text {
		count += utf16.RuneLen(r)
	}
	return count
}

func isWindowsDeviceName(component string) bool {
	base, _, _ := strings.Cut(component, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if suffix, ok := strings.CutPrefix(base, prefix); ok && len([]rune(suffix)) == 1 && strings.Contains("123456789¹²³", suffix) {
			return true
		}
	}
	return false
}
