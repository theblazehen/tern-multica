package kit

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func TestPaletteSlot(t *testing.T) {
	cases := map[string]string{
		// every preset lands on its own slot (palette.test.ts)
		"#6b7280": "gray", "#ef4444": "red", "#f97316": "orange", "#eab308": "yellow", "#22c55e": "green",
		"#14b8a6": "teal", "#3b82f6": "blue", "#6366f1": "indigo", "#a855f7": "purple", "#ec4899": "pink",
		// pale and dark shades stay with their hue; low chroma is gray
		"#fecaca": "red", "#7f1d1d": "red", "#bfdbfe": "blue", "#1e3a8a": "blue", "#dcfce7": "green",
		"#ffffff": "gray", "#000000": "gray", "#888888": "gray", "#9ca3af": "gray",
		// no leading #, upper case, surrounding space
		"F97316": "orange", " #3B82F6 ": "blue",
		// not a hex
		"": "gray", "red": "gray", "#12345": "gray", "#gggggg": "gray",
	}
	for in, want := range cases {
		if got := PaletteSlot(in); got != want {
			t.Errorf("PaletteSlot(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLabelTextColor(t *testing.T) {
	dark, light := "#111827", "#f9fafb"
	cases := map[string]string{
		"#ffffff": dark, "#000000": light, "#eab308": dark, "#f97316": dark, "#22c55e": light,
		"#14b8a6": light, "#3b82f6": light, "#6b7280": light, "#fecaca": dark, "nope": dark,
		// the 0.55 luminance boundary: 140/255 = 0.549 is light text, 141/255 = 0.553 dark
		"#8c8c8c": light, "#8d8d8d": dark,
	}
	for in, want := range cases {
		if got := LabelTextColor(in); got != want {
			t.Errorf("LabelTextColor(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInitials(t *testing.T) {
	cases := map[string]string{
		"Maya": "M", "Tomas Berg": "TB", "atlas": "A", "ada lovelace byron": "AL", "  spaced   out ": "SO",
		"": "?", "   ": "?", "élodie roux": "ÉR", "multica-worker": "M", "(bot) helper": "(H", "42 things": "4T",
	}
	for in, want := range cases {
		if got := Initials(in); got != want {
			t.Errorf("Initials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStatusMapping(t *testing.T) {
	type row struct {
		cat       domain.StatusCategory
		tone, dot ui.Tone
		key       string
	}
	rows := []row{
		{domain.CategoryBacklog, ui.ToneMuted, ui.ToneMuted, "backlog"},
		{domain.CategoryTodo, ui.ToneMuted, ui.ToneNeutral, "todo"},
		{domain.CategoryInProgress, ui.ToneWarning, ui.ToneWarning, "in_progress"},
		{domain.CategoryInReview, ui.ToneSuccess, ui.ToneSuccess, "in_review"},
		{domain.CategoryDone, ui.ToneInfo, ui.ToneInfo, "done"},
		{domain.CategoryBlocked, ui.ToneError, ui.ToneError, "blocked"},
		{domain.CategoryCancelled, ui.ToneMuted, ui.ToneUser, "cancelled"},
		{"custom-unknown", ui.ToneMuted, ui.ToneMuted, "todo"},
	}
	seen := map[ui.Tone]domain.StatusCategory{}
	for _, r := range rows {
		if got := StatusTone(r.cat); got != r.tone {
			t.Errorf("StatusTone(%s) = %s, want %s", r.cat, got, r.tone)
		}
		if got := StatusDot(r.cat); got != r.dot {
			t.Errorf("StatusDot(%s) = %s, want %s", r.cat, got, r.dot)
		}
		if got := statusKey(r.cat); got != r.key {
			t.Errorf("statusKey(%s) = %s, want %s", r.cat, got, r.key)
		}
		if r.cat != "custom-unknown" {
			if prev, dup := seen[r.dot]; dup {
				t.Errorf("StatusDot(%s) = %s collides with %s: the theme cannot tell them apart", r.cat, r.dot, prev)
			}
			seen[r.dot] = r.cat
		}
	}
	if _, used := seen[ui.ToneAccent]; used {
		t.Error("accent is reserved for a live run")
	}
}

func TestPriorityMapping(t *testing.T) {
	cases := []struct {
		p          domain.Priority
		key, name  string
		dot, mtone ui.Tone
	}{
		{domain.PriorityUrgent, "urgent", "Urgent", ui.ToneError, ui.ToneError},
		{domain.PriorityHigh, "high", "High", ui.ToneUser, ui.ToneWarning},
		{domain.PriorityMedium, "medium", "Medium", ui.ToneWarning, ui.ToneWarning},
		{domain.PriorityLow, "low", "Low", ui.ToneInfo, ui.ToneInfo},
		{domain.PriorityNone, "none", "No priority", ui.ToneMuted, ui.ToneMuted},
		{"", "none", "No priority", ui.ToneMuted, ui.ToneMuted},
	}
	for _, c := range cases {
		if got := priorityKey(c.p); got != c.key {
			t.Errorf("priorityKey(%q) = %q, want %q", c.p, got, c.key)
		}
		if got := PriorityName(c.p); got != c.name {
			t.Errorf("PriorityName(%q) = %q, want %q", c.p, got, c.name)
		}
		if got := PriorityDot(c.p); got != c.dot {
			t.Errorf("PriorityDot(%q) = %q, want %q", c.p, got, c.dot)
		}
		if _, got := PriorityMark(c.p); got != c.mtone {
			t.Errorf("PriorityMark(%q) tone = %q, want %q", c.p, got, c.mtone)
		}
	}
}

// nodeJSON is the JSON of an element's props (the classes and data-* attributes the theme reads).
func nodeJSON(t *testing.T, n tern.Node) string {
	t.Helper()
	b, err := json.Marshal(n.Props)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGlyphHooks(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want []string
	}{
		{"status", nodeJSON(t, StatusIcon(domain.CategoryInReview, ui.SizeXS).Node()), []string{`"class":"mc-st"`, `"data-s":"in_review"`, `"data-z":"12"`}},
		{"status default size", nodeJSON(t, StatusIcon("weird", "").Node()), []string{`"data-s":"todo"`, `"data-z":"14"`}},
		{"priority", nodeJSON(t, PriorityIcon(domain.PriorityHigh, ui.SizeSM).Node()), []string{`"class":"mc-pr"`, `"data-p":"high"`, `"title":"High"`}},
		{"label", nodeJSON(t, LabelChip("Invoices", "#22c55e").Node()), []string{`"class":"mc-lbl"`, `"data-c":"green"`, `"data-ink":"light"`, `"text":"Invoices"`}},
		{"label dark ink", nodeJSON(t, LabelChip("Warn", "#fde047").Node()), []string{`"data-c":"yellow"`, `"data-ink":"dark"`}},
		{"member avatar", nodeJSON(t, Avatar("Tomas Berg", KindMember, ui.SizeMD).Node()), []string{`"class":"mc-av"`, `"data-k":"member"`, `"data-z":"24"`, `"text":"TB"`, `"title":"Tomas Berg"`}},
		{"agent avatar", nodeJSON(t, AvatarOf(Actor{Name: "Atlas", Kind: KindAgent, Presence: ui.ToneSuccess}, "").Node()), []string{`"data-k":"agent"`, `"data-p":"success"`, `"data-z":"20"`}},
		{"unknown kind", nodeJSON(t, Avatar("x", "system", ui.SizeXS).Node()), []string{`"data-k":"member"`, `"data-z":"16"`}},
	}
	for _, c := range cases {
		for _, w := range c.want {
			if !strings.Contains(c.got, w) {
				t.Errorf("%s: %s lacks %s", c.name, c.got, w)
			}
		}
	}
	if strings.Contains(nodeJSON(t, Avatar("Atlas", KindAgent, "").Node()), `"text"`) {
		t.Error("agent avatars draw the bot face, not initials")
	}
}

func TestLabelChipsOverflow(t *testing.T) {
	ls := []domain.Label{{Name: "a", Color: "#ef4444"}, {Name: "b", Color: "#3b82f6"}, {Name: "c"}, {Name: "d"}}
	if got := len(LabelChips(ls, 0)); got != 4 {
		t.Errorf("max 0 keeps all: got %d", got)
	}
	got := LabelChips(ls, 2)
	if len(got) != 3 || !strings.Contains(nodeJSON(t, got[2].Node()), `"text":"+2"`) {
		t.Errorf("max 2: want a, b, +2; got %d chips", len(got))
	}
}

func TestVariantAndColumns(t *testing.T) {
	if VariantFor(app.Size{Density: app.Wide, Master: true}) != VariantMaster ||
		VariantFor(app.Size{Density: app.Compact}) != VariantCompact ||
		VariantFor(app.Size{Density: app.Wide}) != VariantWide ||
		VariantFor(app.Size{Density: app.Normal}) != VariantNormal {
		t.Error("VariantFor")
	}
	ids := func(cs []ui.Column) string {
		s := make([]string, len(cs))
		for i, c := range cs {
			s[i] = c.ID
		}
		return strings.Join(s, ",")
	}
	cases := map[string]string{
		ids(IssueColumns(VariantCompact, true)): "prio,id,title,who",
		ids(IssueColumns(VariantMaster, true)):  "prio,id,title,due,who",
		ids(IssueColumns(VariantNormal, true)):  "prio,id,title,labels,project,due,who",
		ids(IssueColumns(VariantNormal, false)): "prio,id,title,status,labels,project,due,who",
		ids(IssueCols(app.Wide)):                "prio,id,title,status,labels,project,due,who",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("columns %s, want %s", got, want)
		}
	}
}

func TestProgressQuarters(t *testing.T) {
	cases := []struct{ done, total, want int }{
		{0, 0, 0}, {0, 3, 0}, {1, 3, 1}, {2, 3, 3}, {3, 3, 4}, {5, 3, 4}, {1, 100, 1}, {99, 100, 3}, {1, 2, 2}, {1, 4, 1}, {3, 4, 3}, {-1, 3, 0},
	}
	for _, c := range cases {
		if got := progressQuarters(c.done, c.total); got != c.want {
			t.Errorf("progressQuarters(%d, %d) = %d, want %d", c.done, c.total, got, c.want)
		}
	}
	if s := nodeJSON(t, ProgressChip(3, 3).Node()); !strings.Contains(s, `"class":"mc-prog"`) {
		t.Errorf("ProgressChip hooks: %s", s)
	}
}

func TestRowMark(t *testing.T) {
	cases := map[[2]bool]ui.Mark{{false, false}: "", {true, false}: "sel", {false, true}: "cursor", {true, true}: "sel cursor"}
	for in, want := range cases {
		if got := rowMark(in[0], in[1]); got != want {
			t.Errorf("rowMark(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestAgoShort(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		t    time.Time
		want string
	}{
		{time.Time{}, "—"},
		{now.Add(-20 * time.Second), "now"},
		{now.Add(-64 * time.Minute), "1h"},
		{now.Add(-(6*24 + 23) * time.Hour), "6d"},
		{now.Add(125 * time.Minute), "in 2h"},
		{now.Add(-12 * time.Minute), "12m"},
	}
	for _, c := range cases {
		if got := AgoShort(c.t, now); got != c.want {
			t.Errorf("AgoShort(%v) = %q (Ago %q), want %q", now.Sub(c.t), got, Ago(c.t, now), c.want)
		}
	}
}

func TestIssueLineNoProject(t *testing.T) {
	q := &query.Context{Projects: map[string]*domain.Project{"p1": {Title: "Glosso Android port"}}}
	is := domain.Issue{Identifier: "NW-1", Title: "t", ProjectID: new("p1")}
	has := func(o LineOpts) bool {
		return strings.Contains(treeText(IssueLine(q, &is, time.Now(), o).Node()), "Glosso")
	}
	for _, v := range []Variant{VariantNormal, VariantWide} {
		if !has(LineOpts{Variant: v}) || has(LineOpts{Variant: v, NoProject: true}) {
			t.Errorf("variant %d: the project shows by default and NoProject hides it", v)
		}
	}
	if !has(LineOpts{Variant: VariantMaster, TwoLine: true}) || has(LineOpts{Variant: VariantMaster, TwoLine: true, NoProject: true}) {
		t.Error("two-line: NoProject hides the project")
	}
}

// treeText is every prop of a node tree as JSON, children included.
func treeText(n tern.Node) string {
	var b strings.Builder
	b.WriteString(fmt.Sprint(n.Props))
	for _, c := range n.Children {
		if c != nil {
			b.WriteString(treeText(c.Node()))
		}
	}
	return b.String()
}
