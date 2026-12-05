package projects

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
)

func openFixture(t *testing.T, name string) *app.Ctx {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "fixtures", name)
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixture missing")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	waitFor(t, func() bool {
		_, a := s.AllProjects()
		_, b := s.Issues()
		_, c := s.Statuses()
		return a.Loaded && b.Loaded && c.Loaded
	})
	return &app.Ctx{Store: s}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// checkKeys fails on duplicate sibling keys (Tern refuses such a frame).
func checkKeys(t *testing.T, path string, n tern.Node) {
	t.Helper()
	seen := map[string]bool{}
	for i, ch := range n.Children {
		if ch == nil {
			continue
		}
		cn := ch.Node()
		k := fmt.Sprint(i)
		if v, ok := cn.Props["key"]; ok {
			k = fmt.Sprint(v)
		}
		if seen[k] {
			t.Errorf("duplicate key %s.%s", path, k)
		}
		seen[k] = true
		checkKeys(t, path+"."+k, cn)
	}
	for name, s := range n.Slots {
		if s != nil {
			checkKeys(t, path+"."+name, s.Node())
		}
	}
}

var sizes = []app.Size{
	{Cols: 54, Rows: 80, Density: app.Compact}, // 430 px beside the agent
	{Cols: 108, Rows: 80, Density: app.Normal}, // an 865 px window
	{Cols: 108, Rows: 30, Density: app.Normal}, // a strip under the agent
	{Cols: 180, Rows: 50, Density: app.Wide},   // 1440x900
	{Cols: 320, Rows: 86, Density: app.Wide},   // a 2560 monitor
}

func plain(t *testing.T, c *app.Ctx, v *View, sz app.Size) string {
	t.Helper()
	els := v.Render(c, sz)
	checkKeys(t, fmt.Sprint(sz.Cols), tern.Nodes(els).Node())
	if o := v.Overlay(c, sz); o != nil {
		checkKeys(t, "layer", o.Node())
	}
	return tern.Plain(tern.View{Main: tern.Nodes(els)}, sz.Cols)
}

// findRow is the first ui.Row with this key and role in a rendered tree.
func findRow(els []tern.Element, key, role string) *ui.Row {
	for _, e := range els {
		switch n := e.(type) {
		case ui.Row:
			if n.Key == key && n.Role == role {
				return &n
			}
			if r := findRow(n.Children, key, role); r != nil {
				return r
			}
		case ui.Col:
			if r := findRow(n.Children, key, role); r != nil {
				return r
			}
		case ui.Scroll:
			if r := findRow(n.Children, key, role); r != nil {
				return r
			}
		}
	}
	return nil
}

func TestRenderEveryDensityAndTab(t *testing.T) {
	for _, fx := range []string{"demo"} {
		c := openFixture(t, fx)
		v := New()
		xs, _ := v.visible(c)
		if len(xs) == 0 {
			t.Fatalf("%s: no projects", fx)
		}
		for _, sz := range sizes {
			v.detail = ""
			out := plain(t, c, v, sz)
			if !strings.Contains(out, xs[0].Title) {
				t.Errorf("%s %d cols: list misses %q:\n%s", fx, sz.Cols, xs[0].Title, out)
			}
			if hasHead := strings.Contains(out, "Status"); hasHead == (sz.Density == app.Compact) {
				t.Errorf("%s %d cols: column header shown=%v at %v", fx, sz.Cols, hasHead, sz.Density)
			}
			if sz.Density != app.Compact && !strings.Contains(out, "Last activity") {
				t.Errorf("%s %d cols: the selected project's properties are missing", fx, sz.Cols)
			}
			v.openDetail(xs[0].ID)
			for _, tab := range tabs {
				v.tab = tab
				out := plain(t, c, v, sz)
				if !strings.Contains(out, "Projects") || !strings.Contains(out, xs[0].Title) {
					t.Errorf("%s %d cols %s: breadcrumb missing:\n%s", fx, sz.Cols, tab, out)
				}
			}
		}
	}
}

func TestPointerSelectThenOpen(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	sz := app.Size{Cols: 108, Rows: 80, Density: app.Normal}
	xs, _ := v.visible(c)
	second := xs[1].ID
	row := findRow(v.Render(c, sz), second, kit.RoleRow)
	if row == nil || row.OnClick == nil {
		t.Fatal("no clickable row for the second project")
	}
	if row.Mark != "" {
		t.Errorf("unselected row marked %q", row.Mark)
	}
	row.OnClick(nil)
	if v.cursor != second || v.detail != "" {
		t.Fatalf("first click: cursor %q detail %q, want the row selected only", v.cursor, v.detail)
	}
	row = findRow(v.Render(c, sz), second, kit.RoleRow)
	if row.Mark != kit.MarkSel {
		t.Errorf("selected row mark %q, want %q", row.Mark, kit.MarkSel)
	}
	row.OnClick(nil)
	if v.detail != second {
		t.Errorf("second click: detail %q, want %q", v.detail, second)
	}
}

func TestHeaderClickSorts(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	sz := app.Size{Cols: 108, Rows: 80, Density: app.Normal}
	h := findRow(v.Render(c, sz), colProgress, roleHC)
	if h == nil || h.OnClick == nil {
		t.Fatal("no sortable progress header")
	}
	h.OnClick(nil)
	if v.sortField != "progress" || v.desc != DefaultDesc("progress") {
		t.Fatalf("after a click: %s desc=%v", v.sortField, v.desc)
	}
	findRow(v.Render(c, sz), colProgress, roleHC).OnClick(nil)
	if v.sortField != "progress" || v.desc == DefaultDesc("progress") {
		t.Errorf("a second click reverses: %s desc=%v", v.sortField, v.desc)
	}
	if h := findRow(v.Render(c, sz), colProgress, roleHC); h.Mark != "on" {
		t.Errorf("active sort head mark %q, want on", h.Mark)
	}
}

func TestDetailKeys(t *testing.T) {
	c := openFixture(t, "demo")
	v := New()
	xs, _ := v.visible(c)
	v.Key(c, tern.Key{Name: "enter"})
	if v.detail != xs[0].ID {
		t.Fatalf("enter: detail %q, want %q", v.detail, xs[0].ID)
	}
	v.Key(c, tern.Key{Name: "l", Shift: true})
	if v.pickFor != "lead" || !v.pick.Open() || v.tab != tabOverview {
		t.Errorf("⇧L: pick %q open=%v tab %s, want the lead picker on the overview", v.pickFor, v.pick.Open(), v.tab)
	}
	v.Key(c, tern.Key{Name: "escape"})
	v.Key(c, tern.Key{Name: "l"})
	if v.tab != tabIssues {
		t.Errorf("l: tab %s, want issues", v.tab)
	}
	v.Key(c, tern.Key{Name: "h"})
	if v.tab != tabOverview {
		t.Errorf("h: tab %s, want overview", v.tab)
	}
	v.Key(c, tern.Key{Name: "escape"})
	if v.detail != "" {
		t.Errorf("esc: still in %q", v.detail)
	}
}
