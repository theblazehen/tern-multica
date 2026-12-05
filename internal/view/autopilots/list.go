package autopilots

import (
	"slices"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Scopes, filters and sorts follow V/autopilots/components/autopilots-page.tsx:267-411 and
// K/autopilots/stores/view-store.ts (default sort last run, descending).

var scopes = []string{"all", "active", "paused"}

func inScope(a *domain.Autopilot, scope string) bool {
	if scope == "all" || scope == "" {
		return true
	}
	return a.Status == scope
}

// Filter dimensions. Values are "type:id" for actors (assignee, creator), the raw enum otherwise.
const (
	dimAssignee = "assignee"
	dimMode     = "mode"
	dimTrigger  = "trigger"
	dimCreator  = "creator"
)

var dims = []string{dimAssignee, dimMode, dimTrigger, dimCreator}

type filters map[string]map[string]bool

func (f filters) set(dim string, ids []string) {
	if len(ids) == 0 {
		delete(f, dim)
		return
	}
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	f[dim] = m
}

func (f filters) active() int {
	n := 0
	for _, m := range f {
		if len(m) > 0 {
			n++
		}
	}
	return n
}

func actorKey(typ, id string) string { return typ + ":" + id }

func (f filters) match(a *domain.Autopilot) bool {
	if m := f[dimAssignee]; len(m) > 0 && !m[actorKey(a.AssigneeType, a.AssigneeID)] {
		return false
	}
	if m := f[dimMode]; len(m) > 0 && !m[a.ExecutionMode] {
		return false
	}
	if m := f[dimTrigger]; len(m) > 0 && !slices.ContainsFunc(a.TriggerKinds, func(k string) bool { return m[k] }) {
		return false
	}
	if m := f[dimCreator]; len(m) > 0 && !m[actorKey(a.CreatedByType, a.CreatedByID)] {
		return false
	}
	return true
}

type sortField string

const (
	sortName    sortField = "name"
	sortNext    sortField = "next"
	sortLast    sortField = "last"
	sortCreated sortField = "created"
)

var sortFields = []sortField{sortLast, sortNext, sortName, sortCreated}

func (s sortField) label() string {
	return map[sortField]string{sortName: "Name", sortNext: "Next run", sortLast: "Last run", sortCreated: "Created"}[s]
}

// defaultDesc is the web's default direction per field.
func (s sortField) defaultDesc() bool { return s == sortLast || s == sortCreated }

// visible applies scope and filters, then sorts with the web's rules: next run puts missing values last
// regardless of direction; last run treats never-ran as oldest; ties break on the name.
func visible(all []domain.Autopilot, scope string, f filters, by sortField, desc bool) []domain.Autopilot {
	out := make([]domain.Autopilot, 0, len(all))
	for i := range all {
		if inScope(&all[i], scope) && f.match(&all[i]) {
			out = append(out, all[i])
		}
	}
	dir := 1
	if desc {
		dir = -1
	}
	name := func(a, b *domain.Autopilot) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	}
	slices.SortStableFunc(out, func(a, b domain.Autopilot) int {
		switch by {
		case sortName:
			return name(&a, &b) * dir
		case sortNext:
			az, bz := a.NextRunAt.IsZero(), b.NextRunAt.IsZero()
			switch {
			case az && bz:
				return name(&a, &b)
			case az:
				return 1
			case bz:
				return -1
			}
			return a.NextRunAt.Compare(b.NextRunAt.Time) * dir
		case sortCreated:
			return a.CreatedAt.Compare(b.CreatedAt.Time) * dir
		default:
			if c := a.LastRunAt.Compare(b.LastRunAt.Time) * dir; c != 0 {
				return c
			}
			return name(&a, &b)
		}
	})
	return out
}

// splitRuns separates skipped runs, which the web folds into one group under the others
// (autopilot-detail-page.tsx RunHistoryList). Order within each part is kept (newest first).
func splitRuns(runs []domain.AutopilotRun) (shown, skipped []domain.AutopilotRun) {
	for _, r := range runs {
		if r.Status == "skipped" {
			skipped = append(skipped, r)
		} else {
			shown = append(shown, r)
		}
	}
	return shown, skipped
}
