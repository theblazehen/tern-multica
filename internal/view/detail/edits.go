package detail

// Field editors: each opens a picker / prompt / dialog on the panel's modal stack and applies the change
// through a store mutation (optimistic with rollback) off the input goroutine, toasting errors.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// keyEdit maps the field shortcut keys.
func (p *Panel) keyEdit(c *app.Ctx, v view, k tern.Key) bool {
	switch {
	case k.Ctrl || k.Meta || k.Alt:
		return false
	case k.Name == "s":
		p.editStatus(c)
	case k.Name == "a":
		p.editAssignee(c)
	case k.Name == "p" || k.Name == "!":
		p.editPriority(c)
	case k.Name == "P":
		p.editProject(c)
	case k.Name == "l":
		p.editLabels(c)
	case k.Name == "d":
		p.editDate(c, "due")
	case k.Name == "t":
		p.editTitle(c)
	case k.Name == "D":
		p.editDescription(c)
	case k.Name == "c":
		p.openComposer(c, "", "")
	case k.Name == "r":
		if th := p.selectedThread(c); th != nil {
			p.openComposer(c, th.Root.ID, "")
		} else {
			p.openComposer(c, "", "")
		}
	case k.Name == "x":
		th := p.selectedThread(c)
		if th == nil {
			return false
		}
		p.resolveThread(c, v, th.Root, !th.Root.Resolved())
	case k.Name == "e":
		p.fieldMenu(c, v)
	case k.Name == "N":
		p.newSubIssue(c)
	default:
		return false
	}
	return true
}

// mutate runs a mutation off the input goroutine; ok toasts on success when non-empty.
func (p *Panel) mutate(c *app.Ctx, what, ok string, fn func(ctx context.Context) error) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := fn(ctx); err != nil {
			c.Errorf("%s failed: %s", what, errText(err))
		} else if ok != "" {
			c.Toast(ok, "success")
		}
		c.Redraw()
	}()
}

// errText shortens an api error for a toast.
func errText(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		if e.Message != "" {
			return e.Message
		}
		return strconv.Itoa(e.Status)
	}
	return err.Error()
}

// fieldMenu is the "e" key: every editor plus the issue actions (the web's actions menu minus the excluded
// stop-run; copy link needs a clipboard Tern does not expose).
func (p *Panel) fieldMenu(c *app.Ctx, v view) {
	c.Store.QuickActions() // start the lazy load so "Run quick action…" opens at once
	items := []kit.PickItem{
		{ID: "title", Label: "Title", Detail: "t"}, {ID: "desc", Label: "Description", Detail: "D"},
		{ID: "status", Label: "Status", Detail: "s"}, {ID: "priority", Label: "Priority", Detail: "p"},
		{ID: "assignee", Label: "Assignee", Detail: "a"}, {ID: "project", Label: "Project", Detail: "P"},
		{ID: "labels", Label: "Labels", Detail: "l"}, {ID: "parent", Label: "Parent issue"},
	}
	if v.is.Parent() != "" {
		items = append(items, kit.PickItem{ID: "stage", Label: "Stage"})
	}
	items = append(items,
		kit.PickItem{ID: "start", Label: "Start date"}, kit.PickItem{ID: "due", Label: "Due date", Detail: "d"},
		kit.PickItem{ID: "add-blocked", Label: "Add blocked by…"}, kit.PickItem{ID: "add-blocking", Label: "Add blocking…"},
		kit.PickItem{ID: "mark-dup", Label: "Mark as duplicate of…"})
	if v.is.DuplicateOf != nil {
		items = append(items, kit.PickItem{ID: "unmark-dup", Label: "Unmark duplicate of " + v.is.DuplicateOf.Identifier})
	}
	items = append(items, kit.PickItem{ID: "link-pr", Label: "Link pull request…"}, kit.PickItem{ID: "sub", Label: "New sub-issue", Detail: "N"})
	if pin, ok := c.Store.Pins().Get(c.Window); ok && pin.IssueID == v.is.ID {
		items = append(items, kit.PickItem{ID: "unpin-window", Label: "Unpin from this window"})
	} else {
		items = append(items, kit.PickItem{ID: "pin-window", Label: "Pin to this window", Detail: "the Tern pane's ticket"})
	}
	unread := false
	if ids, st := c.Store.UnreadIssueIDs(); st.Loaded {
		unread = slices.Contains(ids, v.is.ID)
	}
	readLabel := "Mark as unread"
	if unread {
		readLabel = "Mark as read"
	}
	items = append(items, kit.PickItem{ID: "quick", Label: "Run quick action…", Detail: "posts the action's prompt"},
		kit.PickItem{ID: "pin-server", Label: "Pin to Multica sidebar"},
		kit.PickItem{ID: "unread", Label: readLabel},
		kit.PickItem{ID: "delete", Label: "Delete issue…", Tone: ui.ToneError})
	defs, _ := c.Store.Properties()
	for _, d := range defs {
		if !d.Archived && propKnown(d.Type) {
			items = append(items, kit.PickItem{ID: "prop:" + d.ID, Label: d.Name, Detail: "property · " + kit.Humanize(d.Type)})
		}
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Edit "+v.is.Identifier, "field", items, false), func(ids []string) {
		if len(ids) == 0 {
			return
		}
		switch id := ids[0]; {
		case id == "title":
			p.editTitle(c)
		case id == "desc":
			p.editDescription(c)
		case id == "status":
			p.editStatus(c)
		case id == "priority":
			p.editPriority(c)
		case id == "assignee":
			p.editAssignee(c)
		case id == "project":
			p.editProject(c)
		case id == "labels":
			p.editLabels(c)
		case id == "parent":
			p.editParent(c)
		case id == "stage":
			p.editStage(c)
		case id == "start" || id == "due":
			p.editDate(c, id)
		case id == "add-blocked" || id == "add-blocking" || id == "mark-dup":
			p.addRelation(c, id)
		case id == "unmark-dup":
			p.unmarkDuplicate(c)
		case id == "link-pr":
			p.linkPR(c)
		case id == "sub":
			p.newSubIssue(c)
		case id == "pin-window" || id == "unpin-window":
			p.pinWindow(c, v, id == "pin-window")
		case id == "pin-server":
			p.mutate(c, "Pin", v.is.Identifier+" pinned to the sidebar", func(ctx context.Context) error {
				return c.Store.PinServer(ctx, "issue", v.is.ID)
			})
		case id == "unread":
			p.mutate(c, readLabel, "", func(ctx context.Context) error { return c.Store.SetIssueUnread(ctx, v.is.ID, !unread) })
		case id == "quick":
			p.quickActions(c, v)
		case id == "delete":
			p.deleteIssue(c, v)
		case strings.HasPrefix(id, "prop:"):
			for _, d := range defs {
				if d.ID == id[5:] {
					p.editProperty(c, d)
				}
			}
		}
	}))
}

// quickActions picks an issue quick action and runs it after a confirm: running posts a comment that
// mentions the action's agent/squad with its prompt, which starts their run (the web's quick action).
func (p *Panel) quickActions(c *app.Ctx, v view) {
	qas, st := c.Store.QuickActions()
	switch {
	case !st.Loaded && st.Err != nil:
		c.Errorf("Quick actions: %s", errText(st.Err))
		return
	case !st.Loaded: // first use: wait for the lazy load (the "e" menu already started it), then pick
		go func() {
			for range 50 {
				time.Sleep(100 * time.Millisecond)
				if _, st := c.Store.QuickActions(); st.Loaded || st.Err != nil {
					p.quickActions(c, v)
					c.Redraw()
					return
				}
			}
			c.Errorf("Quick actions did not load")
		}()
		return
	}
	var items []kit.PickItem
	byID := map[string]domain.IssueQuickAction{}
	for _, qa := range qas {
		if qa.Status != "" && qa.Status != "active" || qa.TargetMissing {
			continue
		}
		target := qa.TargetName
		if target == "" {
			target = v.q.ActorName(qa.AssigneeType, qa.AssigneeID)
		}
		byID[qa.ID] = qa
		items = append(items, kit.PickItem{ID: qa.ID, Label: qa.Name, Detail: "→ " + target + " · " + kit.Trunc(qa.Description, 50)})
	}
	if len(items) == 0 {
		c.Toast("No quick actions in this workspace", "")
		return
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Quick action on "+v.is.Identifier, "action", items, false), func(ids []string) {
		if len(ids) != 1 {
			return
		}
		qa := byID[ids[0]]
		target := qa.TargetName
		if target == "" {
			target = v.q.ActorName(qa.AssigneeType, qa.AssigneeID)
		}
		p.st.push(newChoice(&p.st, "Run “"+qa.Name+"”?", "Posts a comment asking "+target+":\n\n"+kit.Trunc(qa.Prompt, 300)+"\n\nThe mention starts their run.", ui.ToneWarning,
			[]option{{ID: "run", Label: "Post and start", Tone: ui.ToneAccent}, {ID: "cancel", Label: "Cancel"}},
			func(id string) {
				if id == "run" {
					p.mutate(c, "Quick action", "“"+qa.Name+"” posted", func(ctx context.Context) error {
						_, err := c.Store.RunQuickAction(ctx, v.is.ID, qa.ID)
						return err
					})
				}
			}))
	}))
}

func (p *Panel) pinWindow(c *app.Ctx, v view, on bool) {
	var err error
	if on {
		err = c.Store.Pins().Pin(c.Window, v.is.ID)
	} else {
		err = c.Store.Pins().Unpin(c.Window)
	}
	switch {
	case err != nil:
		c.Errorf("Pin failed: %s", errText(err))
	case on:
		c.Toast(v.is.Identifier+" is this window's ticket", "success")
	default:
		c.Toast("Window unpinned", "success")
	}
}

// deleteIssue confirms, deletes and closes the panel (the web's delete; sub-issues are detached by the server).
func (p *Panel) deleteIssue(c *app.Ctx, v view) {
	p.st.push(newChoice(&p.st, "Delete "+v.is.Identifier+"?", v.is.Title+"\n\nThis cannot be undone.", ui.ToneError,
		[]option{{ID: "delete", Label: "Delete issue", Tone: ui.ToneError}, {ID: "cancel", Label: "Cancel"}},
		func(id string) {
			if id != "delete" {
				return
			}
			ident := v.is.Identifier
			p.mutate(c, "Delete", ident+" deleted", func(ctx context.Context) error {
				_, err := c.Store.DeleteIssues(ctx, []string{v.is.ID})
				return err
			})
			if !p.back(c) {
				p.ref = ""
				p.reset()
			}
		}))
}

// ---- status (with workflow handoff + run confirm) ----

func (p *Panel) editStatus(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	wfs, _ := c.Store.Workflows()
	keys := statusOptions(v.q, wfs, v.q.Projects[v.is.Project()], v.is.Status)
	items := make([]kit.PickItem, len(keys))
	for i, k := range keys {
		cat := domain.StatusCategory(k)
		for _, s := range v.q.Statuses {
			if s.Key == k && s.Category != "" {
				cat = webCategory(s.Category, k)
			}
		}
		detail := ""
		if w, ok := workflowFor(wfs, v.q.Projects[v.is.Project()]); ok && v.is.Project() != "" && stepHandsOff(w, k) {
			detail = "hands off"
		}
		items[i] = kit.PickItem{ID: k, Label: v.q.StatusName(k), Detail: detail, Tone: kit.StatusDot(cat)}
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Status", "status", items, false, v.is.Status), func(ids []string) {
		if len(ids) == 1 && ids[0] != v.is.Status {
			p.applyStatus(c, v, ids[0])
		}
	}))
}

// webCategory maps a catalog category + key onto the 7-value enum kit tones use.
func webCategory(cat, key string) domain.StatusCategory {
	switch domain.StatusCategory(key) {
	case domain.CategoryBacklog, domain.CategoryTodo, domain.CategoryInProgress, domain.CategoryInReview, domain.CategoryBlocked, domain.CategoryDone, domain.CategoryCancelled:
		return domain.StatusCategory(key)
	}
	switch cat {
	case "unstarted":
		return domain.CategoryTodo
	case "started":
		return domain.CategoryInProgress
	case "done", "completed":
		return domain.CategoryDone
	case "closed", "cancelled", "canceled":
		return domain.CategoryCancelled
	}
	return domain.StatusCategory(key)
}

// applyStatus: workflow handoff confirm (server preview; "stop previous runs"), then run-confirm when the
// move would start an agent, then PUT {status, stop_previous_assignee_runs?, suppress_run?}.
func (p *Panel) applyStatus(c *app.Ctx, v view, key string) {
	is := v.is
	name := v.q.StatusName(key)
	apply := func(stop, suppress bool) {
		p.mutate(c, "Status change", "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, is.ID, api.IssueUpdate{Status: &key, StopPreviousAssigneeRuns: stop, SuppressRun: suppress})
			return err
		})
	}
	runGate := func(stop bool) {
		if runConfirm(v.q, &is, change{Status: key}) != "promote" {
			apply(stop, false)
			return
		}
		typ, id := is.Assignee()
		who := v.q.ActorName(typ, id)
		p.st.push(newChoice(&p.st, "Start work now?", fmt.Sprintf("Move %s to %s. %s will start right away if the run conditions are met.", is.Identifier, name, who), ui.ToneWarning,
			[]option{{ID: "start", Label: "Move and start", Tone: ui.ToneAccent},
				{ID: "quiet", Label: "Don't start yet", Detail: "move only (suppress_run)"},
				{ID: "cancel", Label: "Cancel"}},
			func(id string) {
				switch id {
				case "start":
					apply(stop, false)
				case "quiet":
					apply(stop, true)
				}
			}))
		c.Redraw()
	}
	wfs, _ := c.Store.Workflows()
	wf, ok := workflowFor(wfs, v.q.Projects[is.Project()])
	if is.Project() == "" || !ok || !stepHandsOff(wf, key) || key == "backlog" || key == "done" || key == "cancelled" {
		runGate(false)
		return
	}
	go func() { // the server preview has the final word on handoffs
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		h, err := c.Store.Client().WorkflowHandoff(ctx, is.ID, key)
		if err != nil || !h.Handoff {
			runGate(false)
			c.Redraw()
			return
		}
		to := v.q.ActorName(h.HandlerType, h.HandlerID)
		if to == "" {
			to = kit.Humanize(h.HandlerType)
		}
		text := fmt.Sprintf("%s hands %s off to %s.", name, is.Identifier, to)
		if h.Brief != "" {
			text += "\n\n" + h.Brief
		}
		opts := []option{{ID: "go", Label: "Move and hand off", Tone: ui.ToneAccent}}
		if len(h.PreviousRuns) > 0 {
			text += fmt.Sprintf("\n\n%d previous run(s) still active.", len(h.PreviousRuns))
			opts = []option{{ID: "stop", Label: "Hand off and stop previous runs", Tone: ui.ToneAccent},
				{ID: "go", Label: "Hand off, keep previous runs"}}
		}
		opts = append(opts, option{ID: "cancel", Label: "Cancel"})
		p.st.push(newChoice(&p.st, "Workflow handoff", text, ui.ToneInfo, opts, func(id string) {
			switch id {
			case "stop":
				runGate(true)
			case "go":
				runGate(false)
			}
		}))
		c.Redraw()
	}()
}

// ---- assignee (members / agents / squads; run-confirm with "don't start") ----

var (
	recentMu sync.Mutex
	recent   []string // last 3 assignee picks, "type:id", newest first (the web shows 3 recent picks first)
)

func rememberAssignee(key string) {
	recentMu.Lock()
	defer recentMu.Unlock()
	recent = append([]string{key}, slices.DeleteFunc(recent, func(x string) bool { return x == key })...)
	if len(recent) > 3 {
		recent = recent[:3]
	}
}

// AssigneeItems is the assignee chooser's items: Unassigned ("none"), then agents (unarchived, with a
// runtime), squads (leader assignable) and members (not guests) as "agent:<id>", "squad:<id>",
// "member:<user id>", the 3 most recent picks first. Exported for other views' assignee pickers.
func AssigneeItems(c *app.Ctx) []kit.PickItem {
	members, _ := c.Store.Members()
	agents, _ := c.Store.Agents()
	squads, _ := c.Store.Squads()
	ok := map[string]bool{}
	var out []kit.PickItem
	for _, a := range agents {
		if a.ArchivedAt.IsZero() && a.RuntimeID != "" {
			ok[a.ID] = true
			out = append(out, kit.PickItem{ID: "agent:" + a.ID, Label: a.Name, Detail: "agent · " + a.Status, Tone: agentTone(a.Status)})
		}
	}
	for _, s := range squads {
		if s.ArchivedAt.IsZero() && ok[s.LeaderID] {
			out = append(out, kit.PickItem{ID: "squad:" + s.ID, Label: s.Name, Detail: fmt.Sprintf("squad · %d members", s.MemberCount)})
		}
	}
	for _, m := range members {
		if m.Role == "guest" {
			continue
		}
		out = append(out, kit.PickItem{ID: "member:" + m.UserID, Label: m.Name, Detail: "member · " + m.Role})
	}
	recentMu.Lock()
	rc := slices.Clone(recent)
	recentMu.Unlock()
	slices.SortStableFunc(out, func(a, b kit.PickItem) int {
		ra, rb := slices.Index(rc, a.ID), slices.Index(rc, b.ID)
		if ra < 0 {
			ra = 99
		}
		if rb < 0 {
			rb = 99
		}
		return ra - rb
	})
	return append([]kit.PickItem{{ID: "none", Label: "Unassigned", Tone: ui.ToneMuted}}, out...)
}

func agentTone(status string) ui.Tone {
	switch status {
	case "working":
		return ui.ToneAccent
	case "error", "blocked":
		return ui.ToneWarning
	case "offline":
		return ui.ToneMuted
	}
	return ui.ToneSuccess
}

func (p *Panel) editAssignee(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	typ, id := v.is.Assignee()
	cur := "none"
	if typ != "" {
		cur = typ + ":" + id
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Assignee", "assignee", AssigneeItems(c), false, cur), func(ids []string) {
		if len(ids) != 1 || ids[0] == cur {
			return
		}
		p.applyAssignee(c, v, ids[0])
	}))
}

func (p *Panel) applyAssignee(c *app.Ctx, v view, key string) {
	typ, id, _ := strings.Cut(key, ":")
	if key == "none" {
		typ, id = "", ""
	}
	is := v.is
	apply := func(suppress bool) {
		if key != "none" {
			rememberAssignee(key)
		}
		p.mutate(c, "Assign", "", func(ctx context.Context) error {
			_, err := c.Store.Assign(ctx, is.ID, typ, id, suppress)
			return err
		})
	}
	if runConfirm(v.q, &is, change{AssigneeType: typ, AssigneeID: id}) != "assign" {
		apply(false)
		return
	}
	who := v.q.ActorName(typ, id)
	p.st.push(newChoice(&p.st, "Confirm assignment?", fmt.Sprintf("Assign %s to %s. They'll start right away if the run conditions are met.", is.Identifier, who), ui.ToneWarning,
		[]option{{ID: "start", Label: "Confirm assignment", Tone: ui.ToneAccent},
			{ID: "quiet", Label: "Don't start yet", Detail: "assign only (suppress_run)"},
			{ID: "cancel", Label: "Cancel"}},
		func(choice string) {
			switch choice {
			case "start":
				apply(false)
			case "quiet":
				apply(true)
			}
		}))
}

// ---- priority, project, labels, parent, stage, dates, title ----

func (p *Panel) editPriority(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	items := make([]kit.PickItem, len(domain.Priorities))
	for i, pr := range domain.Priorities {
		items[i] = kit.PickItem{ID: string(pr), Label: priorityName(pr), Tone: kit.PriorityDot(pr)}
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Priority", "priority", items, false, string(v.is.Priority)), func(ids []string) {
		if len(ids) != 1 || ids[0] == string(v.is.Priority) {
			return
		}
		pr := ids[0]
		p.mutate(c, "Priority", "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{Priority: &pr})
			return err
		})
	}))
}

func (p *Panel) editProject(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	projects, _ := c.Store.Projects()
	items := []kit.PickItem{{ID: "none", Label: "No project", Tone: ui.ToneMuted}}
	for _, pr := range projects {
		if pr.ArchivedAt.IsZero() {
			items = append(items, kit.PickItem{ID: pr.ID, Label: pr.Title, Detail: kit.Humanize(pr.Status)})
		}
	}
	cur := v.is.Project()
	if cur == "" {
		cur = "none"
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Project", "project", items, false, cur), func(ids []string) {
		if len(ids) != 1 || ids[0] == cur {
			return
		}
		u := api.IssueUpdate{ProjectID: api.Clear[string]()}
		if ids[0] != "none" {
			u.ProjectID = api.Set(ids[0])
		}
		apply := func(u api.IssueUpdate) {
			p.mutate(c, "Project", "", func(ctx context.Context) error {
				_, err := c.Store.UpdateIssue(ctx, v.is.ID, u)
				return err
			})
		}
		target := v.q.Projects[ids[0]]
		wfs, _ := c.Store.Workflows()
		if target != nil {
			if wf, ok := workflowFor(wfs, target); ok && projectMoveMayHandOff(wf, v.is.Status) {
				p.st.push(newChoice(&p.st, "Workflow handoff", fmt.Sprintf("%s uses the %s workflow; moving %s may hand it off on entry.", target.Title, wf.Name, v.is.Identifier), ui.ToneInfo,
					[]option{{ID: "enter", Label: "Move and enter the workflow step", Tone: ui.ToneAccent, Detail: "enter_workflow_step"},
						{ID: "stop", Label: "Move, enter the step, stop previous runs"},
						{ID: "cancel", Label: "Cancel"}},
					func(id string) {
						switch id {
						case "enter":
							u.EnterWorkflowStep = true
							apply(u)
						case "stop":
							u.EnterWorkflowStep, u.StopPreviousAssigneeRuns = true, true
							apply(u)
						}
					}))
				return
			}
		}
		apply(u)
	}))
}

func (p *Panel) editLabels(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	labels, _ := c.Store.Labels()
	base := make([]kit.PickItem, len(labels))
	for i, l := range labels {
		base[i] = kit.PickItem{ID: l.ID, Label: l.Name, Tone: ui.ToneAccent}
	}
	before := v.is.LabelIDs()
	pick := kit.OpenPick("Labels", "label", slices.Clone(base), true, before...)
	m := newPick(&p.st, pick, func(ids []string) { p.applyLabels(c, v.is.ID, before, ids) })
	m.refresh = func(pk *kit.Pick) { pk.Items = withCreate(base, pk.Query.String(), labels) }
	m.enter = func(it kit.PickItem) bool {
		name, ok := strings.CutPrefix(it.ID, "new:")
		if !ok {
			return false
		}
		chosen := pick.Chosen()
		p.mutate(c, "Create label", "Label “"+name+"” created", func(ctx context.Context) error {
			l, err := c.Store.Client().CreateLabel(ctx, name, "")
			if err != nil {
				return err
			}
			c.Store.Invalidate(api.KindLabel, "")
			ids := append(slices.DeleteFunc(chosen, func(x string) bool { return strings.HasPrefix(x, "new:") }), l.ID)
			return p.labelDiff(ctx, c, v.is.ID, before, ids, l)
		})
		return true
	}
	p.st.push(m)
}

// withCreate appends a "Create label" item when the query names no existing label.
func withCreate(base []kit.PickItem, query string, labels []domain.Label) []kit.PickItem {
	q := strings.TrimSpace(query)
	out := slices.Clone(base)
	if q == "" || slices.ContainsFunc(labels, func(l domain.Label) bool { return strings.EqualFold(l.Name, q) }) {
		return out
	}
	return append(out, kit.PickItem{ID: "new:" + q, Label: "Create label “" + q + "”", Detail: "enter", Tone: ui.ToneSuccess})
}

func (p *Panel) applyLabels(c *app.Ctx, issueID string, before, after []string) {
	after = slices.DeleteFunc(after, func(x string) bool { return strings.HasPrefix(x, "new:") })
	p.mutate(c, "Labels", "", func(ctx context.Context) error { return p.labelDiff(ctx, c, issueID, before, after, domain.Label{}) })
}

// labelDiff attaches/detaches the difference (the store applies each optimistically).
func (p *Panel) labelDiff(ctx context.Context, c *app.Ctx, issueID string, before, after []string, fresh domain.Label) error {
	var errs []error
	for _, id := range after {
		if !slices.Contains(before, id) {
			if err := c.Store.AttachLabel(ctx, issueID, id); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, id := range before {
		if !slices.Contains(after, id) {
			if err := c.Store.DetachLabel(ctx, issueID, id); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func (p *Panel) editParent(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	all, _ := c.Store.Issues()
	desc := descendants(all, v.is.ID)
	items := []kit.PickItem{}
	if v.is.Parent() != "" {
		items = append(items, kit.PickItem{ID: "none", Label: "Remove parent (unlink)", Tone: ui.ToneWarning})
	}
	for _, is := range all {
		if is.ID == v.is.ID || desc[is.ID] {
			continue
		}
		items = append(items, kit.PickItem{ID: is.ID, Label: is.Identifier + "  " + is.Title, Detail: v.q.StatusName(is.Status), Tone: kit.StatusTone(is.Category())})
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Parent issue", "issue", items, false, v.is.Parent()), func(ids []string) {
		if len(ids) != 1 || ids[0] == v.is.Parent() {
			return
		}
		u := api.IssueUpdate{ParentIssueID: api.Clear[string]()}
		if ids[0] != "none" {
			u.ParentIssueID = api.Set(ids[0])
		}
		p.mutate(c, "Parent", "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, v.is.ID, u)
			return err
		})
	}))
}

// descendants returns the ids below root (a parent cannot become its own descendant's child).
func descendants(all []domain.Issue, root string) map[string]bool {
	kids := map[string][]string{}
	for _, is := range all {
		kids[is.Parent()] = append(kids[is.Parent()], is.ID)
	}
	out := map[string]bool{}
	stack := []string{root}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, k := range kids[id] {
			if !out[k] {
				out[k] = true
				stack = append(stack, k)
			}
		}
	}
	return out
}

func (p *Panel) editStage(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok || v.is.Parent() == "" {
		c.Toast("Stage applies to sub-issues only", "warning")
		return
	}
	sibs, _ := c.Store.Children(v.is.Parent())
	items := []kit.PickItem{{ID: "none", Label: "No stage", Tone: ui.ToneMuted}}
	for _, n := range stageOptions(sibs) {
		items = append(items, kit.PickItem{ID: strconv.Itoa(n), Label: "Stage " + strconv.Itoa(n)})
	}
	cur := "none"
	if v.is.Stage != nil {
		cur = strconv.Itoa(*v.is.Stage)
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Stage", "stage", items, false, cur), func(ids []string) {
		if len(ids) != 1 || ids[0] == cur {
			return
		}
		u := api.IssueUpdate{Stage: api.Clear[int]()}
		if n, err := strconv.Atoi(ids[0]); err == nil {
			u.Stage = api.Set(n)
		}
		p.mutate(c, "Stage", "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, v.is.ID, u)
			return err
		})
	}))
}

func (p *Panel) editDate(c *app.Ctx, which string) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	cur, title := v.is.DueDate, "Due date"
	if which == "start" {
		cur, title = v.is.StartDate, "Start date"
	}
	init := ""
	if !cur.IsZero() {
		init = cur.Format("2006-01-02")
	}
	p.st.push(newPrompt(title, "YYYY-MM-DD, today, tomorrow, +3d, +2w, fri; empty clears", init, false, func(text string) error {
		d, err := parseDate(text, v.now)
		if err != nil {
			return err
		}
		val := api.Clear[string]()
		if d != "" {
			val = api.Set(d)
		}
		u := api.IssueUpdate{DueDate: val}
		if which == "start" {
			u = api.IssueUpdate{StartDate: val}
		}
		other := v.is.StartDate
		if which == "start" {
			other = v.is.DueDate
		}
		if d != "" && !other.IsZero() && ((which == "due" && d < other.Format("2006-01-02")) || (which == "start" && d > other.Format("2006-01-02"))) {
			c.Toast("Start date is after the due date", "warning")
		}
		p.mutate(c, title, "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, v.is.ID, u)
			return err
		})
		return nil
	}))
}

func (p *Panel) editTitle(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.st.push(newPrompt("Rename "+v.is.Identifier, "", v.is.Title, false, func(text string) error {
		t := strings.TrimSpace(text)
		if t == "" {
			return errors.New("the title cannot be empty")
		}
		if t == v.is.Title {
			return nil
		}
		rev := v.is.Revision
		p.mutate(c, "Rename", "", func(ctx context.Context) error {
			_, err := c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{Title: &t, ExpectedRevision: &rev})
			if errors.Is(err, api.ErrConflict) {
				return errors.New("someone else changed the issue meanwhile (revision conflict); reopen and retry")
			}
			return err
		})
		return nil
	}))
}

// ---- description: in-app editor or $EDITOR; PUT {description, description_base} ----

const collabNote = "Saving replaces the description through the API (merged server-side with description_base). If someone has the issue open in the web app's live editor, their in-flight edits may be affected."

func (p *Panel) editDescription(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	base := v.is.Desc()
	save := func(text string) { p.saveDescription(c, v.is.ID, base, text) }
	m := newText("Description · "+v.is.Identifier, collabNote, base, save)
	if ed := editorCmd(); ed != "" {
		m.extra = []app.Hint{{Keys: "ctrl+o", What: "$EDITOR"}}
		m.onKey = func(k tern.Key) bool {
			if !(k.Ctrl && k.Name == "o") {
				return false
			}
			text, err := p.runEditor(c, ed, m.line.String())
			if err != nil {
				c.Errorf("$EDITOR: %v", err)
				return true
			}
			m.line.Set(text)
			return true
		}
	}
	p.st.push(m)
}

func (p *Panel) saveDescription(c *app.Ctx, id, base, text string) {
	if text == base {
		return
	}
	p.mutate(c, "Description", "Description saved", func(ctx context.Context) error {
		_, err := c.Store.UpdateIssue(ctx, id, api.IssueUpdate{Description: &text, DescriptionBase: &base})
		return err
	})
}

func editorCmd() string {
	if e := os.Getenv("VISUAL"); e != "" {
		return e
	}
	return os.Getenv("EDITOR")
}

// runEditor writes text to a temp file, hands the pane to $EDITOR (Ctx.Suspend) and reads it back.
func (p *Panel) runEditor(c *app.Ctx, editor, text string) (string, error) {
	f, err := os.CreateTemp("", "tern-multica-*.md")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err := f.WriteString(text); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	err = c.Suspend(func() error {
		args := strings.Fields(editor)
		cmd := exec.Command(args[0], append(args[1:], f.Name())...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	})
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(f.Name())
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}

// ---- relations ----

// resolveIdent finds an issue by identifier (cache first, then the server).
func (p *Panel) resolveIdent(ctx context.Context, c *app.Ctx, ident string) (domain.Issue, error) {
	ident = strings.ToUpper(strings.TrimSpace(ident))
	if ident == "" {
		return domain.Issue{}, errors.New("type an identifier like NW-12")
	}
	all, _ := c.Store.Issues()
	for _, is := range all {
		if strings.EqualFold(is.Identifier, ident) {
			return is, nil
		}
	}
	is, err := c.Store.Client().GetIssue(ctx, ident)
	if err != nil {
		return domain.Issue{}, fmt.Errorf("%s: %s", ident, errText(err))
	}
	return is, nil
}

func (p *Panel) addRelation(c *app.Ctx, kind string) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	title := map[string]string{"add-blocked": v.is.Identifier + " is blocked by…", "add-blocking": v.is.Identifier + " is blocking…", "mark-dup": "Mark " + v.is.Identifier + " as a duplicate of…"}[kind]
	help := "issue identifier, e.g. NW-12"
	if kind == "mark-dup" {
		help += " (this issue becomes cancelled)"
	}
	p.st.push(newPrompt(title, help, "", false, func(text string) error {
		if strings.TrimSpace(text) == "" {
			return errors.New("type an identifier like NW-12")
		}
		if strings.EqualFold(strings.TrimSpace(text), v.is.Identifier) {
			return errors.New("an issue cannot relate to itself")
		}
		p.mutate(c, "Relation", "", func(ctx context.Context) error {
			other, err := p.resolveIdent(ctx, c, text)
			if err != nil {
				return err
			}
			switch kind {
			case "add-blocked":
				_, err = c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{BlockedBy: []string{other.ID}})
			case "add-blocking":
				_, err = c.Store.UpdateIssue(ctx, other.ID, api.IssueUpdate{BlockedBy: []string{v.is.ID}})
				c.Store.Invalidate(api.KindIssue, v.is.ID)
			case "mark-dup":
				cancelled := "cancelled"
				_, err = c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{Status: &cancelled, DuplicateOfIssueID: &other.ID})
			}
			return err
		})
		return nil
	}))
}

func (p *Panel) removeBlocker(c *app.Ctx, ref domain.IssueBlocker) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.mutate(c, "Remove blocker", "", func(ctx context.Context) error {
		_, err := c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{RemoveBlockedBy: []string{ref.ID}})
		return err
	})
}

func (p *Panel) removeBlocking(c *app.Ctx, ref domain.IssueBlocker) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.mutate(c, "Remove blocking", "", func(ctx context.Context) error {
		_, err := c.Store.UpdateIssue(ctx, ref.ID, api.IssueUpdate{RemoveBlockedBy: []string{v.is.ID}})
		c.Store.Invalidate(api.KindIssue, v.is.ID)
		return err
	})
}

// unmarkDuplicateOf unmarks another issue that was marked a duplicate of this one (it reopens to todo).
func (p *Panel) unmarkDuplicateOf(c *app.Ctx, ref domain.IssueBlocker) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.mutate(c, "Unmark duplicate", ref.Identifier+" is no longer a duplicate", func(ctx context.Context) error {
		_, err := c.Store.UpdateIssue(ctx, ref.ID, api.IssueUpdate{Status: new("todo")})
		c.Store.Invalidate(api.KindIssue, v.is.ID) // refetch this issue's duplicates list
		return err
	})
}

// unmarkDuplicate reopens the issue to todo (the web's unmark; the server clears duplicate_of).
func (p *Panel) unmarkDuplicate(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	todo := "todo"
	p.mutate(c, "Unmark duplicate", "", func(ctx context.Context) error {
		_, err := c.Store.UpdateIssue(ctx, v.is.ID, api.IssueUpdate{Status: &todo})
		return err
	})
}

func (p *Panel) relationMenu(c *app.Ctx, ref domain.IssueRef, remove func(*app.Ctx)) {
	opts := []option{{ID: "open", Label: "Open " + ref.Identifier}}
	if remove != nil {
		opts = append(opts, option{ID: "remove", Label: "Remove relation", Tone: ui.ToneError})
	}
	opts = append(opts, option{ID: "cancel", Label: "Cancel"})
	p.st.push(newChoice(&p.st, ref.Identifier+" "+kit.Trunc(ref.Title, 50), "", "", opts, func(id string) {
		switch id {
		case "open":
			p.drill(c, ref.Identifier)
		case "remove":
			remove(c)
		}
	}))
}

func (p *Panel) duplicates(c *app.Ctx, v view) []domain.Issue {
	d, _ := c.Store.Duplicates(v.is.ID)
	return d.Duplicates
}

// ---- pull requests ----

func (p *Panel) prMenu(c *app.Ctx, pr domain.PullRequest) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.st.push(newChoice(&p.st, fmt.Sprintf("#%d %s", pr.Number, kit.Trunc(pr.Title, 50)), pr.HTMLURL, "",
		[]option{{ID: "unlink", Label: "Unlink from " + v.is.Identifier, Tone: ui.ToneError}, {ID: "cancel", Label: "Cancel"}},
		func(id string) {
			if id != "unlink" {
				return
			}
			p.mutate(c, "Unlink PR", "Pull request unlinked", func(ctx context.Context) error {
				err := c.Store.Client().UnlinkPullRequest(ctx, v.is.ID, pr.ID)
				c.Store.Invalidate(api.KindPR, v.is.ID)
				return err
			})
		}))
}

func (p *Panel) linkPR(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	p.st.push(newPrompt("Link a pull request", "GitHub PR URL, e.g. https://github.com/org/repo/pull/12", "", false, func(text string) error {
		u := strings.TrimSpace(text)
		if !validURL(u) || !strings.Contains(u, "/pull/") {
			return errors.New("paste a pull request URL (…/pull/<number>)")
		}
		p.mutate(c, "Link PR", "Pull request linked", func(ctx context.Context) error {
			_, err := c.Store.Client().LinkPullRequest(ctx, v.is.ID, u)
			c.Store.Invalidate(api.KindPR, v.is.ID)
			return err
		})
		return nil
	}))
}

func (p *Panel) toggleAutoComplete(c *app.Ctx, ac domain.PRAutoComplete) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	if !ac.WorkspaceEnabled {
		c.Toast("PR auto-complete is off for the workspace", "warning")
		return
	}
	enable := ac.IssueDisabled
	p.mutate(c, "PR auto-complete", "", func(ctx context.Context) error {
		_, err := c.Store.Client().SetPRAutoComplete(ctx, v.is.ID, enable)
		c.Store.Invalidate(api.KindPR, v.is.ID)
		return err
	})
}

// ---- attachments ----

func (p *Panel) freshURL(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.fresh[id]
	return s, ok && s != ""
}

// refreshAttachment fetches a freshly signed download URL (signed URLs expire) and shows it.
func (p *Panel) refreshAttachment(c *app.Ctx, a domain.Attachment) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		fresh, err := c.Store.Client().GetAttachment(ctx, a.ID)
		if err != nil {
			c.Errorf("Download link for %s: %s", a.Filename, errText(err))
			return
		}
		p.mu.Lock()
		p.fresh[a.ID] = fresh.DownloadURL
		p.mu.Unlock()
		c.Redraw()
		c.Toast("Fresh download link for "+a.Filename+" (click it)", "success")
	}()
}

// ---- subscribers ----

func (p *Panel) subscribers(c *app.Ctx, v view) ([]domain.Subscriber, error, bool) {
	subs, st := c.Store.Subscribers(v.is.ID)
	return subs, st.Err, st.Loaded
}

func (p *Panel) setSubscribed(c *app.Ctx, v view, on bool) {
	msg := "Unsubscribed"
	if on {
		msg = "Subscribed"
	}
	p.mutate(c, msg, msg+" to "+v.is.Identifier, func(ctx context.Context) error { return c.Store.SetSubscribed(ctx, v.is.ID, on) })
}

// ---- custom properties: one editor per type ----

func (p *Panel) editProperty(c *app.Ctx, def domain.PropertyDef) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	raw := v.is.Properties[def.ID]
	set := func(val any) {
		p.mutate(c, def.Name, "", func(ctx context.Context) error { return c.Store.SetProperty(ctx, v.is.ID, def.ID, val) })
	}
	switch def.Type {
	case domain.PropCheckbox:
		cur := string(raw) == "true"
		set(!cur)
	case domain.PropSelect, domain.PropMultiSelect:
		items := []kit.PickItem{}
		multi := def.Type == domain.PropMultiSelect
		if !multi {
			items = append(items, kit.PickItem{ID: "", Label: "None (clear)", Tone: ui.ToneMuted})
		}
		for _, o := range def.Config.Options {
			items = append(items, kit.PickItem{ID: o.ID, Label: o.Name})
		}
		p.st.push(newPick(&p.st, kit.OpenPick(def.Name, "option", items, multi, propStrings(raw)...), func(ids []string) {
			switch {
			case multi && len(ids) == 0:
				set(nil)
			case multi:
				set(ids)
			case len(ids) == 1 && ids[0] == "":
				set(nil)
			case len(ids) == 1:
				set(ids[0])
			}
		}))
	case domain.PropActor, domain.PropMultiActor:
		multi := def.Type == domain.PropMultiActor
		items := []kit.PickItem{}
		if !multi {
			items = append(items, kit.PickItem{ID: "", Label: "None (clear)", Tone: ui.ToneMuted})
		}
		items = append(items, AssigneeItems(c)[1:]...)
		p.st.push(newPick(&p.st, kit.OpenPick(def.Name, "person", items, multi, propStrings(raw)...), func(ids []string) {
			switch {
			case multi && len(ids) == 0:
				set(nil)
			case multi:
				set(ids)
			case len(ids) == 1 && ids[0] == "":
				set(nil)
			case len(ids) == 1:
				set(ids[0])
			}
		}))
	default: // text, number, url, date, multi_text, multi_url
		multi := def.Type == domain.PropMultiText || def.Type == domain.PropMultiURL
		init := strings.Join(propStrings(raw), "\n")
		if def.Type == domain.PropNumber && len(raw) > 0 && string(raw) != "null" {
			init = string(raw)
		}
		help := map[string]string{domain.PropNumber: "a number", domain.PropURL: "https://…", domain.PropDate: "YYYY-MM-DD, today, +3d…",
			domain.PropMultiText: "one value per line (shift+enter)", domain.PropMultiURL: "one URL per line (shift+enter)", domain.PropText: "text"}[def.Type]
		p.st.push(newPrompt(def.Name, help+"; empty clears", init, multi, func(text string) error {
			val, err := propParse(def.Type, text, v.now)
			if err != nil {
				return err
			}
			set(val)
			return nil
		}))
	}
}

// ---- sub-issue creation (create form with the parent's defaults) ----

func (p *Panel) newSubIssue(c *app.Ctx) {
	v, ok := p.load(c)
	if !ok {
		return
	}
	// sub-issue defaults (K/issues/sub-issue-create.ts): parent, its project, and its assignee when set
	d := CreateDefaults{ParentID: v.is.ID, ProjectID: v.is.Project()}
	if typ, id := v.is.Assignee(); typ != "" {
		d.AssigneeType, d.AssigneeID = typ, id
	}
	f := OpenCreate(c, d)
	f.OnCreated = func(is domain.Issue) { c.Toast("Created "+is.Identifier+" under "+v.is.Identifier, "success") }
	p.st.push(&formModal{f: f, c: c})
}

// formModal adapts a CreateForm to the panel's modal stack (c: for the form's legend, which reads the
// property rows).
type formModal struct {
	f *CreateForm
	c *app.Ctx
}

func (m *formModal) key(c *app.Ctx, k tern.Key) bool {
	m.f.Key(c, k)
	return !m.f.Open()
}
func (m *formModal) overlay(c *app.Ctx, sz app.Size) tern.Element { return m.f.Overlay(c, sz) }
func (m *formModal) hints() []app.Hint                            { return m.f.Hints(m.c) }
func (m *formModal) finished() bool                               { return !m.f.Open() }

// ---- sections ----

func (p *Panel) jumpSections(c *app.Ctx) {
	items := make([]kit.PickItem, len(p.order))
	for i, s := range p.order {
		items[i] = kit.PickItem{ID: s, Label: sectionTitle[s], Detail: strconv.Itoa(i + 1)}
	}
	p.st.push(newPick(&p.st, kit.OpenPick("Go to section", "section", items, false, p.focus), func(ids []string) {
		if len(ids) == 1 {
			p.jump(ids[0])
		}
	}))
}
