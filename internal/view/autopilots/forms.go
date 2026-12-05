package autopilots

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// ---- cron preview (debounced GET /api/autopilots/cron-preview) ----

type cronPreview struct {
	gen     int
	timer   *time.Timer
	expr    string // fields+tz the result is for
	tz      string
	runs    []time.Time
	err     error
	loading bool
}

func (p *cronPreview) stop() {
	if p.timer != nil {
		p.timer.Stop()
	}
	*p = cronPreview{gen: p.gen + 1}
}

// schedule asks the server for the next runs 300 ms after the last edit (the web's debounce).
func (v *view) schedulePreview(c *app.Ctx, fields, tz string) {
	p := &v.preview
	if p.timer != nil {
		p.timer.Stop()
	}
	p.gen++
	gen := p.gen
	p.expr, p.tz, p.runs, p.err = fields, tz, nil, nil
	if cronShapeError(fields) != "" || strings.TrimSpace(tz) == "" {
		p.loading = false
		return
	}
	p.loading = true
	p.timer = time.AfterFunc(300*time.Millisecond, func() {
		cx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		runs, err := c.Store.CronPreview(cx, strings.TrimSpace(fields), strings.TrimSpace(tz))
		v.mu.Lock()
		if v.preview.gen == gen {
			v.preview.runs, v.preview.err, v.preview.loading = runs, err, false
		}
		v.mu.Unlock()
		c.Redraw()
	})
}

// previewProblem maps the preview's 400 codes onto the field at fault.
func (p *cronPreview) problem() (field, msg string) {
	if p.err == nil {
		return "", ""
	}
	var ae *api.Error
	if errors.As(p.err, &ae) {
		switch ae.Code {
		case "invalid_timezone":
			return "tz", "Unknown time zone: " + ae.Message
		case "invalid_cron":
			return "cron", ae.Message
		}
	}
	return "cron", "Preview unavailable: " + errText(p.err)
}

// previewNode is the dialog's schedule preview card: the schedule in words, the cron fields (mono) and
// the server's next runs with how far off they are, or why there are none.
func (v *view) previewNode(c *app.Ctx, fm *form) func() tern.Element {
	return func() tern.Element {
		cron, tz := fm.get("cron").line.String(), fm.get("tz").line.String()
		p := &v.preview
		if e := cronShapeError(cron); e != "" {
			return ui.Col{Common: ui.Common{Key: "preview", Role: "ap.preview"}, Gap: ui.GapXS, Children: []tern.Element{
				ui.Row{Common: ui.Common{Key: "h"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{icon(ui.IconClock, "ap.ico"), ui.Text{Common: ui.Common{Key: "t", Role: "ap.val"}, Text: e}}}}}
		}
		kids := []tern.Element{
			ui.Row{Common: ui.Common{Key: "h"}, Gap: ui.GapSM, Align: ui.AlignCenter, Children: []tern.Element{
				icon(ui.IconClock, "ap.ico"), ui.Text{Common: ui.Common{Key: "t", Role: "ap.strong"}, Text: DescribeCron(cron, tz), Lines: 1, Truncate: ui.TruncateEnd}}},
			ui.Text{Common: ui.Common{Key: "cron", Role: "ap.preview.cron"}, Text: strings.Join(strings.Fields(cron), " ") + "   " + strings.TrimSpace(tz), Lines: 1},
		}
		switch _, msg := p.problem(); {
		case p.loading:
			kids = append(kids, ui.Text{Common: ui.Common{Key: "s", Role: kit.RoleCaption}, Text: "Checking with the server…"})
		case msg != "":
			kids = append(kids, ui.Text{Common: ui.Common{Key: "s", Role: "ap.err"}, Text: msg})
		case p.err == nil && p.expr == cron && len(p.runs) == 0:
			kids = append(kids, ui.Text{Common: ui.Common{Key: "s", Role: "ap.err"}, Text: "Valid, but it never fires."})
		case len(p.runs) > 0:
			loc, err := time.LoadLocation(strings.TrimSpace(tz))
			if err != nil {
				loc = time.UTC
			}
			now := c.Store.Now()
			kids = append(kids, ui.Text{Common: ui.Common{Key: "nh", Role: "ap.strong"}, Text: "Next runs"})
			for i, t := range p.runs {
				kids = append(kids, ui.Row{Common: ui.Common{Key: fmt.Sprint("n", i)}, Gap: ui.GapMD, Align: ui.AlignCenter, Children: []tern.Element{
					ui.Text{Common: ui.Common{Key: "a", Role: "ap.body", Min: &ui.Bounds{W: ui.Ch(17)}}, Text: t.In(loc).Format("Mon 2 Jan, 15:04"), Lines: 1},
					ui.Text{Common: ui.Common{Key: "b", Role: kit.RoleCaption}, Text: "in " + kit.Span(t.Sub(now)), Lines: 1},
				}})
			}
		}
		return ui.Col{Common: ui.Common{Key: "preview", Role: "ap.preview"}, Gap: ui.GapXS, Children: kids}
	}
}

// ---- trigger fields (shared by create and edit) ----

func triggerFields(kind func() string, editing bool, t *domain.AutopilotTrigger) []*field {
	isSched := func() bool { return kind() != "schedule" }
	isHook := func() bool { return kind() != "webhook" }
	none := func() bool { return kind() == "none" || kind() == "" }
	cronV, tzV, labelV, filtersV, prov := "0 9 * * 1-5", "UTC", "", "", "generic"
	if t != nil {
		if t.CronExpression != nil {
			z, body := splitTZ(*t.CronExpression)
			cronV = body
			if z != "" {
				tzV = z
			}
		}
		if t.Timezone != nil && *t.Timezone != "" {
			tzV = *t.Timezone
		}
		labelV = deref(t.Label)
		filtersV = prettyFilters(t.EventFilters)
		prov = deref(t.Provider)
	}
	cron := textField("cron", "Cron", "minute hour day month weekday, e.g. 0 9 * * 1-5", cronV, true)
	cron.hint = "Five fields (minute hour day month weekday). The server previews the next runs."
	cron.hidden = isSched
	cron.section = "Schedule"
	tz := textField("tz", "Time zone", "IANA name, e.g. Europe/Berlin", tzV, true)
	tz.hidden = isSched
	label := textField("label", "Label (optional)", "e.g. Weekday morning", labelV, false)
	label.hidden = none
	out := []*field{cron, tz, label}
	if !editing {
		p := choiceField("provider", "Provider", prov, providerChoices)
		p.hidden = isHook
		out = append(out, p)
	}
	filt := multiField("filters", "Event filters (JSON)", `[{"event":"pull_request","actions":["opened"]}]`, filtersV, false)
	filt.hint = "Blank accepts every event. Each filter: event, actions?, conditions? [{path, op (equals|not_equals|contains|in|exists), value|values}]."
	filt.hidden = isHook
	return append(out, filt)
}

// checkTrigger validates the trigger part of a form and builds the create request.
func (v *view) checkTrigger(fm *form, kind string) (api.CreateTriggerRequest, bool) {
	req := api.CreateTriggerRequest{Kind: kind}
	ok := true
	if l := strings.TrimSpace(fm.get("label").line.String()); l != "" {
		req.Label = &l
	}
	switch kind {
	case "schedule":
		cron, tz := fm.get("cron"), fm.get("tz")
		if e := cronShapeError(cron.line.String()); e != "" {
			cron.err, ok = e, false
		}
		if strings.TrimSpace(tz.line.String()) == "" {
			tz.err, ok = "Enter a time zone (UTC works)", false
		}
		if ok && v.preview.expr == cron.line.String() && v.preview.tz == tz.line.String() {
			if f, msg := v.preview.problem(); msg != "" {
				fm.get(f).err, ok = msg, false
			}
		}
		zone := strings.TrimSpace(tz.line.String())
		expr := withTZ(cron.line.String(), zone)
		req.CronExpression, req.Timezone = &expr, &zone
	case "webhook":
		raw, e := parseFilters(fm.get("filters").line.String())
		if e != "" {
			fm.get("filters").err, ok = e, false
		}
		req.EventFilters = raw
		if p := fm.get("provider"); p != nil && p.value != "" {
			req.Provider = &p.value
		}
	}
	return req, ok
}

func (v *view) wireForm(c *app.Ctx, fm *form) {
	fm.redraw = c.Redraw
	fm.onChange = func(f *field) {
		if f.id == "cron" || f.id == "tz" || f.id == "kind" || f.id == "trigger" {
			if cf, tf := fm.get("cron"), fm.get("tz"); cf != nil && tf != nil && cf.visible() {
				v.schedulePreview(c, cf.line.String(), tf.line.String())
			}
		}
	}
	if cf, tf := fm.get("cron"), fm.get("tz"); cf != nil && tf != nil {
		tf.below = v.previewNode(c, fm) // the web shows the preview card after the time zone
		if cf.visible() {
			v.schedulePreview(c, cf.line.String(), tf.line.String())
		}
	}
}

// ---- create / edit autopilot ----

func autopilotFields(c *app.Ctx, a *domain.Autopilot) []*field {
	title, prompt, who, mode, tmpl, proj := "", "", "", "create_issue", "{{date}}", ""
	if a != nil {
		title, prompt, who, mode, tmpl, proj = a.Title, deref(a.Description), actorKey(a.AssigneeType, a.AssigneeID), a.ExecutionMode, deref(a.IssueTitleTemplate), deref(a.ProjectID)
	} else if agents, _ := c.Store.Agents(); len(agents) == 1 {
		who = actorKey("agent", agents[0].ID)
	}
	modeF := choiceField("mode", "Output mode", mode, modeChoices)
	tmplF := textField("template", "Issue title", "e.g. Weekly triage ({{date}})", tmpl, false)
	tmplF.hint = "Optional; {{date}} is the only variable."
	tmplF.hidden = func() bool { return modeF.value != "create_issue" }
	promptF := multiField("prompt", "Runbook", "What the agent should do on every run (Markdown)", prompt, true)
	promptF.hint = "Read by the agent on every run. shift+enter adds a line."
	whoF := choiceField("assignee", "Agent", who, assigneeChoices(c))
	whoF.section = "Agent and output"
	return []*field{
		textField("title", "Name", "e.g. Nightly dependency check", title, true),
		promptF,
		whoF,
		modeF,
		tmplF,
		choiceField("project", "Project", proj, projectChoices(c)),
	}
}

// checkAutopilot validates the autopilot part (shared by create and edit).
func checkAutopilot(fm *form) bool {
	ok := true
	if t := fm.get("title"); t.line.Empty() {
		t.err, ok = "Name the autopilot", false
	}
	if p := fm.get("prompt"); p.line.Empty() {
		p.err, ok = "The prompt is what the agent does on each run", false
	}
	if a := fm.get("assignee"); a.value == "" {
		a.err, ok = "Pick an agent or squad", false
	}
	if t := fm.get("template"); t.visible() {
		if e := validateTemplate(t.line.String()); e != "" {
			t.err, ok = e, false
		}
	}
	return ok
}

func (v *view) openCreate(c *app.Ctx) {
	fields := autopilotFields(c, nil)
	kind := choiceField("trigger", "Type", "schedule", triggerKindChoices(true))
	kind.section = "Trigger"
	kind.hint = "Created right after the autopilot, as the web does."
	fields = append(fields, kind)
	fields = append(fields, triggerFields(func() string { return kind.value }, false, nil)...)
	fm := newForm("New autopilot", "Create autopilot", fields...)
	fm.meta = "a recurring AI task"
	fm.note = "Once saved, it runs automatically until paused."
	v.wireForm(c, fm)
	v.fm = fm
	v.fmSubmit = func(c *app.Ctx) {
		okA := checkAutopilot(fm)
		var treq api.CreateTriggerRequest
		okT := true
		if kind.value != "none" {
			treq, okT = v.checkTrigger(fm, kind.value)
		}
		if !okA || !okT {
			fm.err = "Fix the marked fields."
			return
		}
		typ, id, _ := strings.Cut(fm.get("assignee").value, ":")
		req := api.CreateAutopilotRequest{
			Title: strings.TrimSpace(fm.get("title").line.String()), Description: trimmedPtr(fm.get("prompt").line.String()),
			AssigneeType: typ, AssigneeID: id, ExecutionMode: fm.get("mode").value,
		}
		if t := fm.get("template"); t.visible() && !t.line.Empty() {
			req.IssueTitleTemplate = trimmedPtr(t.line.String())
		}
		if p := fm.get("project").value; p != "" {
			req.ProjectID = &p
		}
		fm.busy = true
		var made domain.Autopilot
		var terr error
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			var err error
			if made, err = c.Store.CreateAutopilot(cx, req); err != nil {
				return err
			}
			if kind.value != "none" {
				_, terr = c.Store.CreateAutopilotTrigger(cx, made.ID, treq)
			}
			return nil
		}, func(err error) {
			fm.busy = false
			if err != nil {
				fm.err = "Create failed: " + errText(err)
				return
			}
			v.closeForm()
			v.scope, v.sel, v.focus, v.row = "all", made.ID, onDetail, ""
			if terr != nil {
				c.Errorf("Autopilot created, but its trigger failed: %s (t adds one)", errText(terr))
				return
			}
			c.Toast(made.Title+" created", "success")
		})
	}
}

func (v *view) openEdit(c *app.Ctx, a *domain.Autopilot) {
	if d, st := c.Store.Autopilot(a.ID); st.Loaded {
		a = &d.Autopilot
	}
	fm := newForm("Edit "+a.Title, "Save", autopilotFields(c, a)...)
	v.wireForm(c, fm)
	v.fm = fm
	id := a.ID
	orig := *a
	v.fmSubmit = func(c *app.Ctx) {
		if !checkAutopilot(fm) {
			fm.err = "Fix the marked fields."
			return
		}
		u := api.AutopilotUpdate{}
		set := func(cur, was string) *string {
			if cur == was {
				return nil
			}
			return &cur
		}
		u.Title = set(strings.TrimSpace(fm.get("title").line.String()), orig.Title)
		u.Description = set(strings.TrimSpace(fm.get("prompt").line.String()), deref(orig.Description))
		typ, aid, _ := strings.Cut(fm.get("assignee").value, ":")
		if typ != orig.AssigneeType || aid != orig.AssigneeID {
			u.AssigneeType, u.AssigneeID = &typ, &aid
		}
		u.ExecutionMode = set(fm.get("mode").value, orig.ExecutionMode)
		if t := fm.get("template"); t.visible() {
			u.IssueTitleTemplate = set(strings.TrimSpace(t.line.String()), deref(orig.IssueTitleTemplate))
		}
		if p := fm.get("project").value; p != deref(orig.ProjectID) {
			if p == "" {
				u.ProjectID = api.Clear[string]() // "No project" clears it
			} else {
				u.ProjectID = api.Set(p)
			}
		}
		fm.busy = true
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			_, err := c.Store.UpdateAutopilot(cx, id, u)
			return err
		}, func(err error) {
			fm.busy = false
			if err != nil {
				fm.err = "Save failed: " + errText(err)
				return
			}
			v.closeForm()
			c.Toast("Saved", "success")
		})
	}
}

// ---- add / edit trigger ----

func (v *view) openAddTrigger(c *app.Ctx, a *domain.Autopilot) {
	kind := choiceField("kind", "Kind", "schedule", triggerKindChoices(false))
	fm := newForm("Add trigger to "+a.Title, "Add trigger", append([]*field{kind}, triggerFields(func() string { return kind.value }, false, nil)...)...)
	v.wireForm(c, fm)
	v.fm = fm
	id := a.ID
	v.fmSubmit = func(c *app.Ctx) {
		req, ok := v.checkTrigger(fm, kind.value)
		if !ok {
			fm.err = "Fix the marked fields."
			return
		}
		fm.busy = true
		var t domain.AutopilotTrigger
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			var err error
			t, err = c.Store.CreateAutopilotTrigger(cx, id, req)
			return err
		}, func(err error) {
			fm.busy = false
			if err != nil {
				fm.err = "Add failed: " + errText(err)
				return
			}
			v.closeForm()
			v.focus, v.row = onDetail, "t:"+t.ID
			c.Toast("Trigger added", "success")
			if t.Kind == "webhook" {
				v.sheet = &sheet{title: "Webhook URL", url: webhookURL(c, &t), once: true,
					note: "Point the calling system at this URL. Anyone with it can start a run."}
			}
		})
	}
}

func (v *view) editTrigger(c *app.Ctx, apID, tid string) {
	t := v.trigger(c, apID, tid)
	if t == nil {
		return
	}
	if t.Kind == "api" {
		c.Toast("API triggers are deprecated and cannot be edited; delete it (d) and use Run now or a webhook", "warning")
		return
	}
	kindV := t.Kind
	enabled := choiceField("enabled", "State", map[bool]string{true: "on", false: "off"}[t.Enabled], onOff)
	fm := newForm("Edit "+kindLabel(t.Kind)+" trigger", "Save", append([]*field{enabled}, triggerFields(func() string { return kindV }, true, t)...)...)
	v.wireForm(c, fm)
	v.fm = fm
	orig := *t
	v.fmSubmit = func(c *app.Ctx) {
		req, ok := v.checkTrigger(fm, kindV)
		if !ok {
			fm.err = "Fix the marked fields."
			return
		}
		u := api.TriggerUpdate{}
		if on := enabled.value == "on"; on != orig.Enabled {
			u.Enabled = &on
		}
		if deref(req.Label) != deref(orig.Label) {
			l := deref(req.Label)
			u.Label = &l
		}
		switch kindV {
		case "schedule":
			if deref(req.CronExpression) != deref(orig.CronExpression) || deref(req.Timezone) != deref(orig.Timezone) {
				u.CronExpression, u.Timezone = req.CronExpression, req.Timezone
			}
		case "webhook":
			if string(req.EventFilters) != string(compactJSON(orig.EventFilters)) {
				raw := req.EventFilters
				if raw == nil {
					raw = []byte("[]") // explicit [] clears filters (tri-state PATCH)
				}
				u.EventFilters = &raw
			}
		}
		fm.busy = true
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			_, err := c.Store.UpdateAutopilotTrigger(cx, apID, tid, u)
			return err
		}, func(err error) {
			fm.busy = false
			if err != nil {
				fm.err = "Save failed: " + errText(err)
				return
			}
			v.closeForm()
			c.Toast("Trigger saved", "success")
		})
	}
}

func compactJSON(raw []byte) []byte {
	out, _ := parseFilters(string(raw))
	return out
}
