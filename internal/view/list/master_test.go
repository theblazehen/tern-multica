package list

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// recPanel is an app.IssuePanel that records use and renders a recognisable marker.
type recPanel struct {
	app.IssuePanel
	ident          string
	opens, renders int
}

const panelMarker = "EMBEDDED-DETAIL-PANEL"

func (p *recPanel) Open(_ *app.Ctx, ident string) { p.ident = ident; p.opens++ }
func (p *recPanel) Ident() string                 { return p.ident }
func (p *recPanel) Capturing() bool               { return false }
func (p *recPanel) Overlay(*app.Ctx, app.Size) tern.Element {
	return ui.Text{Common: ui.Common{Key: "panel-overlay"}, Spans: []ui.Span{{T: panelMarker}}}
}
func (p *recPanel) Render(*app.Ctx, app.Size) tern.Element {
	p.renders++
	return ui.Text{Common: ui.Common{Key: "panel"}, Spans: []ui.Span{{T: panelMarker}}}
}

func withPanel(t *testing.T) *recPanel {
	t.Helper()
	p := &recPanel{}
	prev := app.NewIssuePanel
	app.NewIssuePanel = func() app.IssuePanel { return p }
	t.Cleanup(func() { app.NewIssuePanel = prev })
	return p
}

func encode(t *testing.T, els []tern.Element) string {
	t.Helper()
	b, err := json.Marshal(ui.Nodes(els...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// issueLines returns the list layout's row elements (group bars, issue rows, more rows) by key.
func issueLines(els []tern.Element) (map[string]ui.Common, []tern.Element, bool) {
	for _, e := range els {
		col, ok := e.(ui.Col)
		if !ok || col.Key != "issues" {
			continue
		}
		byKey := map[string]ui.Common{}
		for _, ch := range col.Children {
			switch x := ch.(type) {
			case ui.Row:
				byKey[x.Key] = x.Common
			case ui.Col:
				byKey[x.Key] = x.Common
			}
		}
		return byKey, col.Children, true
	}
	return nil, nil, false
}

func TestLayout(t *testing.T) {
	for _, kind := range []string{kindList, kindMine} {
		if got := app.LayoutOf(newView(kind)); got != app.PaneListDetail {
			t.Errorf("%s: LayoutOf = %v, want PaneListDetail", kind, got)
		}
	}
}

// TestMasterRendersOnlyTheList: at Size.Master no density embeds the issue panel (nor its overlay,
// nor the compact drill-in), while the same view without Master still does at Normal and Wide.
func TestMasterRendersOnlyTheList(t *testing.T) {
	st := openFixture(t, "demo") // the real fixture's user has no issues of their own (empty My issues)
	c := &app.Ctx{Store: st}
	sizes := []app.Size{
		{Cols: 45, Rows: 120, Density: app.Compact},
		{Cols: 100, Rows: 120, Density: app.Normal},
		{Cols: 200, Rows: 120, Density: app.Wide},
	}
	for _, kind := range []string{kindList, kindMine} {
		for _, sz := range sizes {
			p := withPanel(t)
			v := newView(kind)
			if kind == kindMine {
				v.rel = "all"
			}
			v.Render(c, sz) // standalone first: the panel is embedded except at Compact
			if sz.Density != app.Compact && p.renders == 0 {
				t.Fatalf("%s/%s standalone: the embedded panel was not rendered", kind, sz.Density)
			}
			// a focused drill-in left over from standalone use must not survive into master mode
			v.detailFocus, p.ident = true, "NW-1"
			msz := sz
			msz.Master = true
			p.renders = 0
			els := v.Render(c, msz)
			js := encode(t, els)
			for _, key := range []string{`"key":"detail"`, `"key":"detcol"`, `"key":"detrule"`, `"key":"md"`, `"key":"back"`, panelMarker} {
				if strings.Contains(js, key) {
					t.Errorf("%s/%s master: render contains %s", kind, sz.Density, key)
				}
			}
			if p.renders != 0 {
				t.Errorf("%s/%s master: panel rendered %d times", kind, sz.Density, p.renders)
			}
			if o := v.Overlay(c, msz); o != nil {
				t.Errorf("%s/%s master: overlay %v, want nil", kind, sz.Density, o)
			}
			byKey, kids, ok := issueLines(els)
			if !ok || len(kids) == 0 {
				t.Fatalf("%s/%s master: no issue rows", kind, sz.Density)
			}
			narrow := sz.Density == app.Compact
			two := 0
			for _, cm := range byKey {
				if cm.Role == kit.RoleRow2 {
					two++
				}
			}
			if narrow != (two > 0) {
				t.Errorf("%s/%s master: %d two-line rows (narrow pane expected: %v)", kind, sz.Density, two, narrow)
			}
			if got := strings.Contains(js, `"key":"tabsrow"`); got != narrow {
				t.Errorf("%s/%s master: scope tabs on their own row=%v, want %v", kind, sz.Density, got, narrow)
			}
		}
	}
}

// TestMasterSelectionAndOpen: in master mode Selected/Cursor follow j/k and pointer selection,
// Enter hands the cursor issue to OnOpen (or is left to the shell without one), the embedded
// panel is never opened, and selection with the batch bar works in the narrow pane.
func TestMasterSelectionAndOpen(t *testing.T) {
	st := openFixture(t, "demo")
	c := &app.Ctx{Store: st}
	p := withPanel(t)
	sz := app.Size{Cols: 45, Rows: 120, Density: app.Compact, Master: true}
	v := newView(kindList)
	els := v.Render(c, sz)

	first := v.Selected(c)
	if first == "" || first != v.Cursor(c) {
		t.Fatalf("first frame: Selected %q Cursor %q", first, v.Cursor(c))
	}
	r, _ := v.cursorRow()
	if r.issue == nil || r.issue.Identifier != first {
		t.Fatalf("Selected %q is not the cursor row %+v", first, r)
	}

	if used := v.Key(c, tern.Key{Name: "enter"}); used {
		t.Error("enter without OnOpen: the view used it; the shell should get it")
	}
	var opened []string
	v.SetOnOpen(func(ident string) { opened = append(opened, ident) })

	v.Key(c, tern.Key{Name: "j"})
	second := v.Selected(c)
	if r, _ := v.cursorRow(); r.kind == rowIssue && (second == first || second != r.issue.Identifier) {
		t.Fatalf("after j: Selected %q (first %q, cursor row %q)", second, first, r.issue.Identifier)
	}
	if !v.Key(c, tern.Key{Name: "enter"}) || !slices.Equal(opened, []string{second}) {
		t.Fatalf("enter with OnOpen: opened %v, want [%s]", opened, second)
	}

	// pointer: click a row, double-click it
	byKey, _, _ := issueLines(els)
	var target, targetIdent string
	for _, row := range v.rows {
		if _, drawn := byKey[row.id]; drawn && row.kind == rowIssue && row.issue.Identifier != second {
			target, targetIdent = row.id, row.issue.Identifier
		}
	}
	if target == "" {
		t.Fatal("no drawn issue row to click")
	}
	byKey[target].OnClick(&tern.Action{})
	if got := v.Selected(c); got != targetIdent {
		t.Fatalf("pointer select: Selected %q, want %q", got, targetIdent)
	}
	byKey[target].OnDblClick(&tern.Action{})
	if opened[len(opened)-1] != targetIdent {
		t.Fatalf("double-click: opened %v, want last %s", opened, targetIdent)
	}

	// Open (c.Navigate hand-off) moves the cursor and hands the issue to the shell
	if !v.Open(c, first) || v.Selected(c) != first || opened[len(opened)-1] != first {
		t.Fatalf("Open(%s): Selected %q, opened %v", first, v.Selected(c), opened)
	}
	if p.opens != 0 || v.detailFocus {
		t.Fatalf("master mode opened the embedded panel (%d opens, focus %v)", p.opens, v.detailFocus)
	}

	// selection + the inline batch bar in the narrow pane (Status + More), no floating overlay
	v.Key(c, tern.Key{Name: "x"})
	v.Key(c, tern.Key{Name: "j", Shift: true})
	els = v.Render(c, sz)
	if len(v.sel) != 2 {
		t.Fatalf("picked %d rows, want 2", len(v.sel))
	}
	if js := encode(t, els); !strings.Contains(js, `"key":"batchrow"`) {
		t.Error("narrow batch bar missing")
	}
	plain := tern.Plain(tern.View{Main: ui.Nodes(els...)}, 60)
	if !strings.Contains(plain, "2 selected") || !strings.Contains(plain, "Status") || strings.Contains(plain, "Priority") {
		t.Errorf("narrow batch bar: want \"2 selected\" + Status, Priority folded into More:\n%s", firstLines(plain, 6))
	}
	if o := v.Overlay(c, sz); o != nil {
		t.Errorf("master batch bar floats: overlay %v", o)
	}
	if v.Selected(c) == "" {
		t.Error("Selected empty while selecting")
	}
}
