package inbox

import (
	"slices"
	"sort"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// Row is one issue in the inbox: Item is the notification the row renders as (the newest one matching
// the notification filters), Group is every notification of that issue, newest first.
type Row struct {
	Item  domain.InboxItem
	Group []domain.InboxItem
}

// groupKey is the web's grouping key: issue_id, else the item's own id (K/inbox/group.ts).
func groupKey(it *domain.InboxItem) string {
	if id := it.Issue(); id != "" {
		return id
	}
	return it.ID
}

// Key identifies the row (its issue, or the lone issue-less item).
func (r Row) Key() string { return groupKey(&r.Item) }

// Unread reports whether any notification of the issue is unread.
func (r Row) Unread() bool {
	for _, it := range r.Group {
		if !it.Read {
			return true
		}
	}
	return false
}

// UnreadCount counts the group's unread notifications.
func (r Row) UnreadCount() int {
	n := 0
	for _, it := range r.Group {
		if !it.Read {
			n++
		}
	}
	return n
}

// groupRows groups by issue in first-seen order, each group newest first (groupInboxRows).
func groupRows(items []domain.InboxItem) [][]domain.InboxItem {
	idx := map[string]int{}
	var out [][]domain.InboxItem
	for _, it := range items {
		k := groupKey(&it)
		if i, ok := idx[k]; ok {
			out[i] = append(out[i], it)
			continue
		}
		idx[k] = len(out)
		out = append(out, []domain.InboxItem{it})
	}
	for _, g := range out {
		sort.SliceStable(g, func(a, b int) bool { return g[a].CreatedAt.After(g[b].CreatedAt.Time) })
	}
	return out
}

// isSnoozed: snoozed until later than now (K/inbox/snooze.ts isInboxItemSnoozed).
func isSnoozed(it *domain.InboxItem, now time.Time) bool {
	return !it.SnoozedUntil.IsZero() && it.SnoozedUntil.After(now)
}

// rowTime is when the row sorts: when it arrived, or when it came back from a snooze, whichever is later.
func rowTime(it *domain.InboxItem, now time.Time) time.Time {
	if s := it.SnoozedUntil.Time; !s.IsZero() && !s.After(now) && s.After(it.CreatedAt.Time) {
		return s
	}
	return it.CreatedAt.Time
}

// Dimension names (K/inbox/filters.ts InboxListDimension).
const (
	DimType     = "type"
	DimActor    = "actor"
	DimStatus   = "status"
	DimPriority = "priority"
	DimProject  = "project"
	DimAssignee = "assignee"
	DimLabel    = "label"
	DimDue      = "dueDate"
)

// Dimensions in the web's menu order.
var Dimensions = []string{DimType, DimActor, DimStatus, DimPriority, DimProject, DimAssignee, DimLabel, DimDue}

// TypeGroups are the type filter's values (InboxTypeGroup), in menu order.
var TypeGroups = []string{"mention", "comment", "assign", "review", "change", "run", "system"}

// DueBuckets are the due-date filter's values.
var DueBuckets = []string{"overdue", "today", "this_week", "next_7_days", "none"}

// Received windows in whole local days.
var receivedDays = map[string]int{"today": 1, "last_7_days": 7, "last_30_days": 30}

// noneValue is the "unset" value for project/assignee (FILTER_NONE_VALUE).
const noneValue = "none"

// Filters is the inbox filter state: OR within a dimension, AND across them, a negated dimension
// excludes its values. Notification-less dimensions (issue fields) never match an issue-less item,
// "is not" included.
type Filters struct {
	Values     map[string][]string // dimension -> selected values
	Negated    map[string]bool
	Received   string // "", today, last_7_days, last_30_days
	UnreadOnly bool
}

// Active counts the active filters (chips).
func (f Filters) Active() int {
	n := 0
	for _, d := range Dimensions {
		if len(f.Values[d]) > 0 {
			n++
		}
	}
	if f.Received != "" {
		n++
	}
	if f.UnreadOnly {
		n++
	}
	return n
}

// Set replaces a dimension's values (copying the maps so snapshots stay immutable).
func (f Filters) Set(dim string, vals []string, negated bool) Filters {
	out := Filters{Values: map[string][]string{}, Negated: map[string]bool{}, Received: f.Received, UnreadOnly: f.UnreadOnly}
	for k, v := range f.Values {
		out.Values[k] = v
	}
	for k, v := range f.Negated {
		out.Negated[k] = v
	}
	if len(vals) == 0 {
		delete(out.Values, dim)
		delete(out.Negated, dim)
	} else {
		out.Values[dim] = slices.Clone(vals)
		out.Negated[dim] = negated
	}
	return out
}

// ActorKey is "member:<id>", "agent:<id>", "system", or "" with no attribution (inboxActorKey).
func ActorKey(it *domain.InboxItem) string {
	typ := ""
	if it.ActorType != nil {
		typ = *it.ActorType
	}
	switch {
	case typ == "":
		return ""
	case typ == "system":
		return "system"
	case it.ActorID != nil && *it.ActorID != "":
		return typ + ":" + *it.ActorID
	}
	return ""
}

// values is what a notification has in a dimension; nil+false when it has no issue to ask.
func values(it *domain.InboxItem, dim, today string) ([]string, bool) {
	switch dim {
	case DimType:
		return []string{domain.InboxTypeGroup(it.Type)}, true
	case DimActor:
		if k := ActorKey(it); k != "" {
			return []string{k}, true
		}
		return nil, true
	}
	if it.Issue() == "" {
		return nil, false
	}
	switch dim {
	case DimStatus:
		if it.IssueStatus == nil {
			return nil, false
		}
		return []string{*it.IssueStatus}, true
	case DimPriority:
		if it.IssuePriority == nil {
			return nil, false
		}
		return []string{*it.IssuePriority}, true
	case DimProject:
		if it.IssueProjectID != nil && *it.IssueProjectID != "" {
			return []string{*it.IssueProjectID}, true
		}
		return []string{noneValue}, true
	case DimAssignee:
		if it.IssueAssigneeType != nil && it.IssueAssigneeID != nil && *it.IssueAssigneeID != "" {
			return []string{*it.IssueAssigneeType + ":" + *it.IssueAssigneeID}, true
		}
		return []string{noneValue}, true
	case DimLabel:
		return it.IssueLabelIDs, true
	case DimDue:
		return dueBuckets(it.IssueDueDate, today), true
	}
	return nil, false
}

// dueBuckets reuses the issue engine's due-date semantics (weeks Monday..Sunday).
func dueBuckets(due domain.Time, today string) []string {
	is := domain.Issue{DueDate: due}
	var out []string
	for _, b := range DueBuckets {
		q := domain.TableQuery{Filters: domain.TableFilters{DueDates: []string{b}, Today: today}}
		if query.Match(&is, &q, &query.Context{}) {
			out = append(out, b)
		}
	}
	return out
}

func (f Filters) dimTest(it *domain.InboxItem, dim, today string) bool {
	sel := f.Values[dim]
	if len(sel) == 0 {
		return true
	}
	vals, ok := values(it, dim, today)
	if !ok {
		return false
	}
	hit := false
	for _, v := range vals {
		if slices.Contains(sel, v) {
			hit = true
			break
		}
	}
	return hit != f.Negated[dim]
}

var notificationDims = []string{DimType, DimActor}
var issueDims = []string{DimStatus, DimPriority, DimProject, DimAssignee, DimLabel, DimDue}

func receivedAfter(received string, now time.Time) time.Time {
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return start.AddDate(0, 0, -(receivedDays[received] - 1))
}

func (f Filters) notificationOK(it *domain.InboxItem, now time.Time, today string) bool {
	for _, d := range notificationDims {
		if !f.dimTest(it, d, today) {
			return false
		}
	}
	if f.Received != "" && it.CreatedAt.Before(receivedAfter(f.Received, now)) {
		return false
	}
	return true
}

func (f Filters) issueOK(it *domain.InboxItem, today string) bool {
	for _, d := range issueDims {
		if !f.dimTest(it, d, today) {
			return false
		}
	}
	return true
}

// Rows is filterInboxItems (K/inbox/filters.ts): one row per issue rendered as its newest notification
// matching the notification filters, issue filters on that row, unread on the rendered row (the open
// row, pinnedKey, survives the unread filter so opening it does not pull it out from under the reader),
// newest first by rowTime. Snoozed groups are left out.
func Rows(items []domain.InboxItem, f Filters, now time.Time, pinnedKey string) []Row {
	today := now.Format("2006-01-02")
	var out []Row
	for _, g := range groupRows(items) {
		if len(g) == 0 || isSnoozed(&g[0], now) {
			continue
		}
		idx := slices.IndexFunc(g, func(it domain.InboxItem) bool { return f.notificationOK(&it, now, today) })
		if idx < 0 || !f.issueOK(&g[idx], today) {
			continue
		}
		row := Row{Item: g[idx], Group: g}
		if f.UnreadOnly && row.Item.Read && row.Key() != pinnedKey {
			continue
		}
		out = append(out, row)
	}
	sort.SliceStable(out, func(a, b int) bool {
		return rowTime(&out[a].Item, now).After(rowTime(&out[b].Item, now))
	})
	return out
}

// Facets counts rows per value of a dimension, leaving that dimension's own filter out (the menu's
// counts), so the picker shows what choosing a value would yield.
func Facets(items []domain.InboxItem, f Filters, dim string, now time.Time) map[string]int {
	g := f.Set(dim, nil, false)
	today := now.Format("2006-01-02")
	out := map[string]int{}
	for _, r := range Rows(items, g, now, "") {
		vals, _ := values(&r.Item, dim, today)
		for _, v := range vals {
			out[v]++
		}
	}
	return out
}

// SnoozePreset is one snooze choice (K/inbox/snooze.ts).
type SnoozePreset struct {
	ID, Label string
	Until     time.Time
}

// SnoozeOptions are the presets for now in its own zone: hours are added as is; days keep the clock
// time in calendar days, except at night (22:00-06:00) when they land at 09:00.
func SnoozeOptions(now time.Time) []SnoozePreset {
	night := now.Hour() >= 22 || now.Hour() < 6
	day := func(n int) time.Time {
		t := now.AddDate(0, 0, n)
		if night {
			t = time.Date(t.Year(), t.Month(), t.Day(), 9, 0, 0, 0, t.Location())
		}
		return t
	}
	return []SnoozePreset{
		{"hours_1", "1 hour", now.Add(time.Hour)},
		{"hours_3", "3 hours", now.Add(3 * time.Hour)},
		{"days_1", "1 day", day(1)},
		{"days_3", "3 days", day(3)},
		{"weeks_1", "1 week", day(7)},
	}
}
