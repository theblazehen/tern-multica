package list

import (
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// grp is one rendered group: what the data source returned for it.
type grp struct {
	Key    string
	Title  string
	Value  domain.TableGroupValue
	Issues []*domain.Issue // loaded rows, in order
	Total  int             // rows the group holds on the source (≥ len(Issues))
}

// More reports rows not loaded yet.
func (g *grp) More() int {
	if n := g.Total - len(g.Issues); n > 0 {
		return n
	}
	return 0
}

type rowKind int

const (
	rowGroup rowKind = iota
	rowIssue
	rowMore
)

// row is one line of the list: a group header, an issue or a "load more" line.
type row struct {
	kind  rowKind
	id    string // issue id, "g:<key>" or "more:<key>"
	group int    // index into the groups
	issue *domain.Issue
}

func groupRowID(key string) string { return "g:" + key }
func moreRowID(key string) string  { return "more:" + key }

// flatten lays groups out as rows. Headers are drawn only when there is real grouping; collapsed
// groups show their header alone; a group with unloaded rows ends with a "more" row.
func flatten(groups []grp, collapsed map[string]bool, headers bool) []row {
	var out []row
	for gi := range groups {
		g := &groups[gi]
		if headers {
			out = append(out, row{kind: rowGroup, id: groupRowID(g.Key), group: gi})
			if collapsed[g.Key] {
				continue
			}
		}
		for _, is := range g.Issues {
			out = append(out, row{kind: rowIssue, id: is.ID, group: gi, issue: is})
		}
		if g.More() > 0 {
			out = append(out, row{kind: rowMore, id: moreRowID(g.Key), group: gi})
		}
	}
	return out
}

// indexOf finds a row id (-1 when absent).
func indexOf(rows []row, id string) int {
	for i, r := range rows {
		if r.id == id {
			return i
		}
	}
	return -1
}

// cursorIndex resolves the cursor id to an index, falling back to the nearest row of the same
// group (the issue moved away, e.g. after a status change) and then to 0.
func cursorIndex(rows []row, id string, lastIdx int) int {
	if i := indexOf(rows, id); i >= 0 {
		return i
	}
	for i, r := range rows { // Open(NW-42) before the rows existed (--issue on start): match the identifier
		if r.kind == rowIssue && r.issue.Identifier == id {
			return i
		}
	}
	if len(rows) == 0 {
		return 0
	}
	if lastIdx >= len(rows) {
		lastIdx = len(rows) - 1
	}
	if lastIdx < 0 {
		lastIdx = 0
	}
	return lastIdx
}

// rangeIDs returns the issue ids between two row ids inclusive (in row order), for shift-J/K
// range selection from the anchor.
func rangeIDs(rows []row, from, to string) []string {
	a, b := indexOf(rows, from), indexOf(rows, to)
	if a < 0 || b < 0 {
		return nil
	}
	if a > b {
		a, b = b, a
	}
	var out []string
	for _, r := range rows[a : b+1] {
		if r.kind == rowIssue {
			out = append(out, r.id)
		}
	}
	return out
}

// issueIDs lists every loaded issue id in row order (ctrl-a).
func issueIDs(rows []row) []string {
	var out []string
	for _, r := range rows {
		if r.kind == rowIssue {
			out = append(out, r.id)
		}
	}
	return out
}

// manualNeighbours computes the move anchors for issue id one step (delta ±1) inside its group's
// loaded order, as the web's drag-utils.ts does: prev is the issue that will precede it (the move
// request's before_id), next the one that will follow (after_id); nil = list edge. ok=false at the
// group's edge.
func manualNeighbours(issues []*domain.Issue, id string, delta int) (prev, next *string, ok bool) {
	i := -1
	for k, is := range issues {
		if is.ID == id {
			i = k
		}
	}
	if i < 0 {
		return nil, nil, false
	}
	j := i + delta
	if j < 0 || j >= len(issues) {
		return nil, nil, false
	}
	// order without the moved issue, then insert at j
	rest := make([]*domain.Issue, 0, len(issues)-1)
	for k, is := range issues {
		if k != i {
			rest = append(rest, is)
		}
	}
	if j > 0 {
		prev = &rest[j-1].ID
	}
	if j < len(rest) {
		next = &rest[j].ID
	}
	return prev, next, true
}

// csvEscape quotes one CSV field like the web export (table-view-model.ts escapeCsvCell): text
// starting with = + - @ tab or CR gets an apostrophe so spreadsheets keep it as data.
func csvEscape(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		s = "'" + s
	}
	if strings.ContainsAny(s, ",\"\n\r") {
		return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
	}
	return s
}
