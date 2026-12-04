package localfs

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strings"
)

const comparisonPageSize = 50

type previewRow struct {
	comparisonRow
	ID        int  `json:"id"`
	CanSelect bool `json:"canSelect"`
	Selected  bool `json:"selected"`
	Partial   bool `json:"partial"`
}

type selectionTotals struct {
	Files   int   `json:"files"`
	Folders int   `json:"folders"`
	Bytes   int64 `json:"bytes"`
}

type resultPage struct {
	Revision  uint64          `json:"revision"`
	Counts    map[status]int  `json:"counts"`
	Rows      []previewRow    `json:"rows"`
	Page      int             `json:"page"`
	Pages     int             `json:"pages"`
	Selection selectionTotals `json:"selection"`
}

type folderCounts struct {
	total    int
	selected int
}

type transferPreview struct {
	rows     []comparisonRow
	counts   map[status]int
	selected []bool
	folders  map[string]folderCounts
	totals   selectionTotals
}

func newPreview(rows []comparisonRow) *transferPreview {
	slices.SortStableFunc(rows, func(a, b comparisonRow) int { return cmp.Compare(a.Path, b.Path) })
	p := &transferPreview{
		rows: rows, selected: make([]bool, len(rows)),
		counts: make(map[status]int), folders: make(map[string]folderCounts),
	}
	for _, row := range rows {
		p.counts[row.Status]++
		if row.Status == missing {
			p.countFolders(row, 1, 0)
		}
	}
	return p
}

func (p *transferPreview) countFolders(row comparisonRow, total, selected int) {
	folder := row.Path
	if row.Kind != "folder" {
		folder = path.Dir(folder)
	}
	for ; folder != "."; folder = path.Dir(folder) {
		counts := p.folders[folder]
		counts.total += total
		counts.selected += selected
		p.folders[folder] = counts
	}
}

func (p *transferPreview) selectRow(id int, selected bool) error {
	if id == -1 {
		for index := range p.rows {
			p.selectEntry(index, selected)
		}
		return nil
	}
	if id < 0 || id >= len(p.rows) {
		return errors.New("invalid preview item")
	}
	row := p.rows[id]
	if row.Kind == "folder" && (row.Status == matching || row.Status == missing) && p.folders[row.Path].total > 0 {
		p.selectEntry(id, selected)
		prefix := row.Path + "/"
		start, _ := slices.BinarySearchFunc(p.rows, prefix, func(row comparisonRow, prefix string) int {
			return cmp.Compare(row.Path, prefix)
		})
		for i := start; i < len(p.rows) && strings.HasPrefix(p.rows[i].Path, prefix); i++ {
			p.selectEntry(i, selected)
		}
		return nil
	}
	if row.Status != missing {
		return errors.New("only missing entries are eligible")
	}
	p.selectEntry(id, selected)
	return nil
}

func (p *transferPreview) selectEntry(id int, selected bool) {
	row := p.rows[id]
	if row.Status != missing || p.selected[id] == selected {
		return
	}
	p.selected[id] = selected
	delta := 1
	if !selected {
		delta = -1
	}
	p.countFolders(row, 0, delta)
	if row.Kind == "folder" {
		p.totals.Folders += delta
	} else {
		p.totals.Files += delta
		p.totals.Bytes += int64(delta) * row.Size
	}
}

func (p *transferPreview) page(revision uint64, filter, query string, page int) resultPage {
	page = max(0, min(page, len(p.rows)/comparisonPageSize))
	query = pathKey(strings.TrimSpace(query))
	result := resultPage{
		Revision: revision, Counts: p.counts, Rows: make([]previewRow, 0, comparisonPageSize),
		Page: page, Selection: p.totals,
	}
	matches := 0
	for id, row := range p.rows {
		if filter != "all" && filter != string(row.Status) {
			continue
		}
		if query != "" && !strings.Contains(pathKey(row.Path), query) {
			continue
		}
		if matches/comparisonPageSize == page {
			item := previewRow{comparisonRow: row, ID: id, CanSelect: row.Status == missing, Selected: p.selected[id]}
			if row.Kind == "folder" && (row.Status == missing || row.Status == matching) {
				counts := p.folders[row.Path]
				item.CanSelect = counts.total > 0
				item.Selected = counts.total > 0 && counts.selected == counts.total
				item.Partial = counts.selected > 0 && !item.Selected
			}
			result.Rows = append(result.Rows, item)
		}
		matches++
	}
	result.Pages = max(1, (matches+comparisonPageSize-1)/comparisonPageSize)
	if page >= result.Pages {
		return p.page(revision, filter, query, result.Pages-1)
	}
	return result
}
