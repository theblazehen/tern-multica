package list

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store/query"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

// Batch actions are the web toolbar's (V/issues/components/batch-action-toolbar.tsx,
// batch-menu-items.tsx): status (statuses every selected workflow shares), priority, assignee
// (run-confirm, suppress_run), labels add/remove/clear, project, start/due date, parent, stage
// (sub-issues), custom properties set/unset, copy identifiers/links, delete (confirm) and CSV
// export. They apply to the selection, or to the cursor issue when nothing is selected, through
// POST /api/issues/batch-update (store.BatchUpdate) with a per-issue outcome toast.

type confirmOpt struct {
	key     string
	label   string
	variant ui.ButtonVariant
	run     func()
}

type confirmSheet struct {
	title string
	text  string
	opts  []confirmOpt
}

type copySheet struct {
	title string
	text  string
}

type actions struct {
	pick   *kit.Pick
	kind   string
	ids    []string
	prompt *kit.Line
	pKind  string
	pTitle string
	pHint  string
	pErr   string
	conf   *confirmSheet
	copy   *copySheet
	prop   string
	field  string // date field or label op
}

func (a *actions) active() bool {
	return a.pick.Open() || a.prompt != nil || a.conf != nil || a.copy != nil
}

func (a *actions) reset() { *a = actions{} }

// ---- pure helpers (tested) ----

// sharedStatuses returns the statuses every issue's workflow allows, in catalog order: an issue in
// a project uses the workflow listing that project, otherwise the default workflow; workflows
// without steps (or no workflows at all) allow the whole catalog.
func sharedStatuses(issues []*domain.Issue, workflows []domain.Workflow, order []string) []string {
	var def *domain.Workflow
	for i := range workflows {
		if workflows[i].IsDefault {
			def = &workflows[i]
		}
	}
	allowed := func(is *domain.Issue) map[string]bool {
		var wf *domain.Workflow
		if pid := is.Project(); pid != "" {
			for i := range workflows {
				if slices.Contains(workflows[i].ProjectIDs, pid) {
					wf = &workflows[i]
				}
			}
		}
		if wf == nil {
			wf = def
		}
		if wf == nil || len(wf.Steps) == 0 {
			return nil
		}
		m := map[string]bool{}
		for _, s := range wf.Steps {
			m[s.StatusKey] = true
		}
		return m
	}
	out := slices.Clone(order)
	for _, is := range issues {
		if m := allowed(is); m != nil {
			out = slices.DeleteFunc(out, func(k string) bool { return !m[k] })
		}
	}
	return out
}

// runConfirmMode is the web's runConfirmIntent (V/issues/actions/run-confirm-gate.ts) over a batch:
// "assign" when an agent/squad is assigned to an issue not on the backlog key; "promote" when an
// agent/squad-owned issue leaves backlog for a non-terminal status; "" when no run can start.
func runConfirmMode(issues []*domain.Issue, status, assigneeType string, qc *query.Context) string {
	for _, is := range issues {
		parked := is.Status == "backlog"
		if (assigneeType == domain.ActorAgent || assigneeType == domain.ActorSquad) && !parked {
			return "assign"
		}
		owner, _ := is.Assignee()
		if status != "" && status != is.Status && (parked || qc.Category(is) == "") && (owner == domain.ActorAgent || owner == domain.ActorSquad) {
			target := qc.Category(&domain.Issue{Status: status})
			if status != "backlog" && target != "done" && target != "closed" {
				return "promote"
			}
		}
	}
	return ""
}

// outcomeText summarises a batch result for the toast: counts per outcome and the first skip reason.
func outcomeText(what string, res domain.BatchUpdateResult, idents map[string]string) (string, string) {
	counts := map[string]int{}
	var firstSkip string
	for _, r := range res.Results {
		counts[r.Outcome]++
		if r.Outcome == "skipped" && firstSkip == "" {
			who := r.Identifier
			if who == "" {
				who = idents[r.IssueID]
			}
			msg := r.Message
			if msg == "" {
				msg = r.Code
			}
			firstSkip = strings.TrimSpace(who + ": " + msg)
		}
	}
	var parts []string
	for _, k := range []string{"updated", "unchanged", "skipped", "would_update"} {
		if n := counts[k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ReplaceAll(k, "_", " ")))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, fmt.Sprintf("%d updated", res.Updated))
	}
	text := what + ": " + strings.Join(parts, ", ")
	if firstSkip != "" {
		text += " (" + firstSkip + ")"
	}
	tone := "success"
	if counts["skipped"] > 0 {
		tone = "warning"
		if counts["updated"] == 0 {
			tone = "error"
		}
	}
	return text, tone
}

// parseDate accepts YYYY-MM-DD, today, tomorrow, +Nd / +Nw relative to now.
func parseDate(s string, now time.Time) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "today":
		return now.Format("2006-01-02"), nil
	case "tomorrow":
		return now.AddDate(0, 0, 1).Format("2006-01-02"), nil
	}
	if strings.HasPrefix(s, "+") && len(s) > 2 {
		n, err := strconv.Atoi(s[1 : len(s)-1])
		if err == nil && n >= 0 {
			switch s[len(s)-1] {
			case 'd':
				return now.AddDate(0, 0, n).Format("2006-01-02"), nil
			case 'w':
				return now.AddDate(0, 0, 7*n).Format("2006-01-02"), nil
			}
		}
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.Format("2006-01-02"), nil
	}
	return "", fmt.Errorf("use YYYY-MM-DD, today, tomorrow, +3d or +2w")
}

// ---- starting actions ----

// targets are the selected issues in row order, else the cursor issue.
func (v *View) targets() []*domain.Issue {
	var out []*domain.Issue
	if len(v.sel) > 0 {
		for _, r := range v.rows {
			if r.kind == rowIssue && v.sel[r.id] {
				out = append(out, r.issue)
			}
		}
		return out
	}
	if r, ok := v.cursorRow(); ok && r.kind == rowIssue {
		out = append(out, r.issue)
	}
	return out
}

func ids(issues []*domain.Issue) []string {
	out := make([]string, len(issues))
	for i, is := range issues {
		out[i] = is.ID
	}
	return out
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func (v *View) targetLabel(ts []*domain.Issue) string {
	if len(ts) == 1 {
		return ts[0].Identifier
	}
	return plural(len(ts), "issue")
}

func priorityItems() []kit.PickItem {
	var items []kit.PickItem
	for _, p := range domain.Priorities {
		glyph, tone := kit.PriorityMark(p)
		label := kit.Humanize(string(p))
		if p == domain.PriorityNone {
			label = "No priority"
		}
		items = append(items, kit.PickItem{ID: string(p), Label: label, Detail: glyph, Tone: tone})
	}
	return items
}

// assigneeItems: members, assignable agents (unarchived, with a runtime) and squads.
func assigneeItems(c *app.Ctx) []kit.PickItem {
	items := []kit.PickItem{{ID: "", Label: "No assignee"}}
	members, _ := c.Store.Members()
	agents, _ := c.Store.Agents()
	squads, _ := c.Store.Squads()
	me, _ := c.Store.Me()
	for _, m := range members {
		label := m.Name
		if m.UserID == me.ID {
			label += " (you)"
		}
		items = append(items, kit.PickItem{ID: domain.ActorMember + ":" + m.UserID, Label: label, Detail: "member"})
	}
	for _, a := range agents {
		if a.ArchivedAt.IsZero() && a.RuntimeID != "" {
			items = append(items, kit.PickItem{ID: domain.ActorAgent + ":" + a.ID, Label: a.Name, Detail: "agent"})
		}
	}
	for _, s := range squads {
		if s.ArchivedAt.IsZero() {
			items = append(items, kit.PickItem{ID: domain.ActorSquad + ":" + s.ID, Label: s.Name, Detail: "squad"})
		}
	}
	return items
}

// startAction opens the chooser (or confirm/prompt) for a batch action.
func (v *View) startAction(c *app.Ctx, kind string) {
	ts := v.targets()
	if len(ts) == 0 && kind != "export" {
		c.Toast("Select issues first (x), or move the cursor onto one.", "warning")
		return
	}
	a := &v.act
	a.reset()
	a.kind, a.ids = kind, ids(ts)
	qc := c.Store.QueryContext()
	label := v.targetLabel(ts)
	switch kind {
	case "status":
		workflows, _ := c.Store.Workflows()
		var items []kit.PickItem
		for _, k := range sharedStatuses(ts, workflows, qc.StatusOrder()) {
			items = append(items, kit.PickItem{ID: k, Label: qc.StatusName(k), Tone: filter.StatusTone(qc, k)})
		}
		cur := commonValue(ts, func(is *domain.Issue) string { return is.Status })
		a.pick = kit.OpenPick("Status · "+label, "status", items, false, cur...)
	case "priority":
		cur := commonValue(ts, func(is *domain.Issue) string { return string(is.Priority) })
		a.pick = kit.OpenPick("Priority · "+label, "priority", priorityItems(), false, cur...)
	case "assignee":
		cur := commonValue(ts, func(is *domain.Issue) string {
			t, id := is.Assignee()
			if t == "" {
				return ""
			}
			return t + ":" + id
		})
		a.pick = kit.OpenPick("Assignee · "+label, "assignee", assigneeItems(c), false, cur...)
	case "labels":
		a.pick = kit.OpenPick("Labels · "+label, "action", []kit.PickItem{{ID: "add", Label: "Add labels…"}, {ID: "remove", Label: "Remove labels…"}, {ID: "clear", Label: "Clear all labels"}}, false)
	case "project":
		items := []kit.PickItem{{ID: "", Label: "No project"}}
		projects, _ := c.Store.Projects()
		for _, p := range projects {
			items = append(items, kit.PickItem{ID: p.ID, Label: p.Title, Detail: kit.Humanize(p.Status)})
		}
		cur := commonValue(ts, func(is *domain.Issue) string { return is.Project() })
		a.pick = kit.OpenPick("Project · "+label, "project", items, false, cur...)
	case "dates":
		a.pick = kit.OpenPick("Dates · "+label, "action", []kit.PickItem{{ID: "start_date", Label: "Set start date…"}, {ID: "due_date", Label: "Set due date…"},
			{ID: "clear:start_date", Label: "Clear start date"}, {ID: "clear:due_date", Label: "Clear due date"}}, false)
	case "parent":
		items := []kit.PickItem{{ID: "", Label: "No parent", Detail: "make top-level"}}
		all, _ := c.Store.Issues()
		sel := map[string]bool{}
		for _, id := range a.ids {
			sel[id] = true
		}
		for i := range all {
			if !sel[all[i].ID] {
				items = append(items, kit.PickItem{ID: all[i].ID, Label: all[i].Identifier + " " + all[i].Title, Tone: filter.StatusTone(qc, all[i].Status)})
			}
		}
		a.pick = kit.OpenPick("Parent · "+label, "issue", items, false)
	case "stage":
		for _, is := range ts {
			if is.Parent() == "" {
				a.reset()
				c.Toast("Stage applies to sub-issues only: "+is.Identifier+" has no parent.", "warning")
				return
			}
		}
		maxStage := 0
		all, _ := c.Store.Issues()
		parents := map[string]bool{}
		for _, is := range ts {
			parents[is.Parent()] = true
		}
		for i := range all {
			if parents[all[i].Parent()] && all[i].Stage != nil && *all[i].Stage > maxStage {
				maxStage = *all[i].Stage
			}
		}
		items := []kit.PickItem{{ID: "", Label: "No stage"}}
		for s := 1; s <= maxStage+1; s++ {
			items = append(items, kit.PickItem{ID: strconv.Itoa(s), Label: "Stage " + strconv.Itoa(s)})
		}
		a.pick = kit.OpenPick("Stage · "+label, "stage", items, false)
	case "property":
		props, _ := c.Store.Properties()
		var items []kit.PickItem
		for _, p := range props {
			if !p.Archived {
				items = append(items, kit.PickItem{ID: p.ID, Label: p.Name, Detail: kit.Humanize(p.Type)})
			}
		}
		if len(items) == 0 {
			a.reset()
			c.Toast("This workspace has no custom properties.", "warning")
			return
		}
		a.pick = kit.OpenPick("Property · "+label, "property", items, false)
	case "copy":
		a.pick = kit.OpenPick("Copy · "+label, "format", []kit.PickItem{{ID: "links", Label: "Links"}, {ID: "idents", Label: "Identifiers"}, {ID: "titles", Label: "Identifiers with titles"}}, false)
	case "delete":
		a.conf = &confirmSheet{title: "Delete " + label + "?", text: "Deleting removes the issues, their comments and sub-issue links for everyone. This cannot be undone.",
			opts: []confirmOpt{{key: "enter", label: "Delete " + label, variant: ui.ButtonDanger, run: func() { v.deleteIssues(c, a.ids) }}}}
	case "more":
		var items []kit.PickItem
		for _, b := range allBatchActions {
			items = append(items, kit.PickItem{ID: b.Act, Label: b.Text, Detail: strings.Join(b.Keys, "+")})
		}
		a.pick = kit.OpenPick("Actions · "+label, "action", items, false)
	case "export":
		a.ids = ids(v.exportIssues())
		a.prompt = kit.NewLine(filepath.Join(".", "issues-"+c.Store.Now().Format("2006-01-02")+".csv"), false)
		a.pKind, a.pTitle = "csv", "Export "+plural(len(a.ids), "issue")+" as CSV"
		a.pHint = "File path (the visible columns are exported; existing files are replaced)"
	}
	c.Redraw()
}

// commonValue is the value every issue shares (for marking the current choice), else none ("mixed").
func commonValue(ts []*domain.Issue, f func(*domain.Issue) string) []string {
	if len(ts) == 0 {
		return nil
	}
	v := f(ts[0])
	for _, is := range ts[1:] {
		if f(is) != v {
			return nil
		}
	}
	return []string{v}
}

// exportIssues are the selection, else every loaded row.
func (v *View) exportIssues() []*domain.Issue {
	var out []*domain.Issue
	for _, r := range v.rows {
		if r.kind == rowIssue && (len(v.sel) == 0 || v.sel[r.id]) {
			out = append(out, r.issue)
		}
	}
	return out
}

// ---- action keys ----

func (v *View) actionHints() []app.Hint {
	a := &v.act
	switch {
	case a.conf != nil:
		h := make([]app.Hint, 0, len(a.conf.opts)+1)
		for _, o := range a.conf.opts {
			h = append(h, app.Hint{Keys: o.key, What: strings.ToLower(o.label)})
		}
		return append(h, app.Hint{Keys: "esc", What: "cancel"})
	case a.copy != nil:
		return []app.Hint{{Keys: "Copy", What: "button copies"}, {Keys: "esc", What: "close"}}
	case a.prompt != nil:
		return []app.Hint{{Keys: "enter", What: "apply"}, {Keys: "esc", What: "cancel"}}
	case a.pick.Open() && a.pick.Multi:
		return []app.Hint{{Keys: "space", What: "toggle"}, {Keys: "enter", What: "apply"}, {Keys: "esc", What: "cancel"}}
	}
	return []app.Hint{{Keys: "↑↓", What: "move"}, {Keys: "type", What: "find"}, {Keys: "enter", What: "pick"}, {Keys: "esc", What: "cancel"}}
}

func (v *View) actionKey(c *app.Ctx, k tern.Key) {
	a := &v.act
	defer c.Redraw()
	switch {
	case a.conf != nil:
		if k.Name == "escape" {
			a.reset()
			return
		}
		for _, o := range a.conf.opts {
			if k.Name == o.key {
				run := o.run
				a.reset()
				run()
				return
			}
		}
	case a.copy != nil:
		if k.Name == "escape" || k.Name == "enter" || k.Name == "q" {
			a.reset()
		}
	case a.prompt != nil:
		switch a.prompt.Key(k) {
		case kit.Cancelled:
			a.reset()
		case kit.Submitted:
			v.submitPrompt(c)
		case kit.Edited:
			a.pErr = ""
		}
	case a.pick.Open():
		switch a.pick.Key(k) {
		case kit.PickChosen:
			v.picked(c)
		case kit.PickCancelled:
			a.reset()
		}
	}
}

func (v *View) issuesByID(idList []string) []*domain.Issue {
	byID := map[string]*domain.Issue{}
	for _, r := range v.rows {
		if r.kind == rowIssue {
			byID[r.id] = r.issue
		}
	}
	var out []*domain.Issue
	for _, id := range idList {
		if is := byID[id]; is != nil {
			out = append(out, is)
		}
	}
	return out
}

func (v *View) picked(c *app.Ctx) {
	a := &v.act
	got := a.pick.Chosen()
	a.pick = nil
	one := ""
	if len(got) > 0 {
		one = got[0]
	}
	ts := v.issuesByID(a.ids)
	label := v.targetLabel(ts)
	qc := c.Store.QueryContext()
	switch a.kind {
	case "status":
		if one == "" {
			a.reset()
			return
		}
		req := api.BatchUpdateRequest{IssueIDs: a.ids, Updates: api.IssueUpdate{Status: &one}}
		what := "Status → " + qc.StatusName(one)
		if runConfirmMode(ts, one, "", qc) == "promote" {
			v.confirmRun(c, label, "Moving "+label+" out of Backlog hands it to its agent, which starts a run.", what, req)
			return
		}
		a.reset()
		v.runBatch(c, what, req)
	case "priority":
		a.reset()
		v.runBatch(c, "Priority → "+kit.Humanize(one), api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: api.IssueUpdate{Priority: &one}})
	case "assignee":
		u := api.IssueUpdate{AssigneeType: api.Clear[string](), AssigneeID: api.Clear[string]()}
		what := "Unassigned"
		typ := ""
		if t, id, ok := strings.Cut(one, ":"); ok {
			u.AssigneeType, u.AssigneeID, typ = api.Set(t), api.Set(id), t
			what = "Assignee → " + qc.ActorName(t, id)
		}
		req := api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u}
		if runConfirmMode(ts, "", typ, qc) == "assign" {
			v.confirmRun(c, label, "Assigning "+label+" to "+qc.ActorName(typ, strings.TrimPrefix(one, typ+":"))+" starts a run on every issue that is not in Backlog.", what, req)
			return
		}
		a.reset()
		v.runBatch(c, what, req)
	case "labels":
		if one == "clear" {
			a.reset()
			v.runBatch(c, "Labels cleared", api.BatchUpdateRequest{IssueIDs: ids(ts), Labels: &api.BatchLabels{Clear: true}})
			return
		}
		labels, _ := c.Store.Labels()
		var items []kit.PickItem
		for _, l := range labels {
			items = append(items, kit.PickItem{ID: l.ID, Label: l.Name})
		}
		a.field, a.kind = one, "labels-pick"
		title := "Add labels · "
		if one == "remove" {
			title = "Remove labels · "
		}
		a.pick = kit.OpenPick(title+label, "label", items, true)
	case "labels-pick":
		if len(got) == 0 {
			a.reset()
			return
		}
		op := &api.BatchLabels{Add: got}
		what := "Labels added"
		if a.field == "remove" {
			op, what = &api.BatchLabels{Remove: got}, "Labels removed"
		}
		a.reset()
		v.runBatch(c, what, api.BatchUpdateRequest{IssueIDs: ids(ts), Labels: op})
	case "project":
		u := api.IssueUpdate{ProjectID: api.Clear[string]()}
		what := "Project removed"
		if one != "" {
			u.ProjectID = api.Set(one)
			what = "Project → " + one
			if p := qc.Projects[one]; p != nil {
				what = "Project → " + p.Title
			}
		}
		a.reset()
		v.runBatch(c, what, api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u})
	case "dates":
		if f, ok := strings.CutPrefix(one, "clear:"); ok {
			u := api.IssueUpdate{}
			if f == "start_date" {
				u.StartDate = api.Clear[string]()
			} else {
				u.DueDate = api.Clear[string]()
			}
			a.reset()
			v.runBatch(c, columnLabel(f, qc)+" date cleared", api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u})
			return
		}
		if one == "" {
			a.reset()
			return
		}
		a.field, a.prompt, a.pKind = one, kit.NewLine("", false), "date"
		a.pTitle = map[string]string{"start_date": "Start date", "due_date": "Due date"}[one] + " · " + label
		a.pHint = "YYYY-MM-DD, today, tomorrow, +3d, +2w"
	case "parent":
		u := api.IssueUpdate{ParentIssueID: api.Clear[string]()}
		what := "Parent removed"
		if one != "" {
			u.ParentIssueID = api.Set(one)
			what = "Parent set"
		}
		a.reset()
		v.runBatch(c, what, api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u})
	case "stage":
		u := api.IssueUpdate{Stage: api.Clear[int]()}
		what := "Stage cleared"
		if n, err := strconv.Atoi(one); err == nil {
			u.Stage, what = api.Set(n), "Stage → "+one
		}
		a.reset()
		v.runBatch(c, what, api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u})
	case "property":
		def := qc.Properties[one]
		if def == nil {
			a.reset()
			return
		}
		a.prop = one
		unset := kit.PickItem{ID: "\x00unset", Label: "Unset", Detail: "remove the value"}
		switch def.Type {
		case domain.PropSelect, domain.PropMultiSelect:
			items := []kit.PickItem{unset}
			for _, o := range def.Config.Options {
				items = append(items, kit.PickItem{ID: o.ID, Label: o.Name})
			}
			a.kind = "prop-value"
			a.pick = kit.OpenPick(def.Name+" · "+label, "option", items, def.Type == domain.PropMultiSelect)
		case domain.PropCheckbox:
			a.kind = "prop-value"
			a.pick = kit.OpenPick(def.Name+" · "+label, "value", []kit.PickItem{{ID: "true", Label: "Checked"}, {ID: "false", Label: "Unchecked"}, unset}, false)
		case domain.PropActor, domain.PropMultiActor:
			items := []kit.PickItem{unset}
			members, _ := c.Store.Members()
			for _, m := range members {
				items = append(items, kit.PickItem{ID: domain.ActorMember + ":" + m.UserID, Label: m.Name})
			}
			a.kind = "prop-value"
			a.pick = kit.OpenPick(def.Name+" · "+label, "member", items, def.Type == domain.PropMultiActor)
		default:
			a.kind, a.prompt, a.pKind = "prop-value", kit.NewLine("", false), "prop"
			a.pTitle = def.Name + " · " + label
			a.pHint = map[string]string{domain.PropNumber: "A number; empty unsets", domain.PropDate: "YYYY-MM-DD; empty unsets"}[def.Type]
			if a.pHint == "" {
				a.pHint = "Text; empty unsets (lists: comma separated)"
			}
		}
	case "prop-value":
		def := qc.Properties[a.prop]
		if def == nil {
			a.reset()
			return
		}
		if slices.Contains(got, "\x00unset") || len(got) == 0 {
			a.reset()
			v.runBatch(c, def.Name+" unset", api.BatchUpdateRequest{IssueIDs: ids(ts), Properties: &api.BatchProperties{Unset: []string{def.ID}}})
			return
		}
		var raw json.RawMessage
		switch def.Type {
		case domain.PropMultiSelect, domain.PropMultiActor:
			raw, _ = json.Marshal(got)
		case domain.PropCheckbox:
			raw, _ = json.Marshal(one == "true")
		default:
			raw, _ = json.Marshal(one)
		}
		a.reset()
		v.runBatch(c, def.Name+" set", api.BatchUpdateRequest{IssueIDs: ids(ts), Properties: &api.BatchProperties{Set: map[string]json.RawMessage{def.ID: raw}}})
	case "copy":
		v.openCopy(c, ts, one)
	case "more":
		a.reset()
		if one != "" {
			v.startAction(c, one)
		}
	case "views":
		a.reset()
		if one != "" {
			v.applyRef(c, one)
		}
	case "viewmenu":
		v.viewMenuPicked(c, one)
	default:
		a.reset()
	}
}

// confirmRun is the run-confirm sheet: apply and start, or apply with suppress_run.
func (v *View) confirmRun(c *app.Ctx, label, text, what string, req api.BatchUpdateRequest) {
	v.act.reset()
	v.act.conf = &confirmSheet{title: "Start an agent run?", text: text, opts: []confirmOpt{
		{key: "enter", label: "Apply and start", variant: ui.ButtonPrimary, run: func() { v.runBatch(c, what, req) }},
		{key: "d", label: "Apply, don't start", run: func() {
			r := req
			r.Updates.SuppressRun = true
			v.runBatch(c, what+" (no run)", r)
		}},
	}}
}

func (v *View) submitPrompt(c *app.Ctx) {
	a := &v.act
	text := a.prompt.String()
	ts := v.issuesByID(a.ids)
	switch a.pKind {
	case "date":
		d, err := parseDate(text, c.Store.Now())
		if err != nil {
			a.pErr = err.Error()
			return
		}
		u := api.IssueUpdate{}
		if a.field == "start_date" {
			u.StartDate = api.Set(d)
		} else {
			u.DueDate = api.Set(d)
		}
		what := columnLabel(a.field, c.Store.QueryContext()) + " → " + d
		a.reset()
		v.runBatch(c, what, api.BatchUpdateRequest{IssueIDs: ids(ts), Updates: u})
	case "prop":
		qc := c.Store.QueryContext()
		def := qc.Properties[a.prop]
		if def == nil {
			a.reset()
			return
		}
		text = strings.TrimSpace(text)
		if text == "" {
			a.reset()
			v.runBatch(c, def.Name+" unset", api.BatchUpdateRequest{IssueIDs: ids(ts), Properties: &api.BatchProperties{Unset: []string{def.ID}}})
			return
		}
		var raw json.RawMessage
		switch def.Type {
		case domain.PropNumber:
			f, err := strconv.ParseFloat(text, 64)
			if err != nil {
				a.pErr = "Not a number."
				return
			}
			raw, _ = json.Marshal(f)
		case domain.PropDate:
			d, err := parseDate(text, c.Store.Now())
			if err != nil {
				a.pErr = err.Error()
				return
			}
			raw, _ = json.Marshal(d)
		case domain.PropMultiText, domain.PropMultiURL:
			var parts []string
			for _, p := range strings.Split(text, ",") {
				if p = strings.TrimSpace(p); p != "" {
					parts = append(parts, p)
				}
			}
			raw, _ = json.Marshal(parts)
		default:
			raw, _ = json.Marshal(text)
		}
		a.reset()
		v.runBatch(c, def.Name+" set", api.BatchUpdateRequest{IssueIDs: ids(ts), Properties: &api.BatchProperties{Set: map[string]json.RawMessage{def.ID: raw}}})
	case "csv":
		path := strings.TrimSpace(text)
		if path == "" {
			a.pErr = "Enter a file path."
			return
		}
		n, err := v.writeCSV(c, path, ts)
		if err != nil {
			a.pErr = err.Error()
			return
		}
		a.reset()
		abs, _ := filepath.Abs(path)
		c.Toast(fmt.Sprintf("Exported %s to %s", plural(n, "issue"), abs), "success")
	case "save-as", "rename":
		v.submitViewName(c, text)
	}
}

// runBatch sends the update in the background and toasts the per-issue outcome.
func (v *View) runBatch(c *app.Ctx, what string, req api.BatchUpdateRequest) {
	idents := map[string]string{}
	for _, is := range v.issuesByID(req.IssueIDs) {
		idents[is.ID] = is.Identifier
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := c.Store.BatchUpdate(ctx, req)
		v.afterMutation()
		if err != nil {
			c.Errorf("%s failed: %v", what, err)
			return
		}
		text, tone := outcomeText(what, res, idents)
		c.Toast(text, tone)
	}()
}

func (v *View) afterMutation() {
	v.panel.Refresh()
	v.live.refresh()
}

func (v *View) deleteIssues(c *app.Ctx, idList []string) {
	n := len(idList)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		deleted, err := c.Store.DeleteIssues(ctx, idList)
		v.afterMutation()
		if err != nil {
			c.Errorf("Delete failed: %v", err)
			return
		}
		c.Toast(fmt.Sprintf("Deleted %s", plural(deleted, "issue")), "success")
	}()
	if n > 0 {
		v.sel = map[string]bool{}
	}
}

// issueLink is the web app URL of an issue (<server>/<workspace slug>/issues/<identifier>).
func issueLink(c *app.Ctx, is *domain.Issue) string {
	base := webBase(c)
	ws, _ := c.Store.Workspace()
	ref := is.Identifier
	if ref == "" {
		ref = is.ID
	}
	return base + "/" + ws.Slug + "/issues/" + ref
}

func (v *View) openCopy(c *app.Ctx, ts []*domain.Issue, format string) {
	lines := make([]string, 0, len(ts))
	for _, is := range ts {
		switch format {
		case "links":
			lines = append(lines, issueLink(c, is))
		case "titles":
			lines = append(lines, is.Identifier+" "+is.Title)
		default:
			lines = append(lines, is.Identifier)
		}
	}
	title := map[string]string{"links": "Links", "titles": "Identifiers with titles"}[format]
	if title == "" {
		title = "Identifiers"
	}
	v.act.reset()
	v.act.copy = &copySheet{title: title + " · " + plural(len(ts), "issue"), text: strings.Join(lines, "\n")}
}

// csvValue is a column's plain text for the export.
func csvValue(key string, is *domain.Issue, cc cellCtx) string {
	qc := cc.qc
	switch key {
	case "id":
		return is.Identifier
	case "title":
		return is.Title
	case "status":
		return kit.StatusName(qc, is)
	case "priority":
		return string(is.Priority)
	case "assignee":
		if t, _ := is.Assignee(); t == "" {
			return ""
		}
		return kit.AssigneeName(qc, is)
	case "labels":
		var names []string
		if is.Labels != nil {
			for _, l := range *is.Labels {
				names = append(names, l.Name)
			}
		}
		return strings.Join(names, ", ")
	case "project":
		if p := qc.Projects[is.Project()]; p != nil {
			return p.Title
		}
		return ""
	case "start_date", "due_date":
		t := is.StartDate
		if key == "due_date" {
			t = is.DueDate
		}
		if t.IsZero() {
			return ""
		}
		return t.Format("2006-01-02")
	case "created_at":
		return is.CreatedAt.UTC().Format(time.RFC3339)
	case "updated_at":
		return is.UpdatedAt.UTC().Format(time.RFC3339)
	case "pull_requests":
		return prText(cc.prs[is.ID])
	case "child_progress":
		if p, ok := cc.progress[is.ID]; ok && p.Total > 0 {
			return fmt.Sprintf("%d/%d", p.Done, p.Total)
		}
		return ""
	case "creator":
		return qc.ActorName(is.CreatorType, is.CreatorID)
	}
	if pid, ok := strings.CutPrefix(key, "property:"); ok {
		return propertyText(is, pid, qc)
	}
	return ""
}

// buildCSV renders issues with the identifier plus the display columns (UTF-8 with BOM, CRLF).
func buildCSV(columns []string, issues []*domain.Issue, cc cellCtx) string {
	keys := append([]string{"id"}, columns...)
	var b strings.Builder
	b.WriteString("\uFEFF")
	head := make([]string, len(keys))
	for i, k := range keys {
		if k == "id" {
			head[i] = csvEscape("Identifier")
		} else {
			head[i] = csvEscape(columnLabel(k, cc.qc))
		}
	}
	b.WriteString(strings.Join(head, ","))
	for _, is := range issues {
		b.WriteString("\r\n")
		cells := make([]string, len(keys))
		for i, k := range keys {
			cells[i] = csvEscape(csvValue(k, is, cc))
		}
		b.WriteString(strings.Join(cells, ","))
	}
	return b.String()
}

func (v *View) writeCSV(c *app.Ctx, path string, ts []*domain.Issue) (int, error) {
	cc := v.cellContext(c)
	data := buildCSV(v.disp.Columns, ts, cc)
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		return 0, err
	}
	return len(ts), nil
}

// ---- rendering ----

func (v *View) actionOverlay(c *app.Ctx, sz app.Size) tern.Element {
	a := &v.act
	side := func(o ui.Overlay) ui.Overlay {
		o.Modal = true
		if sz.Density == app.Compact {
			o.Side, o.SizeFrac = ui.SideBottom, 0.5
		} else {
			o.Size = ui.SizeMD
		}
		return o
	}
	switch {
	case a.pick.Open():
		return a.pick.Overlay()
	case a.conf != nil:
		btns := make([]tern.Element, 0, len(a.conf.opts)+1)
		for _, o := range a.conf.opts {
			run := o.run
			btns = append(btns, ui.Button{Common: ui.Common{Key: "b-" + o.key, OnClick: func(*tern.Action) { a.reset(); run(); c.Redraw() }},
				Text: o.label, Variant: o.variant, Keys: []string{o.key}})
		}
		btns = append(btns, ui.Button{Common: ui.Common{Key: "b-cancel", OnClick: func(*tern.Action) { a.reset(); c.Redraw() }}, Text: "Cancel", Variant: ui.ButtonQuiet, Keys: []string{"esc"}})
		return side(ui.Overlay{Common: ui.Common{Key: "confirm"}, Head: ui.T(a.conf.title), Icon: "warn",
			Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Text: a.conf.text}},
			Foot:     ui.Row{Common: ui.Common{Key: "f"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: btns}})
	case a.copy != nil:
		f := ui.Field{Text: a.copy.text, Readonly: true, Buttons: []ui.FieldButton{{Act: "copy", Text: "Copy", Icon: "copy"}}}
		return side(ui.Overlay{Common: ui.Common{Key: "copy"}, Head: ui.T(a.copy.title), Icon: "copy",
			Children: []tern.Element{ui.Editor{Common: ui.Common{Key: "txt"}, Field: f, MaxLines: 12},
				ui.Text{Common: ui.Common{Key: "n"}, Spans: []ui.Span{kit.Muted("Click Copy to put this on the clipboard, or select the text. esc closes.")}}}})
	case a.prompt != nil:
		kids := []tern.Element{ui.Text{Common: ui.Common{Key: "h"}, Spans: []ui.Span{kit.Muted(a.pHint)}}, a.prompt.Node("in", a.pHint)}
		if a.pErr != "" {
			kids = append(kids, ui.Text{Common: ui.Common{Key: "e"}, Spans: []ui.Span{kit.Sp(a.pErr, "error")}})
		}
		kids = append(kids, kit.Legend(v.actionHints()))
		return side(ui.Overlay{Common: ui.Common{Key: "prompt"}, Head: ui.T(a.pTitle), Children: kids})
	}
	return nil
}

// allBatchActions are every batch action in the web toolbar's order.
var allBatchActions = []ui.BarAction{
	{Act: "status", Text: "Status", Keys: []string{"s"}},
	{Act: "priority", Text: "Priority", Keys: []string{"p"}},
	{Act: "assignee", Text: "Assignee", Keys: []string{"a"}},
	{Act: "labels", Text: "Labels", Keys: []string{"l"}},
	{Act: "project", Text: "Project", Keys: []string{"m"}},
	{Act: "dates", Text: "Dates", Keys: []string{"d"}},
	{Act: "parent", Text: "Parent", Keys: []string{"shift", "p"}},
	{Act: "stage", Text: "Stage", Keys: []string{"shift", "s"}},
	{Act: "property", Text: "Properties", Keys: []string{"u"}},
	{Act: "copy", Text: "Copy", Icon: "copy", Keys: []string{"y"}},
	{Act: "export", Text: "CSV", Icon: "download", Keys: []string{"shift", "e"}},
	{Act: "delete", Text: "Delete", Icon: "trash", Variant: ui.ButtonDanger, Keys: []string{"shift", "d"}},
}

// moreAction folds the rest of the batch actions into a menu (".").
var moreAction = ui.BarAction{Act: "more", Text: "More", Icon: "more", Keys: []string{"."}}

// batchBar are the selection bar's buttons (Table.Bar); each sends its act with the picked ids.
// Narrow panes keep the first five and fold the rest into More, like the web toolbar's overflow.
func batchBar(den app.Density) []ui.BarAction {
	if den == app.Wide {
		return allBatchActions
	}
	n := 5
	if den == app.Compact {
		n = 2
	}
	return append(slices.Clone(allBatchActions[:n]), moreAction)
}

// actionKeys maps list keys to batch actions.
var actionKeys = map[string]string{
	"s": "status", "p": "priority", "a": "assignee", "l": "labels", "m": "project", "d": "dates",
	"P": "parent", "S": "stage", "u": "property", "y": "copy", "E": "export", "D": "delete",
}
