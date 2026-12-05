package autopilots

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestDescribeCron(t *testing.T) {
	cases := []struct{ expr, tz, want string }{
		{"0 9 * * 1-5", "UTC", "Every weekday 09:00 UTC"},
		{"TZ=Europe/Berlin 30 18 * * 1,3", "UTC", "Every Mon, Wed 18:30 Europe/Berlin"},
		{"CRON_TZ=Asia/Tokyo 0 7 * * *", "", "Every day 07:00 Asia/Tokyo"},
		{"0 9 * * MON-THU", "UTC", "Every Mon–Thu 09:00 UTC"},
		{"0 10 * * 0,6", "UTC", "Every weekend 10:00 UTC"},
		{"0 9 * * 1-7", "UTC", "Every day 09:00 UTC"},
		{"0 9,17 * * *", "UTC", "Every day 09:00, 17:00 UTC"},
		{"15 * * * *", "UTC", "Every hour at :15 UTC"},
		{"0 */2 * * 1-5", "UTC", "Every 2 hours at :00 on weekdays UTC"},
		{"*/15 * * * *", "UTC", "Every 15 min UTC"},
		{"* * * * *", "", "Every minute UTC"},
		{"0 6 1 * *", "UTC", "Monthly on day 1 06:00 UTC"},
		{"@daily", "UTC", "Every day 00:00 UTC"},
		{"@every 90m", "UTC", "Every 90m UTC"},
		{"0 9 1 * 1", "UTC", "cron 0 9 1 * 1 UTC"}, // dom+dow is an OR: not structured
		{"0 9 * 1 *", "UTC", "cron 0 9 * 1 * UTC"}, // month restricted
		{"5-10 9 * * *", "UTC", "cron 5-10 9 * * * UTC"},
	}
	for _, c := range cases {
		if got := DescribeCron(c.expr, c.tz); got != c.want {
			t.Errorf("DescribeCron(%q,%q) = %q, want %q", c.expr, c.tz, got, c.want)
		}
	}
}

func TestWithTZ(t *testing.T) {
	cases := []struct{ fields, tz, want string }{
		{"0 9 * * 1-5", "Europe/Berlin", "TZ=Europe/Berlin 0 9 * * 1-5"},
		{" 0 9 * * * ", "UTC", "TZ=UTC 0 9 * * *"},
		{"TZ=Asia/Tokyo 0 9 * * *", "UTC", "TZ=Asia/Tokyo 0 9 * * *"}, // an embedded zone is kept, not stacked
		{"0 9 * * *", "", "0 9 * * *"},
		{"0 9 * * *", "Bad Zone", "0 9 * * *"},
	}
	for _, c := range cases {
		if got := withTZ(c.fields, c.tz); got != c.want {
			t.Errorf("withTZ(%q,%q) = %q, want %q", c.fields, c.tz, got, c.want)
		}
	}
}

func TestCronShapeError(t *testing.T) {
	for in, bad := range map[string]bool{"0 9 * * 1-5": false, "@hourly": false, "0 9 * *": true, "": true, "TZ=UTC 0 9 * * * *": true} {
		if got := cronShapeError(in) != ""; got != bad {
			t.Errorf("cronShapeError(%q) flagged=%v, want %v", in, got, bad)
		}
	}
}

func ts(s string) domain.Time {
	if s == "" {
		return domain.Time{}
	}
	t, _ := time.Parse(time.RFC3339, s)
	return domain.Time{Time: t}
}

func ids(as []domain.Autopilot) string {
	var out []string
	for _, a := range as {
		out = append(out, a.ID)
	}
	return strings.Join(out, ",")
}

func TestVisibleScopeFilterSort(t *testing.T) {
	all := []domain.Autopilot{
		{ID: "a", Title: "beta", Status: "active", AssigneeType: "agent", AssigneeID: "x", ExecutionMode: "create_issue", TriggerKinds: []string{"schedule"},
			LastRunAt: ts("2026-12-01T10:00:00Z"), NextRunAt: ts("2026-12-04T09:00:00Z"), CreatedAt: ts("2026-11-01T00:00:00Z"), CreatedByType: "member", CreatedByID: "m1"},
		{ID: "b", Title: "Alpha", Status: "paused", AssigneeType: "squad", AssigneeID: "s", ExecutionMode: "run_only", TriggerKinds: []string{"webhook"},
			CreatedAt: ts("2026-11-03T00:00:00Z"), CreatedByType: "member", CreatedByID: "m2"},
		{ID: "c", Title: "gamma", Status: "active", AssigneeType: "agent", AssigneeID: "x", ExecutionMode: "create_issue", TriggerKinds: []string{"schedule", "webhook"},
			LastRunAt: ts("2026-12-02T10:00:00Z"), NextRunAt: ts("2026-12-03T20:00:00Z"), CreatedAt: ts("2026-11-02T00:00:00Z"), CreatedByType: "agent", CreatedByID: "x"},
	}
	f := func(dim string, vals ...string) filters { x := filters{}; x.set(dim, vals); return x }
	cases := []struct {
		name  string
		scope string
		f     filters
		by    sortField
		desc  bool
		want  string
	}{
		{"default last run desc, never-ran last", "all", filters{}, sortLast, true, "c,a,b"},
		{"last run asc, never-ran first", "all", filters{}, sortLast, false, "b,a,c"},
		{"next run asc, missing last", "all", filters{}, sortNext, false, "c,a,b"},
		{"next run desc, missing still last", "all", filters{}, sortNext, true, "a,c,b"},
		{"name is case-insensitive", "all", filters{}, sortName, false, "b,a,c"},
		{"created desc", "all", filters{}, sortCreated, true, "b,c,a"},
		{"scope paused", "paused", filters{}, sortLast, true, "b"},
		{"scope active", "active", filters{}, sortName, false, "a,c"},
		{"assignee filter", "all", f(dimAssignee, "squad:s"), sortName, false, "b"},
		{"trigger filter matches any kind", "all", f(dimTrigger, "webhook"), sortName, false, "b,c"},
		{"mode filter", "all", f(dimMode, "create_issue"), sortName, false, "a,c"},
		{"creator filter", "all", f(dimCreator, "agent:x"), sortName, false, "c"},
		{"filters AND across dimensions", "all", filters{dimMode: {"create_issue": true}, dimTrigger: {"webhook": true}}, sortName, false, "c"},
	}
	for _, c := range cases {
		if got := ids(visible(all, c.scope, c.f, c.by, c.desc)); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
	if n := (filters{dimMode: {"x": true}, dimTrigger: {}}).active(); n != 1 {
		t.Errorf("active dims = %d", n)
	}
}

func TestSplitRuns(t *testing.T) {
	runs := []domain.AutopilotRun{{ID: "1", Status: "completed"}, {ID: "2", Status: "skipped"}, {ID: "3", Status: "failed"}, {ID: "4", Status: "skipped"}}
	shown, skipped := splitRuns(runs)
	if len(shown) != 2 || shown[0].ID != "1" || shown[1].ID != "3" || len(skipped) != 2 || skipped[0].ID != "2" {
		t.Fatalf("shown %v skipped %v", shown, skipped)
	}
}

func TestParseFilters(t *testing.T) {
	cases := []struct {
		in      string
		wantErr string
		wantOut string
	}{
		{"", "", ""},
		{"[]", "", ""},
		{`[{"event":"pull_request","actions":["opened"],"conditions":[{"path":"sender.login","op":"not_equals","value":"me"}]}]`, "",
			`[{"event":"pull_request","actions":["opened"],"conditions":[{"path":"sender.login","op":"not_equals","value":"me"}]}]`},
		{`{"event":"x"}`, "JSON array", ""},
		{`[{"event":""}]`, "event must not be empty", ""},
		{`[{"event":"x","actions":[" "]}]`, "actions must not be empty", ""},
		{`[{"event":"x","conditions":[{"path":"a..b","op":"exists"}]}]`, "empty segments", ""},
		{`[{"event":"x","conditions":[{"path":"a","op":"in","values":[]}]}]`, "1-100", ""},
		{`[{"event":"x","conditions":[{"path":"a","op":"contains","value":3}]}]`, "non-empty string", ""},
		{`[{"event":"x","conditions":[{"path":"a","op":"exists","value":1}]}]`, "takes no value", ""},
		{`[{"event":"x","conditions":[{"path":"a","op":"regex","value":"y"}]}]`, "op must be", ""},
		{`[{"event":"x","bogus":1}]`, "unknown field", ""},
	}
	for _, c := range cases {
		out, err := parseFilters(c.in)
		if c.wantErr != "" {
			if !strings.Contains(err, c.wantErr) {
				t.Errorf("parseFilters(%s) err %q, want %q", c.in, err, c.wantErr)
			}
			continue
		}
		if err != "" || string(out) != c.wantOut {
			t.Errorf("parseFilters(%s) = %s, %q", c.in, out, err)
		}
	}
}

func TestSummarizeFilters(t *testing.T) {
	raw := json.RawMessage(`[{"event":"pull_request","actions":["opened","reopened"],"conditions":[{"path":"a","op":"exists"}]},{"event":"issues"}]`)
	if got, want := summarizeFilters(raw), "pull_request opened, reopened · 1 condition; issues"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	if got := summarizeFilters(nil); got != "Accepts all events" {
		t.Errorf("empty: %q", got)
	}
}

func TestValidateTemplate(t *testing.T) {
	for in, ok := range map[string]bool{"": true, "Triage {{date}}": true, "{{ date }}": true, "{{user}}": false, "x {{date}} {{title}}": false} {
		if got := validateTemplate(in) == ""; got != ok {
			t.Errorf("validateTemplate(%q) ok=%v want %v", in, got, ok)
		}
	}
}

func TestMaskURL(t *testing.T) {
	u := "https://example.dev/api/webhooks/autopilots/awt_YO8TAu2q_XDV48qVQnNLrFJ6ftr8LVKanoDCqVwwlME"
	got := maskURL(u)
	if got != "https://example.dev/api/webhooks/autopilots/awt_••••••••wlME" || strings.Contains(got, "YO8T") {
		t.Errorf("mask %q", got)
	}
	if maskURL("https://x/short") != "https://x/•••••" {
		t.Errorf("short %q", maskURL("https://x/short"))
	}
}

// The form's focus machine: hidden fields are skipped, enter advances and submits on the last field,
// choices open a chooser, escape cancels.
func TestFormKeys(t *testing.T) {
	mode := choiceField("mode", "Mode", "run_only", modeChoices)
	tmpl := textField("template", "Issue title", "", "", false)
	tmpl.hidden = func() bool { return mode.value != "create_issue" }
	fm := newForm("t", "Save", textField("title", "Name", "", "", true), mode, tmpl, textField("label", "Label", "", "", false))
	key := func(name, text string) formEvent { return fm.Key(tern.Key{Name: name, Text: text}) }

	key("x", "x")
	if fm.get("title").line.String() != "x" {
		t.Fatal("typing did not edit")
	}
	key("enter", "")
	if fm.focused().id != "mode" {
		t.Fatalf("enter moved to %s", fm.focused().id)
	}
	key("tab", "")
	if fm.focused().id != "label" { // template hidden in run_only mode
		t.Fatalf("tab skipped to %s", fm.focused().id)
	}
	fm.Key(tern.Key{Name: "tab", Shift: true})
	key("enter", "") // opens the chooser on the mode field
	if !fm.pick.Open() {
		t.Fatal("enter on a choice did not open the chooser")
	}
	key("up", "")
	key("enter", "") // first item: create_issue
	if mode.value != "create_issue" || fm.focused().id != "template" {
		t.Fatalf("pick: mode=%s focus=%s", mode.value, fm.focused().id)
	}
	key("tab", "")
	if ev := key("enter", ""); ev != formSubmit {
		t.Fatalf("enter on the last field = %v, want submit", ev)
	}
	if ev := fm.Key(tern.Key{Name: "s", Ctrl: true}); ev != formSubmit {
		t.Fatal("ctrl+s did not submit")
	}
	if ev := key("escape", ""); ev != formCancel {
		t.Fatal("escape did not cancel")
	}
}

// The list grid keeps the web's column order and drops to Name + Assignee in a narrow pane; Mode joins
// only on wide pages.
func TestGridCols(t *testing.T) {
	ids := func(cols int) string {
		var out []string
		for _, c := range gridCols(cols) {
			out = append(out, c.id)
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		cols int
		want string
	}{
		{54, "name,who"},
		{83, "name,who"},
		{108, "name,who,trigger,last,next"},
		{160, "name,who,trigger,last,next,mode"},
	} {
		if got := ids(c.cols); got != c.want {
			t.Errorf("%d cols: %s want %s", c.cols, got, c.want)
		}
	}
}
