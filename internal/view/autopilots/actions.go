package autopilots

import (
	"fmt"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// ---- confirm dialog ----

type confirm struct {
	title, text, ok string
	danger          bool
	busy            bool
	do              func(c *app.Ctx)
}

func (v *view) confirmKey(c *app.Ctx, k tern.Key) bool {
	switch k.Name {
	case "enter", "y":
		if !v.conf.busy {
			v.conf.do(c)
		}
	case "escape", "n", "q":
		if !v.conf.busy {
			v.conf = nil
		}
	}
	return true
}

func (v *view) confirmOverlay(c *app.Ctx) tern.Element {
	cf := v.conf
	variant := ui.ButtonPrimary
	if cf.danger {
		variant = ui.ButtonDanger
	}
	click := func(ok bool) func(*tern.Action) {
		return func(*tern.Action) {
			v.mu.Lock()
			if v.conf == cf && !cf.busy {
				if ok {
					cf.do(c)
				} else {
					v.conf = nil
				}
			}
			v.mu.Unlock()
			c.Redraw()
		}
	}
	return ui.Overlay{
		Common:   ui.Common{Key: "confirm", OnAction: map[string]func(*tern.Action){"close": click(false)}},
		Modal:    true,
		Size:     ui.SizeSM,
		Head:     ui.T(cf.title),
		Children: []tern.Element{ui.Text{Common: ui.Common{Key: "t"}, Text: cf.text}},
		Foot: ui.Row{Common: ui.Common{Key: "foot"}, Gap: ui.GapSM, Justify: ui.JustifyEnd, Children: []tern.Element{
			ui.Button{Common: ui.Common{Key: "no", OnClick: click(false)}, Text: "Cancel", Keys: []string{"esc"}, Variant: ui.ButtonQuiet},
			ui.Button{Common: ui.Common{Key: "yes", OnClick: click(true)}, Text: cf.ok, Keys: []string{"enter"}, Variant: variant, Busy: cf.busy},
		}},
	}
}

// async runs a store call off the input goroutine; the dialog/form shows busy until it returns.
func (v *view) async(c *app.Ctx, work func() error, done func(err error)) {
	v.serial(func() {
		err := work()
		v.mu.Lock()
		done(err)
		v.mu.Unlock()
		c.Redraw()
	})
}

// serial runs fn on its own goroutine once every write started before it has finished, so writes reach
// the server in the order they were made: Run now right after Activate must not overtake the activation
// (the status shown is optimistic; the server refuses to run a paused autopilot). Call with v.mu held.
func (v *view) serial(fn func()) {
	prev, cur := v.lastWrite, make(chan struct{})
	v.lastWrite = cur
	go func() {
		defer close(cur)
		if prev != nil {
			<-prev
		}
		fn()
	}()
}

// ---- one-time / copy sheet ----

type sheet struct {
	title, note, url string
	once             bool
}

func (v *view) sheetKey(_ *app.Ctx, k tern.Key) bool {
	if k.Name == "escape" || k.Name == "enter" || k.Name == "q" {
		v.sheet = nil
	}
	return true
}

func (v *view) sheetOverlay(c *app.Ctx) tern.Element {
	sh := v.sheet
	closeIt := func(*tern.Action) {
		v.mu.Lock()
		if v.sheet == sh {
			v.sheet = nil
		}
		v.mu.Unlock()
		c.Redraw()
	}
	children := []tern.Element{
		ui.Input{Common: ui.Common{Key: "url"}, Field: ui.Field{Text: sh.url, Readonly: true, Variant: ui.InputField,
			Buttons: []ui.FieldButton{{Act: "copy", Text: "Copy", Icon: ui.IconCopy, Variant: ui.ButtonPrimary}}}},
		ui.Text{Common: ui.Common{Key: "note"}, Spans: []ui.Span{kit.Muted(sh.note)}},
	}
	if sh.once {
		children = append(children, ui.Text{Common: ui.Common{Key: "once", Tone: ui.ToneWarning}, Spans: []ui.Span{kit.Sp("Shown once. After you close this it is masked again (v reveals it on the trigger row).", "warning")}})
	}
	return ui.Overlay{
		Common:   ui.Common{Key: "sheet", OnAction: map[string]func(*tern.Action){"close": closeIt}},
		Modal:    true,
		Size:     ui.SizeMD,
		Head:     ui.T(sh.title),
		Children: children,
		Foot: ui.Row{Common: ui.Common{Key: "foot"}, Justify: ui.JustifyEnd, Children: []tern.Element{
			ui.Button{Common: ui.Common{Key: "done", OnClick: closeIt}, Text: "Done", Keys: []string{"esc"}},
		}},
	}
}

// ---- actions ----

// toggleEnabled pauses right away; activating asks first, because an active autopilot's triggers start
// agent runs again (the schedule's next tick, the next webhook call).
func (v *view) toggleEnabled(c *app.Ctx, a *domain.Autopilot) {
	enable := a.Status != "active"
	id, title := a.ID, a.Title
	set := func() {
		v.serial(func() {
			cx, cancel := ctx()
			defer cancel()
			if err := c.Store.SetAutopilotEnabled(cx, id, enable); err != nil {
				c.Errorf("%s: %s", title, errText(err))
				return
			}
			c.Toast(fmt.Sprintf("%s %s", title, map[bool]string{true: "activated", false: "paused"}[enable]), "success")
		})
	}
	if !enable {
		set()
		return
	}
	who := c.Store.QueryContext().ActorName(a.AssigneeType, a.AssigneeID)
	if who == "" {
		who = "the assigned " + a.AssigneeType
	}
	text := "Its triggers fire again: every schedule tick and webhook call starts " + who + ". Run now stays manual."
	if len(a.TriggerKinds) == 0 {
		text = "It has no triggers, so nothing starts on its own; Run now becomes available."
	}
	cf := &confirm{title: "Activate " + title + "?", ok: "Activate", text: text}
	cf.do = func(*app.Ctx) {
		v.conf = nil
		set()
	}
	v.conf = cf
}

// askRun confirms a manual run: it starts the assignee agent (and, in create_issue mode, opens an issue).
// The Idempotency-Key is minted when the dialog opens, so a double confirm cannot start two runs.
func (v *view) askRun(c *app.Ctx, a *domain.Autopilot) {
	if a.Status != "active" {
		c.Toast("Activate "+a.Title+" first (e): paused autopilots cannot run", "warning")
		return
	}
	q := c.Store.QueryContext()
	who := q.ActorName(a.AssigneeType, a.AssigneeID)
	if who == "" { // catalogs still loading or a private agent: still say what starts
		who = "the assigned " + a.AssigneeType
	}
	what := "starts " + who + " now"
	if a.ExecutionMode == "create_issue" {
		what += " on a new issue"
	} else {
		what += " without an issue"
	}
	id, title, key := a.ID, a.Title, newKey()
	cf := &confirm{title: "Run " + title + " now?", ok: "Run now",
		text: "This " + what + ". The run counts toward the workspace's autopilot quota and cannot be cancelled from here."}
	cf.do = func(c *app.Ctx) {
		cf.busy = true
		var run domain.AutopilotRun
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			var err error
			run, err = c.Store.TriggerAutopilot(cx, id, key)
			return err
		}, func(err error) {
			v.conf = nil
			switch {
			case err != nil:
				c.Errorf("Run failed: %s", errText(err))
			case run.Status == "skipped" || run.Status == "failed":
				why := ""
				if run.FailureReason != nil {
					why = ": " + *run.FailureReason
				}
				c.Toast("Not started"+why, "warning")
			default:
				c.Toast(title+" triggered", "success")
			}
			v.focus = onDetail
			v.row = "r:" + run.ID
		})
	}
	v.conf = cf
}

func (v *view) askDelete(c *app.Ctx, a *domain.Autopilot) {
	id, title := a.ID, a.Title
	cf := &confirm{title: "Delete " + title + "?", ok: "Delete", danger: true,
		text: "Its triggers stop and its run history goes with it. Issues it created stay."}
	cf.do = func(c *app.Ctx) {
		cf.busy = true
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			return c.Store.DeleteAutopilot(cx, id)
		}, func(err error) {
			v.conf = nil
			if err != nil {
				c.Errorf("Delete failed: %s", errText(err))
				return
			}
			v.focus, v.sel, v.row = onList, "", ""
			c.Toast(title+" deleted", "success")
		})
	}
	v.conf = cf
}

func (v *view) askDeleteTrigger(c *app.Ctx, a *domain.Autopilot, t *domain.AutopilotTrigger) {
	apID, tid, label := a.ID, t.ID, triggerSummary(t)
	cf := &confirm{title: "Delete trigger?", ok: "Delete", danger: true, text: label + " stops firing. Past runs stay."}
	if t.Kind == "webhook" {
		cf.text = label + ": its URL stops working immediately. Past runs stay."
	}
	cf.do = func(c *app.Ctx) {
		cf.busy = true
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			return c.Store.DeleteAutopilotTrigger(cx, apID, tid)
		}, func(err error) {
			v.conf = nil
			if err != nil {
				c.Errorf("Delete failed: %s", errText(err))
				return
			}
			v.row = ""
			c.Toast("Trigger deleted", "success")
		})
	}
	v.conf = cf
}

// askRotate confirms, rotates, then shows the new URL once (the web's rotate_confirm + reveal).
func (v *view) askRotate(c *app.Ctx, a *domain.Autopilot, t *domain.AutopilotTrigger) {
	apID, tid := a.ID, t.ID
	cf := &confirm{title: "Rotate webhook URL?", ok: "Rotate", danger: true,
		text: "The current URL stops working immediately. Any system that calls it needs the new one."}
	cf.do = func(c *app.Ctx) {
		cf.busy = true
		var nt domain.AutopilotTrigger
		v.async(c, func() error {
			cx, cancel := ctx()
			defer cancel()
			var err error
			nt, err = c.Store.RotateWebhookToken(cx, apID, tid)
			return err
		}, func(err error) {
			v.conf = nil
			if err != nil {
				c.Errorf("Rotate failed: %s", errText(err))
				return
			}
			v.reveal[tid] = false
			v.sheet = &sheet{title: "New webhook URL", url: webhookURL(c, &nt), once: true,
				note: "Update every system that calls this autopilot. The old URL no longer works."}
		})
	}
	v.conf = cf
}

func (v *view) closeForm() {
	v.fm, v.fmSubmit = nil, nil
	v.preview.stop()
}

// ---- choices ----

func assigneeChoices(c *app.Ctx) func() []kit.PickItem {
	return func() []kit.PickItem {
		var out []kit.PickItem
		agents, _ := c.Store.Agents()
		for _, a := range agents {
			if !a.ArchivedAt.IsZero() {
				continue
			}
			d := "Agent"
			if a.Model != "" {
				d += " · " + a.Model
			}
			out = append(out, kit.PickItem{ID: actorKey("agent", a.ID), Label: a.Name, Detail: d})
		}
		squads, _ := c.Store.Squads()
		for _, s := range squads {
			if !s.ArchivedAt.IsZero() {
				continue
			}
			out = append(out, kit.PickItem{ID: actorKey("squad", s.ID), Label: s.Name, Detail: fmt.Sprintf("Squad · %d members", s.MemberCount)})
		}
		return out
	}
}

func modeChoices() []kit.PickItem {
	return []kit.PickItem{
		{ID: "create_issue", Label: "Create issue", Detail: "each run opens an issue the agent works on"},
		{ID: "run_only", Label: "Run only", Detail: "the agent runs without an issue"},
	}
}

func projectChoices(c *app.Ctx) func() []kit.PickItem {
	return func() []kit.PickItem {
		out := []kit.PickItem{{ID: "", Label: "No project"}}
		ps, _ := c.Store.Projects()
		for _, p := range ps {
			out = append(out, kit.PickItem{ID: p.ID, Label: p.Title, Detail: kit.Humanize(p.Status)})
		}
		return out
	}
}

func triggerKindChoices(withNone bool) func() []kit.PickItem {
	return func() []kit.PickItem {
		out := []kit.PickItem{
			{ID: "schedule", Label: "Schedule", Detail: "cron expression + time zone"},
			{ID: "webhook", Label: "Webhook", Detail: "a secret URL other systems call"},
		}
		if withNone {
			out = append([]kit.PickItem{{ID: "none", Label: "Manual only", Detail: "run it with Run now"}}, out...)
		}
		return out
	}
}

func onOff() []kit.PickItem {
	return []kit.PickItem{{ID: "on", Label: "Enabled"}, {ID: "off", Label: "Disabled"}}
}

func providerChoices() []kit.PickItem {
	return []kit.PickItem{
		{ID: "generic", Label: "Generic", Detail: "bearer URL; Idempotency-Key dedupes"},
		{ID: "github", Label: "GitHub", Detail: "X-Hub-Signature-256 + X-GitHub-Delivery"},
	}
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func trimmedPtr(s string) *string {
	s = strings.TrimSpace(s)
	return &s
}
