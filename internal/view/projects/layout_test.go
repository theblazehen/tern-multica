package projects

import (
	"strings"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

func colIDs(cols []column) string {
	ids := make([]string, len(cols))
	for i, c := range cols {
		ids[i] = c.ID
	}
	return strings.Join(ids, ",")
}

func TestTierFor(t *testing.T) {
	for _, tc := range []struct {
		d     app.Density
		width float64
		want  tier
	}{
		{app.Compact, 52, tierCompact},  // 430 px beside the agent
		{app.Normal, 106, tierNormal},   // an 865 px window
		{app.Normal, 64, tierCompact},   // a narrow strip still called Normal
		{app.Wide, 136, tierWide},       // 1440 px with the side panel
		{app.Wide, 110, tierNormal},     // Wide pane, narrow list beside the panel
		{app.Wide, 318, tierWide},       // a 2560 monitor
		{app.Compact, 200, tierCompact}, // density wins downward
	} {
		if got := tierFor(tc.d, tc.width); got != tc.want {
			t.Errorf("tierFor(%v, %v) = %v, want %v", tc.d, tc.width, got, tc.want)
		}
	}
}

func TestListColumns(t *testing.T) {
	for _, tc := range []struct {
		name     string
		t        tier
		width    float64
		archived bool
		want     string
	}{
		{"compact 430", tierCompact, 52, false, "progress,lead"},
		{"compact too narrow: the avatar goes, progress stays", tierCompact, 30, false, "progress"},
		{"normal 865", tierNormal, 106, false, "status,priority,progress,lead,due,activity"},
		{"normal strip: activity then due drop", tierNormal, 80, false, "status,priority,progress,lead"},
		{"normal very narrow: priority and lead go too", tierNormal, 60, false, "status,progress"},
		{"normal archived scope adds when", tierNormal, 106, true, "status,priority,progress,lead,due,activity,archived"},
		{"wide beside the panel at 1440: the issue count drops", tierWide, 136, false, "status,priority,progress,lead,start,due,activity"},
		{"wide monitor: everything", tierWide, 318, false, "status,priority,progress,lead,start,due,activity,issues"},
	} {
		cols := listColumns(tc.t, tc.width, tc.archived)
		if got := colIDs(cols); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		if room := tc.width - rowPad - glyphW - cellGap - titleMin; len(cols) > 1 && colsW(cols) > room {
			t.Errorf("%s: columns take %v cells, the title needs %v", tc.name, colsW(cols), titleMin)
		}
	}
}

func TestListWidthAndSide(t *testing.T) {
	for _, tc := range []struct {
		sz     app.Size
		beside bool
		width  float64
	}{
		{app.Size{Cols: 54, Density: app.Compact}, false, 52},
		{app.Size{Cols: 108, Density: app.Normal}, false, 106},
		{app.Size{Cols: 180, Density: app.Wide}, true, 136},
		{app.Size{Cols: 320, Density: app.Wide}, true, 276},
	} {
		if got := sideBeside(tc.sz); got != tc.beside {
			t.Errorf("sideBeside(%d cols) = %v, want %v", tc.sz.Cols, got, tc.beside)
		}
		if got := listWidth(tc.sz, tc.beside); got != tc.width {
			t.Errorf("listWidth(%d cols) = %v, want %v", tc.sz.Cols, got, tc.width)
		}
	}
}

func TestBarStep(t *testing.T) {
	for in, want := range map[int]int{-3: 0, 0: 0, 1: 5, 2: 5, 7: 5, 8: 10, 10: 10, 50: 50, 52: 50, 53: 55, 96: 95, 97: 95, 99: 95, 100: 100, 120: 100} {
		if got := barStep(in); got != want {
			t.Errorf("barStep(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestProgressFigures(t *testing.T) {
	for _, tc := range []struct {
		pr         domain.ProjectProgress
		pct, done  string
		percentNum int
	}{
		{domain.ProjectProgress{}, "—", "", 0},
		{domain.ProjectProgress{Scope: 19, Completed: 2, Percent: 10}, "10%", "2/19", 10},
		{domain.ProjectProgress{Scope: 4, Completed: 1}, "25%", "1/4", 25}, // no server percent: computed
		{domain.ProjectProgress{Scope: 3, Completed: 3, Percent: 100}, "100%", "3/3", 100},
		{domain.ProjectProgress{Scope: 2, Completed: 0}, "0%", "0/2", 0},
		{domain.ProjectProgress{Scope: 2, Completed: 2, Percent: 140}, "100%", "2/2", 100}, // clamped
	} {
		if got := pctText(tc.pr); got != tc.pct {
			t.Errorf("pctText(%+v) = %q, want %q", tc.pr, got, tc.pct)
		}
		if got := doneText(tc.pr); got != tc.done {
			t.Errorf("doneText(%+v) = %q, want %q", tc.pr, got, tc.done)
		}
		if got := percent(tc.pr); got != tc.percentNum {
			t.Errorf("percent(%+v) = %d, want %d", tc.pr, got, tc.percentNum)
		}
	}
}

func TestAgoShort(t *testing.T) {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		ago  time.Duration
		want string
	}{
		{20 * time.Second, "now"},
		{12 * time.Minute, "12m"},
		{64 * time.Minute, "1h"},
		{23 * time.Hour, "23h"},
		{7*24*time.Hour + 20*time.Hour, "1w"},
		{3 * 24 * time.Hour, "3d"},
		{34 * 24 * time.Hour, "4w"},
		{40 * 24 * time.Hour, "Oct 25"},
		{400 * 24 * time.Hour, "Oct 30 2025"},
	} {
		if got := agoShort(now.Add(-tc.ago), now); got != tc.want {
			t.Errorf("agoShort(-%v) = %q, want %q", tc.ago, got, tc.want)
		}
	}
	if got := agoShort(time.Time{}, now); got != "" {
		t.Errorf("zero time: %q", got)
	}
}

func TestGist(t *testing.T) {
	md := "# Platform\n\nKeep the **API** fast, see [the board](https://x/y).\n\n| Product | Where |\n|---|---|\n| API | x |\n\n- keep `api` green\n---\n> quoted"
	want := "Platform Keep the API fast, see the board. keep api green quoted"
	if got := gist(md); got != want {
		t.Errorf("gist = %q\nwant %q", got, want)
	}
}

func TestIssueEntriesAndFolds(t *testing.T) {
	is := func(id, st string) *domain.Issue { return &domain.Issue{ID: id, Identifier: id, Status: st} }
	xs := []*domain.Issue{is("A", "todo"), is("B", "todo"), is("C", "in_progress"), is("D", "done")}
	str := func(es []issueEntry) string {
		var b []string
		for _, e := range es {
			if e.issue == nil {
				b = append(b, "["+e.status+" "+string(rune('0'+e.count))+"]")
			} else {
				b = append(b, e.issue.Identifier)
			}
		}
		return strings.Join(b, " ")
	}
	if got, want := str(issueEntries(xs, nil)), "[todo 2] A B [in_progress 1] C [done 1] D"; got != want {
		t.Errorf("entries %q, want %q", got, want)
	}
	folded := map[string]bool{"todo": true}
	if got, want := str(issueEntries(xs, folded)), "[todo 2] [in_progress 1] C [done 1] D"; got != want {
		t.Errorf("folded entries %q, want %q (the head keeps its count)", got, want)
	}
	var vis []string
	for _, x := range visibleIssues(xs, folded) {
		vis = append(vis, x.Identifier)
	}
	if got := strings.Join(vis, ","); got != "C,D" {
		t.Errorf("visibleIssues = %s, want C,D", got)
	}
	if issueEntries(nil, nil) != nil {
		t.Error("no issues: no entries")
	}
}

func TestDayLabel(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{now.Add(-2 * time.Hour), "Today"},
		{time.Date(2026, 12, 3, 23, 30, 0, 0, time.Local), "Yesterday"},
		{time.Date(2026, 11, 30, 9, 0, 0, 0, time.Local), "Mon, Nov 30"},
		{time.Date(2025, 12, 30, 9, 0, 0, 0, time.Local), "Tue, Dec 30 2025"},
	} {
		if got := dayLabel(tc.at, now); got != tc.want {
			t.Errorf("dayLabel(%v) = %q, want %q", tc.at, got, tc.want)
		}
	}
}
