package detail

// Pure logic the panel replicates from the web UI (no rendering, no I/O): status options per workflow,
// the run-confirm gate, typed dates, stage options, custom property encode/decode, the activity
// timeline (threads + coalescing) and mention insertion. Every function here is unit-tested.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// ---- status options (V/issues/utils/status-options.ts, K/issue-workflows/queries.ts) ----

// workflowFor returns the workflow whose statuses an issue in project may take (issueStatusWorkflow /
// resolveProjectWorkflow): the project's named workflow, else the default; outside a project the default.
// ok=false when no workflows are known.
func workflowFor(wfs []domain.Workflow, project *domain.Project) (domain.Workflow, bool) {
	if project != nil && project.WorkflowID != nil && *project.WorkflowID != "" {
		for _, w := range wfs {
			if w.ID == *project.WorkflowID {
				return w, true
			}
		}
	}
	for _, w := range wfs {
		if w.IsDefault {
			return w, true
		}
	}
	return domain.Workflow{}, false
}

// stepHandsOff reports whether entering status key under wf reassigns the issue.
func stepHandsOff(wf domain.Workflow, key string) bool {
	for _, s := range wf.Steps {
		if s.StatusKey == key {
			return s.Handler.Type != "" && s.Handler.Type != "none"
		}
	}
	return false
}

// projectMoveMayHandOff: moving an issue on status into a project using wf may hand it off when the status
// it keeps hands off (a default workflow, or one listing the status), or else when any step does.
func projectMoveMayHandOff(wf domain.Workflow, status string) bool {
	listed := slices.ContainsFunc(wf.Steps, func(s domain.WorkflowStep) bool { return s.StatusKey == status })
	if wf.IsDefault || listed {
		return stepHandsOff(wf, status)
	}
	return slices.ContainsFunc(wf.Steps, func(s domain.WorkflowStep) bool { return s.Handler.Type != "" && s.Handler.Type != "none" })
}

// statusOptions are the status keys an issue may move to: its workflow's steps in workflow order, else the
// full non-archived catalog in board order. The current status is always included (an issue may sit in a
// status its workflow no longer lists).
func statusOptions(q *query.Context, wfs []domain.Workflow, project *domain.Project, current string) []string {
	var out []string
	if w, ok := workflowFor(wfs, project); ok && len(w.Steps) > 0 {
		for _, s := range w.Steps {
			if !slices.Contains(out, s.StatusKey) {
				out = append(out, s.StatusKey)
			}
		}
	} else {
		archived := map[string]bool{}
		for _, s := range q.Statuses {
			if !s.ArchivedAt.IsZero() {
				archived[s.Key] = true
			}
		}
		for _, k := range q.StatusOrder() {
			if !archived[k] {
				out = append(out, k)
			}
		}
	}
	if current != "" && !slices.Contains(out, current) {
		out = append([]string{current}, out...)
	}
	return out
}

// statusCategory resolves a status key to the 4-value category (unstarted/started/done/closed); "" unknown.
func statusCategory(q *query.Context, key string) string {
	for _, s := range q.Statuses {
		if s.Key == key {
			switch s.Category {
			case "completed":
				return "done"
			case "canceled", "cancelled":
				return "closed"
			}
			return s.Category
		}
	}
	switch key {
	case "backlog", "todo":
		return "unstarted"
	case "in_progress", "in_review", "blocked":
		return "started"
	case "done":
		return "done"
	case "cancelled":
		return "closed"
	}
	return ""
}

// ---- run-confirm gate (V/issues/actions/run-confirm-gate.ts runConfirmIntent) ----

// change is the subset of an issue write the gate looks at.
type change struct {
	AssigneeType, AssigneeID string // set when the write assigns
	Status                   string // set when the write changes status
}

// runConfirm returns "assign", "promote" or "" (no confirm): assigning an agent/squad outside backlog, or
// moving an agent/squad-owned issue out of backlog (or out of an unknown status) to a non-terminal status.
// Unknown categories fail toward confirming, like the web.
func runConfirm(q *query.Context, is *domain.Issue, ch change) string {
	parked := is.Status == "backlog"
	if (ch.AssigneeType == domain.ActorAgent || ch.AssigneeType == domain.ActorSquad) && ch.AssigneeID != "" && !parked {
		return "assign"
	}
	ownerType, ownerID := is.Assignee()
	cur := ""
	if is.StatusCategory != "" {
		cur = string(is.StatusCategory)
	} else {
		cur = statusCategory(q, is.Status)
	}
	if ch.Status != "" && ch.Status != is.Status && (parked || cur == "") &&
		(ownerType == domain.ActorAgent || ownerType == domain.ActorSquad) && ownerID != "" {
		target := statusCategory(q, ch.Status)
		if ch.Status != "backlog" && target != "done" && target != "closed" {
			return "promote"
		}
	}
	return ""
}

// ---- dates ----

var errDate = errors.New("use YYYY-MM-DD, today, tomorrow, +3d, +2w or a weekday (mon…sun); empty clears")

// parseDate reads a typed date relative to today: "" clears (ok, value ""), YYYY-MM-DD, today, tomorrow,
// yesterday, +Nd/+Nw/-Nd, or a weekday name (the next one, today excluded). Returns YYYY-MM-DD.
func parseDate(s string, today time.Time) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	f := func(t time.Time) string { return t.Format("2006-01-02") }
	switch s {
	case "":
		return "", nil
	case "today":
		return f(day), nil
	case "tomorrow":
		return f(day.AddDate(0, 0, 1)), nil
	case "yesterday":
		return f(day.AddDate(0, 0, -1)), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return f(t), nil
	}
	if len(s) >= 3 && (s[0] == '+' || s[0] == '-') {
		unit := s[len(s)-1]
		n, err := strconv.Atoi(s[1 : len(s)-1])
		if err == nil && (unit == 'd' || unit == 'w') {
			if unit == 'w' {
				n *= 7
			}
			if s[0] == '-' {
				n = -n
			}
			return f(day.AddDate(0, 0, n)), nil
		}
	}
	for wd := time.Sunday; wd <= time.Saturday; wd++ {
		name := strings.ToLower(wd.String())
		if len(s) >= 3 && strings.HasPrefix(name, s) {
			d := (int(wd) - int(day.Weekday()) + 7) % 7
			if d == 0 {
				d = 7
			}
			return f(day.AddDate(0, 0, d)), nil
		}
	}
	return "", errDate
}

// ---- stage (V/issues/components/pickers/stage-picker.tsx) ----

// stageOptions are 1..max+1 where max is the highest stage among the siblings (1 when none has one).
func stageOptions(siblings []domain.Issue) []int {
	max := 0
	for _, s := range siblings {
		if s.Stage != nil && *s.Stage > max {
			max = *s.Stage
		}
	}
	out := make([]int, 0, max+1)
	for i := 1; i <= max+1; i++ {
		out = append(out, i)
	}
	return out
}

// stageGroup is one block of sub-issues sharing a stage (Stage 0 = no stage, listed last).
type stageGroup struct {
	Stage       int
	Issues      []domain.Issue
	Done, Total int
}

// groupChildren groups sub-issues by stage (ascending, no-stage last) and counts done-category issues.
func groupChildren(q *query.Context, children []domain.Issue) (groups []stageGroup, done, total int) {
	by := map[int]*stageGroup{}
	var keys []int
	for _, ch := range children {
		st := 0
		if ch.Stage != nil {
			st = *ch.Stage
		}
		g := by[st]
		if g == nil {
			g = &stageGroup{Stage: st}
			by[st] = g
			keys = append(keys, st)
		}
		g.Issues = append(g.Issues, ch)
		g.Total++
		total++
		if statusCategory(q, ch.Status) == "done" || ch.Category() == domain.CategoryDone {
			g.Done++
			done++
		}
	}
	slices.SortFunc(keys, func(a, b int) int {
		switch {
		case a == b:
			return 0
		case a == 0:
			return 1
		case b == 0:
			return -1
		}
		return a - b
	})
	for _, k := range keys {
		g := by[k]
		slices.SortStableFunc(g.Issues, func(a, b domain.Issue) int {
			if r := q.StatusRank(a.Status) - q.StatusRank(b.Status); r != 0 {
				return r
			}
			return a.Number - b.Number
		})
		groups = append(groups, *g)
	}
	return groups, done, total
}

// ---- custom properties (K/types/property.ts) ----

// propKnown reports whether the panel has an editor for a property type.
func propKnown(typ string) bool {
	switch typ {
	case domain.PropText, domain.PropNumber, domain.PropSelect, domain.PropMultiSelect, domain.PropDate,
		domain.PropCheckbox, domain.PropURL, domain.PropActor, domain.PropMultiActor, domain.PropMultiText, domain.PropMultiURL:
		return true
	}
	return false
}

// propDisplay renders a stored property value for reading; actor values are "member:<id>"/"agent:<id>".
func propDisplay(q *query.Context, def *domain.PropertyDef, raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return "—"
	}
	actor := func(v string) string {
		typ, id, ok := strings.Cut(v, ":")
		if ok {
			if n := q.ActorName(typ, id); n != "" {
				return n
			}
		}
		return v
	}
	option := func(id string) string {
		if o, ok := def.Option(id); ok {
			return o.Name
		}
		return id
	}
	switch def.Type {
	case domain.PropCheckbox:
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			if b {
				return "Yes"
			}
			return "No"
		}
	case domain.PropNumber:
		var f float64
		if json.Unmarshal(raw, &f) == nil {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
	case domain.PropSelect, domain.PropActor, domain.PropText, domain.PropURL, domain.PropDate:
		var s string
		if json.Unmarshal(raw, &s) == nil {
			switch def.Type {
			case domain.PropSelect:
				return option(s)
			case domain.PropActor:
				return actor(s)
			}
			return s
		}
	case domain.PropMultiSelect, domain.PropMultiActor, domain.PropMultiText, domain.PropMultiURL:
		var l []string
		if json.Unmarshal(raw, &l) == nil {
			if len(l) == 0 {
				return "—"
			}
			out := make([]string, len(l))
			for i, v := range l {
				switch def.Type {
				case domain.PropMultiSelect:
					out[i] = option(v)
				case domain.PropMultiActor:
					out[i] = actor(v)
				default:
					out[i] = v
				}
			}
			return strings.Join(out, ", ")
		}
	}
	return string(raw) // unknown kind or shape: shown verbatim, never rewritten
}

// propStrings decodes a stored value as a string list (multi kinds) or a one-element list (single kinds).
func propStrings(raw json.RawMessage) []string {
	var l []string
	if json.Unmarshal(raw, &l) == nil {
		return l
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []string{s}
	}
	return nil
}

// propParse converts typed text into the value SetIssueProperty takes for text-entry kinds; nil clears.
// Multi text/url take one value per line.
func propParse(typ, text string, today time.Time) (any, error) {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil, nil
	}
	switch typ {
	case domain.PropText:
		return t, nil
	case domain.PropNumber:
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, fmt.Errorf("not a number: %q", t)
		}
		return f, nil
	case domain.PropURL:
		if !validURL(t) {
			return nil, fmt.Errorf("not a URL (http/https): %q", t)
		}
		return t, nil
	case domain.PropDate:
		d, err := parseDate(t, today)
		if err != nil {
			return nil, err
		}
		return d, nil
	case domain.PropMultiText, domain.PropMultiURL:
		var out []string
		for _, l := range strings.Split(t, "\n") {
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			if typ == domain.PropMultiURL && !validURL(l) {
				return nil, fmt.Errorf("not a URL (http/https): %q", l)
			}
			out = append(out, l)
		}
		return out, nil
	}
	return nil, fmt.Errorf("property type %q has no text editor", typ)
}

func validURL(s string) bool {
	return (strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")) && len(s) > len("https://") && !strings.ContainsAny(s, " \t\n")
}

// ---- markdown the web way ----

var (
	summaryRe = regexp.MustCompile(`(?i)<summary>(.*?)</summary>`)
	detailsRe = regexp.MustCompile(`(?i)</?details(\s[^>]*)?>`)
	brRe      = regexp.MustCompile(`(?i)<br\s*/?>`)
)

// webMarkdown prepares stored markdown for Tern's renderer the way the web shows it: <details>/<summary>
// wrappers (Kaneo imports use them) fall away with the summary kept as its own paragraph, and <br> is a
// hard line break. Fenced code is left alone.
func webMarkdown(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	lines := strings.Split(s, "\n")
	fence := ""
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		l = summaryRe.ReplaceAllString(l, "$1\n")
		l = detailsRe.ReplaceAllString(l, "")
		lines[i] = brRe.ReplaceAllString(l, "  \n")
	}
	return strings.Join(lines, "\n")
}

// ago is a relative time the web's way: "8d ago", "just now".
func ago(t, now time.Time) string {
	s := kitAgo(t, now)
	if s == "just now" || s == "—" {
		return s
	}
	return s + " ago"
}

// ---- timeline (V/issues/components/issue-detail.tsx 1940-2020, K/issues/timeline-sort.ts) ----

// thread is a root comment with its replies (oldest first).
type thread struct {
	Root    domain.Comment
	Replies []domain.Comment
}

// tlRow is one row of the activity timeline: a (possibly coalesced) activity or a comment thread.
type tlRow struct {
	Activity *domain.TimelineEntry
	Count    int // coalesced count (1 = single)
	Thread   *thread
	At       time.Time
	ID       string
}

var (
	noTimeLimit   = map[string]bool{"task_completed": true, "task_failed": true, "wakeup_checkin": true}
	neverCoalesce = map[string]bool{"squad_leader_evaluated": true, "squad_handoff": true, "wakeup_created": true,
		"wakeup_triggered": true, "wakeup_timed_out": true, "wakeup_paused": true, "duplicate_marked": true,
		"duplicate_unmarked": true, "duplicate_added": true, "duplicate_removed": true}
)

const coalesceWindow = 2 * time.Minute

// buildThreads groups comments into threads: every comment hangs off its top-most ancestor (the web stores
// replies against the root; deeper chains are followed defensively). Orphans whose parent is missing become
// roots. Threads are ordered by root created_at, then id.
func buildThreads(comments []domain.Comment) []thread {
	byID := make(map[string]*domain.Comment, len(comments))
	for i := range comments {
		byID[comments[i].ID] = &comments[i]
	}
	rootOf := func(c *domain.Comment) string {
		seen := map[string]bool{}
		for c.ParentID != nil && *c.ParentID != "" && !seen[c.ID] {
			seen[c.ID] = true
			p := byID[*c.ParentID]
			if p == nil {
				break
			}
			c = p
		}
		return c.ID
	}
	idx := map[string]int{}
	var out []thread
	sorted := slices.Clone(comments)
	slices.SortStableFunc(sorted, cmpComment)
	for _, c := range sorted {
		if r := rootOf(&c); r == c.ID {
			idx[c.ID] = len(out)
			out = append(out, thread{Root: c})
		}
	}
	for _, c := range sorted {
		r := rootOf(&c)
		if r == c.ID {
			continue
		}
		if i, ok := idx[r]; ok {
			out[i].Replies = append(out[i].Replies, c)
		}
	}
	return out
}

func cmpComment(a, b domain.Comment) int {
	if c := a.CreatedAt.Compare(b.CreatedAt.Time); c != 0 {
		return c
	}
	return strings.Compare(a.ID, b.ID)
}

// commentsFromTimeline converts the timeline's comment entries (used until the comments list loads).
func commentsFromTimeline(tl []domain.TimelineEntry) []domain.Comment {
	var out []domain.Comment
	for _, e := range tl {
		if e.Type != "comment" {
			continue
		}
		c := domain.Comment{ID: e.ID, AuthorType: e.ActorType, AuthorID: e.ActorID, ParentID: e.ParentID,
			CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt, Revision: e.Revision, ResolvedAt: e.ResolvedAt,
			SourceTaskID: e.SourceTaskID, DeletedAt: e.DeletedAt, Reactions: e.Reactions, Attachments: e.Attachments}
		if e.Content != nil {
			c.Content = *e.Content
		}
		if e.CommentType != nil {
			c.Type = *e.CommentType
		}
		out = append(out, c)
	}
	return out
}

// buildTimeline merges activities (from the timeline) with comment threads (from the comments list, which
// the store edits optimistically), oldest first by created_at then id, and coalesces consecutive activities
// with the same action and actor (within 2 minutes; some actions without limit; some never).
func buildTimeline(tl []domain.TimelineEntry, comments []domain.Comment) []tlRow {
	var rows []tlRow
	for i := range tl {
		if tl[i].Type == "activity" {
			e := tl[i]
			rows = append(rows, tlRow{Activity: &e, Count: 1, At: e.CreatedAt.Time, ID: e.ID})
		}
	}
	for _, th := range buildThreads(comments) {
		t := th
		rows = append(rows, tlRow{Thread: &t, At: t.Root.CreatedAt.Time, ID: t.Root.ID})
	}
	slices.SortStableFunc(rows, func(a, b tlRow) int {
		if c := a.At.Compare(b.At); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	out := rows[:0:0]
	for _, r := range rows {
		if r.Activity != nil && len(out) > 0 {
			prev := &out[len(out)-1]
			act := deref(r.Activity.Action)
			if prev.Activity != nil && !neverCoalesce[act] && deref(prev.Activity.Action) == act &&
				prev.Activity.ActorType == r.Activity.ActorType && prev.Activity.ActorID == r.Activity.ActorID &&
				(noTimeLimit[act] || absDur(r.At.Sub(prev.At)) <= coalesceWindow) {
				r.Count = prev.Count + 1 // the newest entry stands for the run, like the web
				*prev = r
				continue
			}
		}
		out = append(out, r)
	}
	return out
}

// timelineMemo caches buildTimeline while its inputs are unchanged: the store hands out the same
// cached slices until a change replaces them, so equal first elements and lengths mean equal input.
type timelineMemo struct {
	tl   *domain.TimelineEntry
	ntl  int
	cs   *domain.Comment
	ncs  int // len(stored)
	nc   int // len(comments): timeline-derived comments vs an empty stored list
	rows []tlRow
	ok   bool
}

// build returns buildTimeline(tl, comments); stored is the store's comment list (nil while it
// loads and comments come from the timeline), the memo key together with tl.
func (m *timelineMemo) build(tl []domain.TimelineEntry, stored, comments []domain.Comment) []tlRow {
	var tp *domain.TimelineEntry
	if len(tl) > 0 {
		tp = &tl[0]
	}
	var cp *domain.Comment
	if len(stored) > 0 {
		cp = &stored[0]
	}
	if m.ok && m.tl == tp && m.ntl == len(tl) && m.cs == cp && m.ncs == len(stored) && m.nc == len(comments) {
		return m.rows
	}
	rows := buildTimeline(tl, comments)
	*m = timelineMemo{tl: tp, ntl: len(tl), cs: cp, ncs: len(stored), nc: len(comments), rows: rows, ok: true}
	return rows
}

func absDur(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// activityText is the English sentence for an activity (V/issues/components/activity-text.ts with
// packages/views/locales/en/issues.json). Unknown actions fall back to the action key, as the web does.
func activityText(q *query.Context, e *domain.TimelineEntry, count int) string {
	var d map[string]any
	_ = json.Unmarshal(e.Details, &d)
	str := func(k string) string {
		if v, ok := d[k].(string); ok {
			return v
		}
		return ""
	}
	or := func(s, def string) string {
		if s == "" {
			return def
		}
		return s
	}
	status := func(k string) string {
		if k == "" {
			return "?"
		}
		return q.StatusName(k)
	}
	prio := func(p string) string {
		switch p {
		case "", "none":
			return "No priority"
		case "?":
			return "?"
		}
		return strings.ToUpper(p[:1]) + p[1:]
	}
	date := func(s string) string {
		if t, err := domain.ParseTime(s); err == nil && !t.IsZero() {
			return t.Format("Jan 2")
		}
		return s
	}
	times := func(one, many string) string {
		if count <= 1 {
			return one
		}
		return fmt.Sprintf(many, count)
	}
	switch deref(e.Action) {
	case "created":
		return "created this issue"
	case "status_changed":
		if str("source") == "pr_automation" {
			return fmt.Sprintf("changed status from %s to %s after every linked PR merged (%s)", status(str("from")), status(str("to")), str("pull_requests"))
		}
		return fmt.Sprintf("changed status from %s to %s", status(str("from")), status(str("to")))
	case "pr_auto_complete_changed":
		if v, _ := d["disabled"].(bool); v {
			return "set this issue to keep its status when PRs merge"
		}
		return "set this issue to change status when PRs merge again"
	case "priority_changed":
		return fmt.Sprintf("changed priority from %s to %s", prio(or(str("from"), "?")), prio(or(str("to"), "?")))
	case "assignee_changed":
		if str("to_type") == e.ActorType && str("to_id") == e.ActorID && e.ActorID != "" {
			return "self-assigned this issue"
		}
		if str("to_id") != "" && str("to_type") != "" {
			if n := q.ActorName(str("to_type"), str("to_id")); n != "" {
				return "assigned to " + n
			}
		}
		if str("from_id") != "" && str("to_id") == "" {
			return "removed assignee"
		}
		return "changed assignee"
	case "start_date_changed":
		if str("to") == "" {
			return "removed start date"
		}
		return "set start date to " + date(str("to"))
	case "due_date_changed":
		if str("to") == "" {
			return "removed due date"
		}
		return "set due date to " + date(str("to"))
	case "title_changed":
		return fmt.Sprintf("renamed this issue from %q to %q", or(str("from"), "?"), or(str("to"), "?"))
	case "description_updated":
		return "updated the description"
	case "duplicate_marked":
		return "marked this issue as a duplicate of " + or(str("original_identifier"), "?")
	case "duplicate_unmarked":
		id := or(str("original_identifier"), "?")
		if str("reason") == "original_deleted" {
			return "removed the duplicate mark (" + id + " was deleted)"
		}
		if str("to") != "" {
			return "unmarked this issue as a duplicate of " + id + " and moved it to " + status(str("to"))
		}
		return "unmarked this issue as a duplicate of " + id
	case "duplicate_added":
		return "marked " + or(str("duplicate_identifier"), "?") + " as a duplicate of this issue"
	case "duplicate_removed":
		return "unmarked " + or(str("duplicate_identifier"), "?") + " as a duplicate of this issue"
	case "task_completed":
		return times("completed a run", "completed a run (%d times)")
	case "task_failed":
		return times("run failed", "run failed (%d times)")
	case "squad_leader_evaluated":
		reason := strings.TrimSpace(str("reason"))
		switch str("outcome") {
		case "action":
			if reason != "" {
				return "evaluated and took action: " + reason
			}
			return "evaluated and took action"
		case "no_action":
			if reason != "" {
				return "evaluated: no action needed (" + reason + ")"
			}
			return "evaluated: no action needed"
		case "failed":
			if reason != "" {
				return "evaluation failed: " + reason
			}
			return "evaluation failed"
		}
		return "evaluated the squad trigger"
	case "squad_handoff":
		name := or(q.ActorName(str("to_type"), str("to_id")), "?")
		switch str("kind") {
		case "human":
			return "asked " + name + " to decide"
		case "leader":
			return "handed back to " + name
		}
		return "handed off to " + name
	case "environment_controlled":
		name := or(or(str("label"), str("name")), "?")
		switch str("action") {
		case "stop":
			return "stopped the environment " + name
		case "restart":
			return "restarted the environment " + name
		}
		return "started the environment " + name
	}
	return deref(e.Action)
}

// ---- markdown → one line ----

var (
	mdImage = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	mdLink  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdHead  = regexp.MustCompile(`(?m)^\s{0,3}(#{1,6}|>)\s+`)
	mdEmph  = regexp.MustCompile("\\*\\*|__|`")
)

// plainText flattens markdown for one-line summaries: images and links (mentions included) keep only
// their label; heading/quote markers, bold and code ticks drop; whitespace collapses.
func plainText(md string) string {
	s := mdImage.ReplaceAllString(md, "$1")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdHead.ReplaceAllString(s, "")
	s = mdEmph.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

// ---- mentions (server/internal/util/mention.go) ----

// mentionLink is the markdown the server parses: [@Name](mention://agent|member|squad/<id>).
func mentionLink(name, typ, id string) string {
	name = strings.NewReplacer("[", "(", "]", ")").Replace(name)
	return "[@" + name + "](mention://" + typ + "/" + id + ")"
}

// mentionQuery reports the text typed after an '@' that starts a mention at or before the caret: the '@'
// must begin the text or follow whitespace, and the query may not contain whitespace.
func mentionQuery(text []rune, cur int) (start int, q string, ok bool) {
	for i := cur - 1; i >= 0; i-- {
		r := text[i]
		if r == '@' {
			if i == 0 || text[i-1] == ' ' || text[i-1] == '\n' || text[i-1] == '\t' || text[i-1] == '(' {
				return i, string(text[i+1 : cur]), true
			}
			return 0, "", false
		}
		if r == ' ' || r == '\n' || r == '\t' {
			return 0, "", false
		}
	}
	return 0, "", false
}

// insertMention replaces text[start:cur] (the '@query') with the mention link plus a trailing space and
// returns the new text and caret.
func insertMention(text []rune, start, cur int, link string) ([]rune, int) {
	ins := []rune(link + " ")
	out := make([]rune, 0, len(text)-(cur-start)+len(ins))
	out = append(out, text[:start]...)
	out = append(out, ins...)
	out = append(out, text[cur:]...)
	return out, start + len(ins)
}

// ---- runs ----

// runCost sums a task's usage cost in USD (cost_usd_ticks are 1e-10 USD); ok=false when unreported.
func runCost(t *domain.Task) (float64, bool) {
	var ticks int64
	ok := false
	for _, u := range t.Usage {
		if u.CostUSDTicks != nil {
			ticks += *u.CostUSDTicks
			ok = true
		}
	}
	return float64(ticks) / 1e10, ok
}

// runTokens sums a task's input+output tokens.
func runTokens(t *domain.Task) int64 {
	var n int64
	for _, u := range t.Usage {
		n += u.InputTokens + u.OutputTokens
	}
	return n
}

// humanCount formats 1234567 as 1.2M, 12345 as 12.3k.
func humanCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	case n >= 10_000:
		return strconv.FormatFloat(float64(n)/1e3, 'f', 1, 64) + "k"
	}
	return strconv.FormatInt(n, 10)
}

// humanBytes formats a size.
func humanBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n >= 1<<10:
		return strconv.FormatFloat(float64(n)/(1<<10), 'f', 1, 64) + " KB"
	}
	return strconv.FormatInt(n, 10) + " B"
}
