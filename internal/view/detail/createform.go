package detail

// The create-issue form (manual mode with every field, agent-mode quick-create, 409 duplicate handling,
// "create more"). Other views use it through package create (create.Open); it lives here because the
// panel's "new sub-issue" uses it too and both share the editors in this package.

import (
	"context"
	"encoding/json"
	"fmt"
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

// CreateDefaults pre-fill the form (board column, project page, parent issue...). Empty fields use the
// web defaults (status todo, priority none). Dates are YYYY-MM-DD. Properties map property id → value
// in SetIssueProperty's shape.
type CreateDefaults struct {
	Title, Description       string
	Status, Priority         string
	AssigneeType, AssigneeID string
	ProjectID, ParentID      string
	Stage                    *int
	LabelIDs                 []string
	StartDate, DueDate       string
	Properties               map[string]any
}

// CreateForm is a modal create-issue form. Hosts render Overlay (or Render inline), route keys to Key
// while Capturing, and show Hints.
type CreateForm struct {
	// OnCreated runs after each successful create (manual mode), from a background goroutine.
	OnCreated func(domain.Issue)
	// OnOpenIssue, when set, opens an existing issue (the 409 duplicate's "view existing"); otherwise the
	// form asks the app to navigate (c.Navigate("", ident)).
	OnOpenIssue func(ident string)

	v       CreateDefaults
	agent   bool // agent mode (quick-create)
	open    bool
	more    bool // keep open after create
	row     int
	title   *kit.Line
	desc    *kit.Line
	st      stack
	err     string
	busy    bool
	armed   bool // esc once on a dirty form
	mu      sync.Mutex
	hint    string // run hint (server preview)
	hintFor string
	created []string // identifiers created in this session (create more)
}

// OpenCreate starts a form with defaults.
func OpenCreate(c *app.Ctx, d CreateDefaults) *CreateForm {
	if d.Status == "" {
		d.Status = "todo"
	}
	if d.Priority == "" {
		d.Priority = string(domain.PriorityNone)
	}
	if d.Properties == nil {
		d.Properties = map[string]any{}
	}
	f := &CreateForm{v: d, open: true, row: 1, title: kit.NewLine(d.Title, false), desc: kit.NewLine(d.Description, true)} // row 1: the title
	f.refreshHint(c)
	return f
}

// Open reports whether the form is showing (nil-safe).
func (f *CreateForm) Open() bool { return f != nil && f.open }

// Capturing is true while the form is open (it owns every key).
func (f *CreateForm) Capturing() bool { return f.Open() }

// Close hides the form.
func (f *CreateForm) Close() { f.open = false }

// row ids in order for the current mode
func (f *CreateForm) rows(c *app.Ctx) []string {
	if f.agent {
		return []string{"mode", "agent", "prompt", "priority", "due", "project", "parent", "submit"}
	}
	r := []string{"mode", "title", "desc", "status", "priority", "assignee", "project", "labels", "parent"}
	if f.v.ParentID != "" {
		r = append(r, "stage")
	}
	r = append(r, "start", "due")
	if c != nil {
		defs, _ := c.Store.Properties()
		for _, d := range defs {
			if !d.Archived && propKnown(d.Type) {
				r = append(r, "prop:"+d.ID)
			}
		}
	}
	return append(r, "more", "submit")
}

func (f *CreateForm) cur(c *app.Ctx) string {
	r := f.rows(c)
	f.row = clampMove(f.row, len(r), 0)
	return r[f.row]
}

func (f *CreateForm) dirty() bool {
	return !f.title.Empty() || !f.desc.Empty()
}

// Key handles a key; it always reports true while open.
func (f *CreateForm) Key(c *app.Ctx, k tern.Key) bool {
	if !f.Open() {
		return false
	}
	defer c.Redraw()
	if f.st.feed(c, k) {
		return true
	}
	rows := f.rows(c)
	row := f.cur(c)
	switch {
	case (k.Ctrl && (k.Name == "s" || k.Name == "enter")) || (k.Meta && k.Name == "enter"):
		f.submit(c)
		return true
	case k.Name == "escape":
		if f.dirty() && !f.armed {
			f.armed = true
			return true
		}
		f.open = false
		return true
	case k.Name == "tab" && !k.Shift, k.Name == "down" && row != "desc" && row != "prompt", k.Name == "right" && chipRow(row):
		f.row = clampMove(f.row, len(rows), 1)
		f.armed = false
		return true
	case k.Name == "tab" && k.Shift, k.Name == "up" && row != "desc" && row != "prompt", k.Name == "left" && chipRow(row):
		f.row = clampMove(f.row, len(rows), -1)
		f.armed = false
		return true
	}
	f.armed = false
	switch row {
	case "title":
		switch f.title.Key(k) {
		case kit.Submitted:
			f.submit(c)
		case kit.Edited:
			f.err = ""
		}
		return true
	case "desc", "prompt":
		if k.Name == "enter" && !k.Ctrl {
			k.Shift = true
		}
		if k.Name == "down" || k.Name == "up" {
			f.row = clampMove(f.row, len(rows), map[bool]int{true: 1, false: -1}[k.Name == "down"])
			return true
		}
		f.desc.Key(k)
		return true
	}
	switch k.Name {
	case "enter", "space":
		f.activate(c, row)
	case "backspace", "delete":
		f.clear(c, row)
	}
	return true
}

func (f *CreateForm) clear(c *app.Ctx, row string) {
	switch {
	case row == "assignee" || row == "agent":
		f.v.AssigneeType, f.v.AssigneeID = "", ""
	case row == "project":
		f.v.ProjectID = ""
	case row == "labels":
		f.v.LabelIDs = nil
	case row == "parent":
		f.v.ParentID, f.v.Stage = "", nil
	case row == "stage":
		f.v.Stage = nil
	case row == "start":
		f.v.StartDate = ""
	case row == "due":
		f.v.DueDate = ""
	case strings.HasPrefix(row, "prop:"):
		delete(f.v.Properties, row[5:])
	}
	f.refreshHint(c)
}

// activate opens the row's editor.
func (f *CreateForm) activate(c *app.Ctx, row string) {
	q := c.Store.QueryContext()
	pick := func(title, noun string, items []kit.PickItem, multi bool, cur []string, then func([]string)) {
		f.st.push(newPick(&f.st, kit.OpenPick(title, noun, items, multi, cur...), func(ids []string) { then(ids); f.refreshHint(c) }))
	}
	switch {
	case row == "mode":
		f.agent = !f.agent
		f.row, f.err = 0, "" // the other mode validates other fields
		if f.agent && f.v.AssigneeType == domain.ActorMember {
			f.v.AssigneeType, f.v.AssigneeID = "", ""
		}
	case row == "status":
		wfs, _ := c.Store.Workflows()
		var items []kit.PickItem
		for _, k := range statusOptions(q, wfs, q.Projects[f.v.ProjectID], "") {
			items = append(items, kit.PickItem{ID: k, Label: q.StatusName(k), Tone: kit.StatusDot(webCategory(statusCategory(q, k), k))})
		}
		pick("Status", "status", items, false, []string{f.v.Status}, func(ids []string) {
			if len(ids) == 1 {
				f.v.Status = ids[0]
			}
		})
	case row == "priority":
		items := make([]kit.PickItem, len(domain.Priorities))
		for i, pr := range domain.Priorities {
			items[i] = kit.PickItem{ID: string(pr), Label: priorityName(pr), Tone: kit.PriorityDot(pr)}
		}
		pick("Priority", "priority", items, false, []string{f.v.Priority}, func(ids []string) {
			if len(ids) == 1 {
				f.v.Priority = ids[0]
			}
		})
	case row == "assignee" || row == "agent":
		items := AssigneeItems(c)
		if row == "agent" {
			items = slices.DeleteFunc(items, func(it kit.PickItem) bool {
				return !strings.HasPrefix(it.ID, "agent:") && !strings.HasPrefix(it.ID, "squad:")
			})
		}
		cur := "none"
		if f.v.AssigneeType != "" {
			cur = f.v.AssigneeType + ":" + f.v.AssigneeID
		}
		pick(map[string]string{"agent": "Agent", "assignee": "Assignee"}[row], "assignee", items, false, []string{cur}, func(ids []string) {
			if len(ids) != 1 {
				return
			}
			if ids[0] == "none" {
				f.v.AssigneeType, f.v.AssigneeID = "", ""
				return
			}
			f.v.AssigneeType, f.v.AssigneeID, _ = strings.Cut(ids[0], ":")
			rememberAssignee(ids[0])
		})
	case row == "project":
		projects, _ := c.Store.Projects()
		items := []kit.PickItem{{ID: "", Label: "No project", Tone: ui.ToneMuted}}
		for _, pr := range projects {
			if pr.ArchivedAt.IsZero() {
				items = append(items, kit.PickItem{ID: pr.ID, Label: pr.Title, Detail: kit.Humanize(pr.Status)})
			}
		}
		pick("Project", "project", items, false, []string{f.v.ProjectID}, func(ids []string) {
			if len(ids) == 1 {
				f.v.ProjectID = ids[0]
				wfs, _ := c.Store.Workflows()
				if opts := statusOptions(q, wfs, q.Projects[f.v.ProjectID], ""); !slices.Contains(opts, f.v.Status) && len(opts) > 0 {
					f.v.Status = opts[0]
				}
			}
		})
	case row == "labels":
		labels, _ := c.Store.Labels()
		base := make([]kit.PickItem, len(labels))
		for i, l := range labels {
			base[i] = kit.PickItem{ID: l.ID, Label: l.Name, Tone: ui.ToneAccent}
		}
		pk := kit.OpenPick("Labels", "label", slices.Clone(base), true, f.v.LabelIDs...)
		m := newPick(&f.st, pk, func(ids []string) {
			f.v.LabelIDs = slices.DeleteFunc(ids, func(x string) bool { return strings.HasPrefix(x, "new:") })
		})
		m.refresh = func(p *kit.Pick) { p.Items = withCreate(base, p.Query.String(), labels) }
		m.enter = func(it kit.PickItem) bool {
			name, ok := strings.CutPrefix(it.ID, "new:")
			if !ok {
				return false
			}
			chosen := slices.DeleteFunc(pk.Chosen(), func(x string) bool { return strings.HasPrefix(x, "new:") })
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				l, err := c.Store.Client().CreateLabel(ctx, name, "")
				if err != nil {
					c.Errorf("Create label failed: %s", errText(err))
					return
				}
				c.Store.Invalidate(api.KindLabel, "")
				f.mu.Lock()
				f.v.LabelIDs = append(chosen, l.ID)
				f.mu.Unlock()
				c.Toast("Label “"+name+"” created", "success")
			}()
			return true
		}
		f.st.push(m)
	case row == "parent":
		all, _ := c.Store.Issues()
		items := []kit.PickItem{{ID: "", Label: "No parent", Tone: ui.ToneMuted}}
		for _, is := range all {
			if !is.Category().Closed() {
				items = append(items, kit.PickItem{ID: is.ID, Label: is.Identifier + "  " + is.Title, Detail: q.StatusName(is.Status), Tone: kit.StatusTone(is.Category())})
			}
		}
		pick("Parent issue", "issue", items, false, []string{f.v.ParentID}, func(ids []string) {
			if len(ids) == 1 && ids[0] != f.v.ParentID {
				f.v.ParentID, f.v.Stage = ids[0], nil
			}
		})
	case row == "stage":
		sibs, _ := c.Store.Children(f.v.ParentID)
		items := []kit.PickItem{{ID: "", Label: "No stage", Tone: ui.ToneMuted}}
		for _, n := range stageOptions(sibs) {
			items = append(items, kit.PickItem{ID: strconv.Itoa(n), Label: "Stage " + strconv.Itoa(n)})
		}
		cur := ""
		if f.v.Stage != nil {
			cur = strconv.Itoa(*f.v.Stage)
		}
		pick("Stage", "stage", items, false, []string{cur}, func(ids []string) {
			if len(ids) == 1 {
				if n, err := strconv.Atoi(ids[0]); err == nil {
					f.v.Stage = &n
				} else {
					f.v.Stage = nil
				}
			}
		})
	case row == "start" || row == "due":
		ptr := &f.v.DueDate
		title := "Due date"
		if row == "start" {
			ptr, title = &f.v.StartDate, "Start date"
		}
		f.st.push(newPrompt(title, "YYYY-MM-DD, today, tomorrow, +3d, +2w, fri; empty clears", *ptr, false, func(text string) error {
			d, err := parseDate(text, c.Store.Now())
			if err != nil {
				return err
			}
			*ptr = d
			return nil
		}))
	case strings.HasPrefix(row, "prop:"):
		f.editProp(c, row[5:])
	case row == "more":
		f.more = !f.more
	case row == "submit":
		f.submit(c)
	}
}

func (f *CreateForm) editProp(c *app.Ctx, id string) {
	defs, _ := c.Store.Properties()
	var def domain.PropertyDef
	for _, d := range defs {
		if d.ID == id {
			def = d
		}
	}
	set := func(v any) {
		if v == nil {
			delete(f.v.Properties, id)
		} else {
			f.v.Properties[id] = v
		}
	}
	raw, _ := json.Marshal(f.v.Properties[id])
	if f.v.Properties[id] == nil {
		raw = nil
	}
	switch def.Type {
	case domain.PropCheckbox:
		b, _ := f.v.Properties[id].(bool)
		set(!b)
	case domain.PropSelect, domain.PropMultiSelect, domain.PropActor, domain.PropMultiActor:
		multi := def.Type == domain.PropMultiSelect || def.Type == domain.PropMultiActor
		var items []kit.PickItem
		if !multi {
			items = append(items, kit.PickItem{ID: "", Label: "None", Tone: ui.ToneMuted})
		}
		if def.Type == domain.PropSelect || def.Type == domain.PropMultiSelect {
			for _, o := range def.Config.Options {
				items = append(items, kit.PickItem{ID: o.ID, Label: o.Name})
			}
		} else {
			items = append(items, AssigneeItems(c)[1:]...)
		}
		f.st.push(newPick(&f.st, kit.OpenPick(def.Name, "option", items, multi, propStrings(raw)...), func(ids []string) {
			switch {
			case multi && len(ids) == 0, !multi && (len(ids) == 0 || ids[0] == ""):
				set(nil)
			case multi:
				set(ids)
			default:
				set(ids[0])
			}
		}))
	default:
		multi := def.Type == domain.PropMultiText || def.Type == domain.PropMultiURL
		init := strings.Join(propStrings(raw), "\n")
		if def.Type == domain.PropNumber && raw != nil {
			init = string(raw)
		}
		f.st.push(newPrompt(def.Name, kit.Humanize(def.Type)+"; empty clears", init, multi, func(text string) error {
			v, err := propParse(def.Type, text, c.Store.Now())
			if err != nil {
				return err
			}
			set(v)
			return nil
		}))
	}
}

// refreshHint asks the server whether creating with this assignee/status starts a run (passive caption,
// as the web's CreateRunHint does).
func (f *CreateForm) refreshHint(c *app.Ctx) {
	typ, id, status := f.v.AssigneeType, f.v.AssigneeID, f.v.Status
	key := typ + ":" + id + ":" + status
	if f.agent || (typ != domain.ActorAgent && typ != domain.ActorSquad) || id == "" {
		f.mu.Lock()
		f.hint, f.hintFor = "", key
		f.mu.Unlock()
		return
	}
	f.mu.Lock()
	if f.hintFor == key {
		f.mu.Unlock()
		return
	}
	f.hintFor, f.hint = key, ""
	f.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req := api.IssueTriggerPreviewRequest{IsCreate: true, AssigneeType: &typ, AssigneeID: &id, Status: &status}
		if f.v.ProjectID != "" {
			pid := f.v.ProjectID
			req.ProjectID = &pid
		}
		pv, err := c.Store.Client().PreviewIssueTrigger(ctx, req)
		q := c.Store.QueryContext()
		hint := ""
		switch {
		case err != nil:
			hint = "Run preview unavailable: " + errText(err)
		case pv.TotalCount == 0:
			hint = "Assigned — won't start working in " + q.StatusName(status) + "."
		case typ == domain.ActorSquad:
			hint = q.ActorName(typ, id) + "'s leader will review it and start assigning work right after creation."
		default:
			agent := id
			if len(pv.Triggers) > 0 {
				agent = pv.Triggers[0].AgentID
			}
			hint = q.ActorName(domain.ActorAgent, agent) + " will start working right after creation."
		}
		f.mu.Lock()
		if f.hintFor == key {
			f.hint = hint
		}
		f.mu.Unlock()
		c.Redraw()
	}()
}

func (f *CreateForm) willStart() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Contains(f.hint, "will start") || strings.Contains(f.hint, "will review")
}

// submit validates and creates (manual) or quick-creates (agent mode).
func (f *CreateForm) submit(c *app.Ctx) {
	if f.busy {
		return
	}
	if f.agent {
		f.quickCreate(c)
		return
	}
	if f.title.Empty() {
		f.err = "Enter a title to create"
		f.row = 1
		return
	}
	if f.v.StartDate != "" && f.v.DueDate != "" && f.v.StartDate > f.v.DueDate {
		f.err = "The start date is after the due date"
		return
	}
	if f.willStart() && f.v.Status != "backlog" {
		q := c.Store.QueryContext()
		name := q.ActorName(f.v.AssigneeType, f.v.AssigneeID)
		f.st.push(newChoice(&f.st, "Confirm assignment?", "Assign this issue to "+name+". They'll start right away if the run conditions are met.\n\n“Don't start yet” creates it in Backlog, where assigned runs never start.", ui.ToneWarning,
			[]option{{ID: "start", Label: "Create and start", Tone: ui.ToneAccent},
				{ID: "park", Label: "Don't start yet", Detail: "create in Backlog"},
				{ID: "cancel", Label: "Cancel"}},
			func(id string) {
				switch id {
				case "start":
					f.create(c, false, "")
				case "park":
					f.create(c, false, "backlog")
				}
			}))
		return
	}
	f.create(c, false, "")
}

func (f *CreateForm) request(allowDup bool, status string) api.CreateIssueRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	req := api.CreateIssueRequest{Title: strings.TrimSpace(f.title.String()), Status: f.v.Status, Priority: f.v.Priority, AllowDup: allowDup}
	if status != "" {
		req.Status = status
	}
	opt := func(s string) *string {
		if s == "" {
			return nil
		}
		return &s
	}
	if d := strings.TrimSpace(f.desc.String()); d != "" {
		req.Description = &d
	}
	if f.v.AssigneeType != "" && f.v.AssigneeID != "" {
		req.AssigneeType, req.AssigneeID = opt(f.v.AssigneeType), opt(f.v.AssigneeID)
	}
	req.ProjectID, req.ParentIssueID = opt(f.v.ProjectID), opt(f.v.ParentID)
	req.StartDate, req.DueDate = opt(f.v.StartDate), opt(f.v.DueDate)
	if f.v.ParentID != "" {
		req.Stage = f.v.Stage
	}
	req.LabelIDs = slices.Clone(f.v.LabelIDs)
	if len(f.v.Properties) > 0 {
		req.Properties = map[string]json.RawMessage{}
		for k, v := range f.v.Properties {
			b, _ := json.Marshal(v)
			req.Properties[k] = b
		}
	}
	return req
}

func (f *CreateForm) create(c *app.Ctx, allowDup bool, status string) {
	req := f.request(allowDup, status)
	f.busy, f.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		is, err := c.Store.CreateIssue(ctx, req)
		f.busy = false
		defer c.Redraw()
		if dup, ok := api.DuplicateIssue(err); ok {
			f.duplicate(c, dup, status)
			return
		}
		if err != nil {
			f.err = "Failed to create issue: " + errText(err)
			return
		}
		f.created = append(f.created, is.Identifier)
		c.Toast("Created "+is.Identifier, "success")
		if f.OnCreated != nil {
			f.OnCreated(is)
		}
		if f.more {
			f.title.Clear()
			f.desc.Clear()
			f.row = 1
		} else {
			f.open = false
		}
	}()
}

// duplicate offers what the web's duplicate toast offers, plus "create anyway" (allow_duplicate).
func (f *CreateForm) duplicate(c *app.Ctx, dup domain.Issue, status string) {
	q := c.Store.QueryContext()
	f.st.push(newChoice(&f.st, "Duplicate issue", fmt.Sprintf("An active issue with this title already exists: %s – %s (%s).", dup.Identifier, dup.Title, q.StatusName(dup.Status)), ui.ToneWarning,
		[]option{{ID: "view", Label: "View existing issue " + dup.Identifier}, {ID: "anyway", Label: "Create anyway", Detail: "allow_duplicate"}, {ID: "back", Label: "Back to the form"}},
		func(id string) {
			switch id {
			case "view":
				f.open = false
				if f.OnOpenIssue != nil {
					f.OnOpenIssue(dup.Identifier)
				} else {
					c.Navigate("", dup.Identifier)
				}
			case "anyway":
				f.create(c, true, status)
			}
		}))
}

// quickCreate is agent mode: POST /api/issues/quick-create; the agent files the issue in its run.
func (f *CreateForm) quickCreate(c *app.Ctx) {
	if f.v.AssigneeType != domain.ActorAgent && f.v.AssigneeType != domain.ActorSquad {
		f.err = "Pick an agent or squad"
		f.row = 1
		return
	}
	prompt := strings.TrimSpace(f.desc.String())
	if prompt == "" {
		f.err = "Describe the issue for the agent"
		f.row = 2
		return
	}
	req := api.QuickCreateRequest{Prompt: prompt, ProjectID: f.v.ProjectID, ParentIssueID: f.v.ParentID, DueDate: f.v.DueDate}
	if f.v.Priority != string(domain.PriorityNone) {
		req.Priority = f.v.Priority
	}
	if f.v.AssigneeType == domain.ActorAgent {
		req.AgentID = f.v.AssigneeID
	} else {
		req.SquadID = f.v.AssigneeID
	}
	f.busy, f.err = true, ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		task, err := c.Store.Client().QuickCreate(ctx, req)
		f.busy = false
		defer c.Redraw()
		if err != nil {
			f.err = "Quick create failed: " + errText(err)
			return
		}
		name := c.Store.QueryContext().ActorName(f.v.AssigneeType, f.v.AssigneeID)
		c.Toast(name+" is filing the issue (run "+shortID(task)+")", "success")
		if f.more {
			f.desc.Clear()
		} else {
			f.open = false
		}
	}()
}

// ---- rendering ----

// Overlay is the form as the web's new-issue modal (or its open picker / dialog on top).
func (f *CreateForm) Overlay(c *app.Ctx, sz app.Size) tern.Element {
	if !f.Open() {
		return nil
	}
	if m := f.st.top(); m != nil {
		return m.overlay(c, sz)
	}
	size := ui.SizeMD // the web's modal is ~600 px
	if sz.Density == app.Compact {
		size = ui.SizeFull
	}
	ws, _ := c.Store.Workspace()
	where := ws.Name
	if where == "" {
		where = "Workspace"
	}
	head := "New issue"
	if f.agent {
		head = "Create with agent"
	} else if f.v.ParentID != "" {
		if is, _ := c.Store.Issue(f.v.ParentID); is.Identifier != "" {
			head = "New sub-issue of " + is.Identifier
		}
	}
	spans := []ui.Span{kit.Muted(where + "  ›  "), kit.Sp(head, "")}
	if n := len(f.created); n > 0 {
		spans = append(spans, kit.Muted("  ·  created "+strings.Join(f.created, ", ")))
	}
	return ui.Overlay{Common: ui.Common{Key: "create", Role: "mc.cf.modal"}, Modal: true, Anchor: ui.AnchorCenter, Size: size,
		Head: ui.Spans(spans...), Children: []tern.Element{f.Render(c, sz)}}
}

// Render is the form body for inline embedding or the modal: a large title field, the description, a row
// of property chips (status, priority, assignee, project, labels, parent, dates, custom properties) and
// the footer (switch mode, create another, create). The keyboard walks the same order (tab/↑↓, ←→ on
// the chips); the focused chip carries a ring.
func (f *CreateForm) Render(c *app.Ctx, sz app.Size) tern.Element {
	if !f.Open() {
		return nil
	}
	q := c.Store.QueryContext()
	rows := f.rows(c)
	cur := f.cur(c)
	at := func(row string) func() { return func() { f.row = slices.Index(rows, row) } }
	chipBox := func(id, title string, kids ...tern.Element) ui.Row {
		r := ui.Row{Common: ui.Common{Key: id, Role: "mc.cf.chip", Title: title + " (enter edits, ⌫ clears)", OnClick: func(*tern.Action) {
			f.row = slices.Index(rows, id)
			f.activate(c, id)
			c.Redraw()
		}}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: kids}
		if id == cur {
			r.Mark = kit.MarkCursor
		}
		return r
	}
	chip := func(id, title string, lead tern.Element, text string, empty bool) tern.Element {
		role := "mc.cf.chiptext"
		if empty {
			role = "mc.cf.chipempty"
		}
		return chipBox(id, title, lead, ui.Text{Common: ui.Common{Key: "t", Role: role}, Text: text, Lines: 1, Truncate: ui.TruncateEnd})
	}
	icon := func(name ui.IconName) tern.Element {
		return ui.Icon{Common: ui.Common{Key: "i", Role: "mc.cf.icon"}, Name: name}
	}
	var kids, chips []tern.Element
	defs, _ := c.Store.Properties()
	for _, r := range rows {
		switch {
		case r == "mode", r == "more", r == "submit":
			// the footer draws these
		case r == "title":
			kids = append(kids, f.field(c, "w-title", "mc.cf.title", cur == r, f.title, "Issue title", at(r)))
		case r == "desc" || r == "prompt":
			ph := "Add description…"
			if r == "prompt" {
				ph = "Describe what you need in a line or two; the agent files the issue"
			}
			kids = append(kids, f.field(c, "w-desc", "mc.cf.desc", cur == r, f.desc, ph, at(r)))
		case r == "status":
			cat := webCategory(statusCategory(q, f.v.Status), f.v.Status)
			chips = append(chips, chip(r, "Status", kit.StatusIcon(cat, ui.SizeSM), q.StatusName(f.v.Status), false))
		case r == "priority":
			pr := domain.Priority(f.v.Priority)
			chips = append(chips, chip(r, "Priority", kit.PriorityIcon(pr, ui.SizeSM), priorityName(pr), pr == "" || pr == domain.PriorityNone))
		case r == "assignee" || r == "agent":
			label := map[string]string{"assignee": "Assignee", "agent": "Agent"}[r]
			if f.v.AssigneeType == "" {
				chips = append(chips, chip(r, label, icon("user"), label, true))
			} else {
				name := q.ActorName(f.v.AssigneeType, f.v.AssigneeID)
				chips = append(chips, chip(r, label, kit.Avatar(name, f.v.AssigneeType, ui.SizeXS), name, false))
			}
		case r == "project":
			if pr := q.Projects[f.v.ProjectID]; pr != nil {
				chips = append(chips, chip(r, "Project", icon("folder"), pr.Title, false))
			} else {
				chips = append(chips, chip(r, "Project", icon("folder"), "No project", true))
			}
		case r == "labels":
			if len(f.v.LabelIDs) == 0 {
				chips = append(chips, chip(r, "Labels", icon("tag"), "Labels", true))
				continue
			}
			var ls []domain.Label
			for _, id := range f.v.LabelIDs {
				if l := q.Labels[id]; l != nil {
					ls = append(ls, *l)
				} else {
					ls = append(ls, domain.Label{ID: id, Name: id})
				}
			}
			chips = append(chips, chipBox(r, "Labels", append([]tern.Element{icon("tag")}, kit.LabelChips(ls, 3)...)...))
		case r == "parent":
			if f.v.ParentID == "" {
				chips = append(chips, chip(r, "Parent issue", icon("tree"), "Parent", true))
			} else if is, _ := c.Store.Issue(f.v.ParentID); is.ID != "" {
				chips = append(chips, chip(r, "Parent issue: "+is.Title, icon("tree"), is.Identifier, false))
			} else {
				chips = append(chips, chip(r, "Parent issue", icon("tree"), shortID(f.v.ParentID), false))
			}
		case r == "stage":
			if f.v.Stage == nil {
				chips = append(chips, chip(r, "Stage", icon("layers"), "Stage", true))
			} else {
				chips = append(chips, chip(r, "Stage", icon("layers"), "Stage "+strconv.Itoa(*f.v.Stage), false))
			}
		case r == "start" || r == "due":
			val, label := f.v.DueDate, "Due date"
			if r == "start" {
				val, label = f.v.StartDate, "Start date"
			}
			if val == "" {
				chips = append(chips, chip(r, label, icon("clock"), label, true))
			} else {
				chips = append(chips, chip(r, label, icon("clock"), label+" "+shortDay(val, c.Store.Now()), false))
			}
		case strings.HasPrefix(r, "prop:"):
			for i := range defs {
				if defs[i].ID == r[5:] {
					var raw json.RawMessage
					if v, ok := f.v.Properties[defs[i].ID]; ok {
						raw, _ = json.Marshal(v)
					}
					if val := propDisplay(q, &defs[i], raw); val == "—" {
						chips = append(chips, chip(r, defs[i].Name, icon("hash"), defs[i].Name, true))
					} else {
						chips = append(chips, chip(r, defs[i].Name, icon("hash"), defs[i].Name+": "+val, false))
					}
				}
			}
		}
	}
	kids = append(kids, ui.Row{Common: ui.Common{Key: "chips", Role: "mc.cf.chips"}, Gap: ui.GapXS, Align: ui.AlignCenter, Wrap: true, Children: chips})
	f.mu.Lock()
	hint := f.hint
	f.mu.Unlock()
	if hint != "" {
		kids = append(kids, ui.Row{Common: ui.Common{Key: "hint", Role: "mc.cf.note"}, Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
			icon("sparkle"), ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: hint, Wrap: ui.WrapWord}}})
	}
	if f.err != "" {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "err", Tone: ui.ToneError}, Spans: []ui.Span{kit.Sp(f.err, "error")}, Wrap: ui.WrapWord})
	}
	if f.armed {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "armed"}, Spans: []ui.Span{kit.Sp("Unsaved draft: esc again discards it.", "warning")}})
	}
	kids = append(kids, f.footer(c, cur))
	return ui.Col{Common: ui.Common{Key: "form", Role: "mc.cf.form"}, Gap: ui.GapSM, Children: kids}
}

// footer is the modal's bottom bar: switch manual/agent on the left, "Create another" and the primary
// action on the right.
func (f *CreateForm) footer(c *app.Ctx, cur string) tern.Element {
	mode := "Switch to agent"
	if f.agent {
		mode = "Switch to manual"
	}
	sw := ui.Button{Common: ui.Common{Key: "mode", Title: "Toggle manual / agent (enter or space here)", OnClick: func(*tern.Action) { f.activate(c, "mode"); c.Redraw() }},
		Text: mode, Icon: "swap", Variant: ui.ButtonQuiet, Size: ui.SizeSM, On: cur == "mode"}
	label := "Create issue"
	if f.agent {
		label = "Ask agent"
	}
	right := []tern.Element{}
	if !f.agent {
		more := ui.Row{Common: ui.Common{Key: "more", Role: "mc.cf.more", Title: "Keep the form open after creating (space)", OnClick: func(*tern.Action) { f.more = !f.more; c.Redraw() }},
			Gap: ui.GapXS, Align: ui.AlignCenter, Children: []tern.Element{
				ui.Switch{Common: ui.Common{Key: "sw"}, On: f.more, Variant: ui.SwitchCompact},
				ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption}, Text: "Create another", Lines: 1}}}
		if cur == "more" {
			more.Mark = kit.MarkCursor
		}
		right = append(right, more)
	}
	right = append(right,
		ui.Button{Common: ui.Common{Key: "cancel", Title: "Cancel (esc)", OnClick: func(*tern.Action) { f.open = false; c.Redraw() }}, Text: "Cancel", Variant: ui.ButtonQuiet, Size: ui.SizeSM},
		ui.Button{Common: ui.Common{Key: "submit", Title: "Create (ctrl+s or ctrl+enter)", OnClick: func(*tern.Action) { f.submit(c); c.Redraw() }}, Text: label, Keys: []string{"ctrl", "enter"},
			Variant: ui.ButtonPrimary, Size: ui.SizeSM, Busy: f.busy, On: cur == "submit"})
	return ui.Row{Common: ui.Common{Key: "foot", Role: "mc.cf.foot"}, Gap: ui.GapSM, Align: ui.AlignCenter, Wrap: true, Children: []tern.Element{
		sw, ui.Row{Common: ui.Common{Key: "r", Grow: 1}, Gap: ui.GapSM, Align: ui.AlignCenter, Justify: ui.JustifyEnd, Children: right}}}
}

// field is a borderless text field of the form (the web's large title and the description); only the
// focused one draws its caret. A click focuses it.
func (f *CreateForm) field(c *app.Ctx, key, role string, focused bool, l *kit.Line, placeholder string, focus func()) tern.Element {
	el := l.Node("f", placeholder)
	switch n := el.(type) {
	case ui.Input:
		n.Role = role
		if !focused {
			n.Cursor = nil
		}
		el = n
	case ui.Editor:
		n.Role, n.MaxLines = role, 12
		if !focused {
			n.Cursor = nil
		}
		el = n
	}
	w := ui.Col{Common: ui.Common{Key: key, Role: "mc.cf.fieldwrap", OnFocus: func(*tern.Focus) { focus(); c.Redraw() }}, Children: []tern.Element{el}}
	if focused {
		w.Mark = "focus"
	}
	return w
}

// shortDay is a YYYY-MM-DD date as "Dec 8" (with the year when it is not now's); anything else as typed.
func shortDay(s string, now time.Time) string {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return s
	}
	if t.Year() != now.Year() {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("Jan 2")
}

// chipRow reports whether a form row is drawn as a chip or footer control (←/→ move between them).
func chipRow(row string) bool {
	switch row {
	case "title", "desc", "prompt":
		return false
	}
	return true
}

// Hints is the form's key legend (c may be nil).
func (f *CreateForm) Hints(c *app.Ctx) []app.Hint {
	if m := f.st.top(); m != nil {
		return m.hints()
	}
	h := []app.Hint{{Keys: "tab/↑↓", What: "field"}}
	r := f.rows(c)
	switch row := r[clampMove(f.row, len(r), 0)]; row {
	case "title": // enter submits; ←→ and ⌫ edit the text
		h = append(h, app.Hint{Keys: "enter", What: "create"})
	case "desc", "prompt":
		h = append(h, app.Hint{Keys: "enter", What: "new line"}, app.Hint{Keys: "ctrl+s", What: "create"})
	default:
		what := map[string]string{"mode": "switch mode", "more": "toggle", "submit": "create"}[row]
		if what == "" {
			what = "edit"
		}
		h = append(h, app.Hint{Keys: "enter", What: what}, app.Hint{Keys: "←→", What: "chips"}, app.Hint{Keys: "⌫", What: "clear"}, app.Hint{Keys: "ctrl+s", What: "create"})
	}
	return append(h, app.Hint{Keys: "esc", What: "cancel"})
}
