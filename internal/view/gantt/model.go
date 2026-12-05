package gantt

import (
	"cmp"
	"slices"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Zoom is the time unit of one step on the axis (web: day | week | month, default week).
type Zoom string

const (
	ZoomDay   Zoom = "day"
	ZoomWeek  Zoom = "week"
	ZoomMonth Zoom = "month"
)

var zooms = []Zoom{ZoomDay, ZoomWeek, ZoomMonth}

func (z Zoom) step(d int) Zoom {
	i := slices.Index(zooms, z)
	return zooms[max(0, min(len(zooms)-1, i+d))]
}

const day = 24 * time.Hour

// Day truncates to the UTC calendar day (dates are date-only on the wire).
func Day(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC) }

// UnitStart is the start of the zoom unit containing t: the day, the Monday of the week, the 1st.
func UnitStart(t time.Time, z Zoom) time.Time {
	t = Day(t)
	switch z {
	case ZoomWeek:
		wd := (int(t.Weekday()) + 6) % 7 // Monday = 0
		return t.AddDate(0, 0, -wd)
	case ZoomMonth:
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return t
}

// AddUnits moves a unit start by n units.
func AddUnits(t time.Time, z Zoom, n int) time.Time {
	switch z {
	case ZoomWeek:
		return t.AddDate(0, 0, 7*n)
	case ZoomMonth:
		return t.AddDate(0, n, 0)
	}
	return t.AddDate(0, 0, n)
}

// Window is the visible time range [From, To) of N units.
type Window struct {
	From, To time.Time
	Zoom     Zoom
	N        int
}

// NewWindow places today a quarter in from the start ("opens at today"), shifted by pan units.
func NewWindow(today time.Time, z Zoom, n, pan int) Window {
	n = max(n, 2)
	from := AddUnits(UnitStart(today, z), z, -n/4+pan)
	return Window{From: from, To: AddUnits(from, z, n), Zoom: z, N: n}
}

// Frac is the position of t in the window, 0..1 (unclamped).
func (w Window) Frac(t time.Time) float64 {
	return float64(t.Sub(w.From)) / float64(w.To.Sub(w.From))
}

// Unit returns the start of unit i.
func (w Window) Unit(i int) time.Time { return AddUnits(w.From, w.Zoom, i) }

// Row is one scheduled issue.
type Row struct {
	Issue    *domain.Issue
	From, To time.Time // inclusive first day, exclusive end day (To = last day + 1)
	Single   bool      // only one of start/due: a milestone diamond
	Inverted bool      // start after due (normalised, flagged)
	Child    bool      // drawn under its parent's group header
}

// Group is a parent group (nil Parent = issues without a parent in the set).
type Group struct {
	Parent *domain.Issue
	Title  string
	Rows   []Row
}

// Scheduled reports whether an issue can be placed (start or due date).
func Scheduled(is *domain.Issue) bool { return !is.StartDate.IsZero() || !is.DueDate.IsZero() }

// RowOf normalises an issue's dates (gantt-view.tsx ScheduledRow): inverted ranges are swapped and
// flagged; a single date spans that one day.
func RowOf(is *domain.Issue) Row {
	s, d := is.StartDate.Time, is.DueDate.Time
	r := Row{Issue: is}
	switch {
	case !s.IsZero() && !d.IsZero():
		a, b := Day(s), Day(d)
		if a.After(b) {
			a, b = b, a
			r.Inverted = true
		}
		r.From, r.To = a, b.Add(day)
	case !s.IsZero():
		r.From, r.To, r.Single = Day(s), Day(s).Add(day), true
	default:
		r.From, r.To, r.Single = Day(d), Day(d).Add(day), true
	}
	return r
}

// Completed is the web's "done or closed category" test.
func Completed(is *domain.Issue, q *query.Context) bool {
	switch q.Category(is) {
	case "done", "closed":
		return true
	}
	return false
}

// Build selects the project's scheduled issues (hiding completed ones unless asked), sorts them by
// start (nulls last, as the web's client sorts), then identifier, and groups them under their parent
// when byParent. It also returns how many completed rows are hidden.
func Build(issues []domain.Issue, projectID string, showCompleted, byParent bool, q *query.Context) (groups []Group, hidden int) {
	var rows []Row
	for i := range issues {
		is := &issues[i]
		if is.Project() != projectID || !Scheduled(is) {
			continue
		}
		if !showCompleted && Completed(is, q) {
			hidden++
			continue
		}
		rows = append(rows, RowOf(is))
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := a.From.Compare(b.From); c != 0 {
			return c
		}
		return cmp.Compare(a.Issue.Number, b.Issue.Number)
	})
	if !byParent {
		return []Group{{Rows: rows}}, hidden
	}
	all := map[string]*domain.Issue{}
	for i := range issues {
		all[issues[i].ID] = &issues[i]
	}
	heads := map[string]bool{}
	for _, r := range rows {
		if p := r.Issue.Parent(); p != "" {
			heads[p] = true
		}
	}
	byKey := map[string]*Group{}
	var order []string
	for _, r := range rows {
		key := r.Issue.Parent()
		if heads[r.Issue.ID] {
			key = r.Issue.ID // a scheduled parent leads its own group
		} else {
			r.Child = key != ""
		}
		g, ok := byKey[key]
		if !ok {
			g = &Group{}
			if key != "" {
				g.Title = key
				if p := all[key]; p != nil {
					g.Parent, g.Title = p, p.Identifier+"  "+p.Title
				}
			}
			byKey[key] = g
			order = append(order, key)
		}
		if key == r.Issue.ID {
			g.Rows = append([]Row{r}, g.Rows...)
		} else {
			g.Rows = append(g.Rows, r)
		}
	}
	for _, key := range order {
		if key != "" {
			groups = append(groups, *byKey[key])
		}
	}
	if g, ok := byKey[""]; ok {
		g.Title = "No parent"
		groups = append(groups, *g)
	}
	return groups, hidden
}

// Flat lists the rows of groups in display order.
func Flat(groups []Group) []Row {
	var out []Row
	for _, g := range groups {
		out = append(out, g.Rows...)
	}
	return out
}

// Covers reports whether a row overlaps [a, b).
func (r Row) Covers(a, b time.Time) bool { return r.From.Before(b) && r.To.After(a) }

// Tone is the bar colour by status category, as the web (STATUS_BAR_BG): unstarted muted, started
// warning, done info, closed muted.
func Tone(is *domain.Issue, q *query.Context) string {
	switch q.Category(is) {
	case "started":
		return "warning"
	case "done":
		return "info"
	}
	return "muted"
}

// FirstCurrent is the index of the first row that has not ended before today (the gantt opens there);
// 0 when every row is in the past.
func FirstCurrent(rows []Row, today time.Time) int {
	for i, r := range rows {
		if r.To.After(today) {
			return i
		}
	}
	return 0
}
