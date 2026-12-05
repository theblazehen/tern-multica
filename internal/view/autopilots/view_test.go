package autopilots

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

const (
	demoAP    = "2c005316-1ce2-4d0c-8aef-eb9881fff8b2" // fixtures/demo: "Triage new issues" (webhook trigger, newest run)
	demoAtlas = "5aec8d8e-7eab-47f2-813a-d00364fcdca4" // fixtures/demo: the Atlas agent
)

func openFixture(t *testing.T, name string) *app.Ctx {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "fixtures", name)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skipf("fixtures/%s missing", name)
	}
	src, _ := api.ParseSource("fixture:" + dir)
	st, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return &app.Ctx{Store: st}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second) // generous: -race on a busy CI runner is slow
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func plain(v *view, c *app.Ctx, cols int) string {
	sz := app.Size{Cols: cols, Rows: 60, Density: app.DensityFor(cols)}
	return tern.Plain(tern.View{Main: ui.Nodes(v.Render(c, sz)...)}, cols)
}

func press(v *view, c *app.Ctx, keys ...string) {
	for _, k := range keys {
		key := tern.Key{Name: k}
		if len(k) == 1 {
			key.Text = k
		}
		v.Key(c, key)
	}
}

func typeText(v *view, c *app.Ctx, s string) {
	for _, r := range s {
		k := tern.Key{Name: string(r), Text: string(r)}
		if r == ' ' {
			k = tern.Key{Name: "space", Text: " "}
		}
		v.Key(c, k)
	}
}

func status(c *app.Ctx, id string) string {
	as, _ := c.Store.Autopilots()
	for _, a := range as {
		if a.ID == id {
			return a.Status
		}
	}
	return ""
}

// The demo autopilot renders at every density with its webhook trigger and runs; pause/activate and a
// confirmed run-now go through the store and show up in the list and run history.
func TestDemoAutopilotEndToEnd(t *testing.T) {
	c := openFixture(t, "demo")
	v := newView()
	waitFor(t, "autopilots", func() bool { _, st := c.Store.Autopilots(); return st.Loaded })
	waitFor(t, "detail+runs", func() bool {
		_, a := c.Store.Autopilot(demoAP)
		_, b := c.Store.AutopilotRuns(demoAP)
		_, ag := c.Store.Agents()
		return a.Loaded && b.Loaded && ag.Loaded
	})
	for _, cols := range []int{50, 100, 180} {
		out := plain(v, c, cols)
		if !strings.Contains(out, "Triage new issues") {
			t.Fatalf("%d cols: no autopilot in\n%s", cols, out)
		}
	}
	press(v, c, "enter")
	if v.focus != onDetail || !strings.HasPrefix(v.row, "t:") {
		t.Fatalf("enter: focus %v row %q", v.focus, v.row)
	}
	out := plain(v, c, 100)
	// "ago · Completed": the recorded detail omits last_run_status, the list's value fills it in
	for _, want := range []string{"Webhook: GitHub issues", "issues opened, reopened · 1 condition", "awt_••••••••0000", "Run history", "Properties", "Runbook", "ago · Completed"} {
		if !strings.Contains(out, want) {
			t.Errorf("detail lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "demo0000") {
		t.Error("webhook token shown unmasked")
	}

	press(v, c, "e") // pause: no confirm
	if v.conf != nil {
		t.Fatalf("pausing asked: %+v", v.conf)
	}
	waitFor(t, "paused", func() bool { return status(c, demoAP) == "paused" })
	press(v, c, "r")
	if v.conf != nil {
		t.Fatal("run-now offered on a paused autopilot")
	}
	press(v, c, "e") // activate: its triggers start runs again, so it asks first
	if v.conf == nil || v.conf.ok != "Activate" || !strings.Contains(v.conf.text, "starts Atlas") {
		t.Fatalf("activate confirm: %+v", v.conf)
	}
	press(v, c, "escape")
	if v.conf != nil || status(c, demoAP) != "paused" {
		t.Fatal("escape did not cancel the activation")
	}
	press(v, c, "e", "enter")
	waitFor(t, "active", func() bool { return status(c, demoAP) == "active" })

	before, _ := c.Store.AutopilotRuns(demoAP)
	press(v, c, "r")
	if v.conf == nil || !strings.Contains(v.conf.text, "starts Atlas") {
		t.Fatalf("run-now confirm: %+v", v.conf)
	}
	press(v, c, "escape")
	if v.conf != nil {
		t.Fatal("escape kept the confirm")
	}
	press(v, c, "r", "enter")
	waitFor(t, "manual run", func() bool {
		runs, _ := c.Store.AutopilotRuns(demoAP)
		return len(runs) == len(before)+1 && runs[0].Source == "manual"
	})
	waitFor(t, "confirm closed", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.conf == nil })
}

// Create with a schedule: the cron preview comes from the server (replay), validation blocks a bad
// expression, and a good one creates the autopilot and its trigger.
func TestCreateWithSchedule(t *testing.T) {
	c := openFixture(t, "demo")
	v := newView()
	waitFor(t, "catalogs", func() bool {
		_, a := c.Store.Autopilots()
		_, b := c.Store.Agents()
		return a.Loaded && b.Loaded
	})
	press(v, c, "n")
	if v.fm == nil {
		t.Fatal("n did not open the form")
	}
	typeText(v, c, "Nightly deps")
	press(v, c, "tab")
	typeText(v, c, "Check for outdated dependencies.")
	// The demo workspace has two agents, so none is preselected; pick Atlas.
	if got := v.fm.get("assignee").value; got != "" {
		t.Fatalf("an agent was preselected among two: %q", got)
	}
	v.mu.Lock()
	v.fm.get("assignee").value = "agent:" + demoAtlas
	cron := v.fm.get("cron")
	cron.line.Set("0 9 * *")
	v.fm.changed(cron)
	v.fmSubmit(c)
	errShown := cron.err
	v.mu.Unlock()
	if errShown == "" {
		t.Fatal("4-field cron passed validation")
	}

	v.mu.Lock()
	cron.line.Set("30 6 * * 1-5")
	v.fm.get("tz").line.Set("Europe/Berlin")
	v.fm.changed(cron)
	v.mu.Unlock()
	waitFor(t, "cron preview", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return !v.preview.loading && len(v.preview.runs) > 0 })
	v.mu.Lock()
	for _, r := range v.preview.runs {
		lt := r.In(mustLoc(t, "Europe/Berlin"))
		if lt.Hour() != 6 || lt.Minute() != 30 || lt.Weekday() == time.Saturday || lt.Weekday() == time.Sunday {
			t.Errorf("preview run %v is not a weekday 06:30 Berlin", lt)
		}
	}
	v.fmSubmit(c)
	v.mu.Unlock()
	var id string
	waitFor(t, "created", func() bool {
		as, _ := c.Store.Autopilots()
		for _, a := range as {
			if a.Title == "Nightly deps" {
				id = a.ID
				return true
			}
		}
		return false
	})
	waitFor(t, "trigger", func() bool {
		d, st := c.Store.Autopilot(id)
		return st.Loaded && len(d.Triggers) == 1
	})
	d, _ := c.Store.Autopilot(id)
	tr := d.Triggers[0]
	if tr.Kind != "schedule" || deref(tr.CronExpression) != "TZ=Europe/Berlin 30 6 * * 1-5" || deref(tr.Timezone) != "Europe/Berlin" {
		t.Fatalf("trigger %+v cron=%q", tr, deref(tr.CronExpression))
	}
	if got := triggerSummary(&tr); got != "Every weekday 06:30 Europe/Berlin" {
		t.Errorf("summary %q", got)
	}
}

// Rotating a webhook token asks first, then shows the new URL once.
func TestRotateWebhook(t *testing.T) {
	c := openFixture(t, "demo")
	v := newView()
	waitFor(t, "detail", func() bool {
		_, a := c.Store.Autopilots()
		_, b := c.Store.Autopilot(demoAP)
		return a.Loaded && b.Loaded
	})
	old := ""
	if d, _ := c.Store.Autopilot(demoAP); len(d.Triggers) > 0 {
		old = deref(d.Triggers[0].WebhookToken)
	}
	press(v, c, "enter", "R")
	if v.conf == nil || !strings.Contains(v.conf.title, "Rotate") {
		t.Fatalf("no rotate confirm: %+v", v.conf)
	}
	press(v, c, "enter")
	waitFor(t, "one-time sheet", func() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.sheet != nil })
	if !v.sheet.once || v.sheet.url == "" || (old != "" && strings.Contains(v.sheet.url, old)) {
		t.Fatalf("sheet %+v", v.sheet)
	}
	press(v, c, "escape")
	if v.sheet != nil {
		t.Fatal("sheet stayed open")
	}
}

// Selected is the issue of the run under the detail cursor, by identifier; "" on the list and on triggers.
func TestSelectedRunIssue(t *testing.T) {
	c := openFixture(t, "demo")
	v := newView()
	waitFor(t, "detail+runs", func() bool {
		_, a := c.Store.Autopilots()
		_, b := c.Store.Autopilot(demoAP)
		_, r := c.Store.AutopilotRuns(demoAP)
		return a.Loaded && b.Loaded && r.Loaded
	})
	if got := v.Selected(c); got != "" {
		t.Fatalf("list focus: %q", got)
	}
	press(v, c, "enter")
	if got := v.Selected(c); !strings.HasPrefix(v.row, "t:") || got != "" {
		t.Fatalf("trigger row %q: %q", v.row, got)
	}
	press(v, c, "j")
	r := v.run(c, demoAP, strings.TrimPrefix(v.row, "r:"))
	if r == nil || r.IssueID == nil {
		t.Fatalf("j did not land on a run with an issue: row %q", v.row)
	}
	want := ""
	waitFor(t, "run issue", func() bool { is, _ := c.Store.Issue(*r.IssueID); want = is.Identifier; return want != "" })
	if got := v.Selected(c); got != want {
		t.Fatalf("run row: %q want %q", got, want)
	}
}

func mustLoc(t *testing.T, name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Skip("no tzdata:", err)
	}
	return l
}
