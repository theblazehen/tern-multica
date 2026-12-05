package inbox

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

// demoInbox opens the demo fixture and waits for its rows.
func demoInbox(t *testing.T) (*app.Ctx, *store.Store) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "fixtures", "demo")
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixtures/demo missing")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	st, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if items, s := st.Inbox(); s.Loaded && len(Rows(items, Filters{}, st.Now(), "")) >= 4 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("demo inbox did not load")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return &app.Ctx{Store: st}, st
}

// walk visits every node of a tree, slots included.
func walk(els []tern.Element, fn func(tern.Node)) {
	for _, e := range els {
		if e == nil {
			continue
		}
		n := e.Node()
		fn(n)
		walk(n.Children, fn)
		for _, s := range n.Slots {
			walk([]tern.Element{s}, fn)
		}
	}
}

func prop(n tern.Node, k string) string {
	if v, ok := n.Props[k]; ok {
		return fmt.Sprint(v)
	}
	return ""
}

var masterSz = app.Size{Cols: 52, Rows: 90, Density: app.Compact, Master: true}

// In the mail layout the inbox is the message list alone: two-line rows (one per issue, the selected one
// marked), the toolbar with the row's actions, no table, no notification card, no issue panel.
func TestMasterRender(t *testing.T) {
	c, st := demoInbox(t)
	items, _ := st.Inbox()
	rows := Rows(items, Filters{}, st.Now(), "")

	v := New()
	v.panel = fakePanel{ident: "NW-1"} // a panel the view must not draw in the mail layout
	if app.LayoutOf(v) != app.PaneListDetail {
		t.Fatal("inbox is not a list-detail view")
	}
	v.Render(c, masterSz)
	v.Key(c, tern.Key{Name: "j", Text: "j"})
	els := v.Render(c, masterSz)

	var rowKeys, marked, kinds []string
	tools := map[string]bool{}
	walk(els, func(n tern.Node) {
		kinds = append(kinds, n.Kind)
		switch {
		case prop(n, "role") == rowRole:
			rowKeys = append(rowKeys, prop(n, "key"))
			if prop(n, "mark") == "sel" {
				marked = append(marked, prop(n, "key"))
			}
		case n.Kind == "button" && len(prop(n, "key")) > 2 && prop(n, "key")[:2] == "t-":
			tools[prop(n, "key")] = true
		}
		if k := prop(n, "key"); k == "note" || k == "pane" || k == "table" {
			t.Errorf("mail layout drew the standalone node %q", k)
		}
	})
	for _, k := range kinds {
		if k == "table" {
			t.Error("mail layout drew a table")
		}
	}
	if want := min(len(rows), masterSize(masterSz)); len(rowKeys) != want {
		t.Fatalf("rows drawn %d want %d", len(rowKeys), want)
	}
	if len(marked) != 1 || marked[0] != "r-"+rows[1].Key() {
		t.Fatalf("selected rows %v want [r-%s]", marked, rows[1].Key())
	}
	want := []string{"t-e", "t-h", "t-u", "t-d"}
	if rows[1].Item.Issue() != "" {
		want = append(want, "t-E")
	}
	for _, k := range want {
		if !tools[k] {
			t.Errorf("toolbar lacks %s (have %v)", k, tools)
		}
	}
	if v.detail {
		t.Error("enter-less render left the panel focused")
	}
	if ov := v.Overlay(c, masterSz); ov != nil {
		t.Errorf("mail layout returned the panel overlay: %v", ov)
	}
	// Selected is the group's issue even though a panel exists.
	if got, want := v.Selected(c), deref(rows[1].Item.IssueIdentifier); rows[1].Item.Issue() != "" && got != want {
		t.Fatalf("Selected %q want %q", got, want)
	}
}

// The standalone page draws the same two-line rows at every density (no table): the whole column at
// Compact, a short page over the notification card at Normal, the fixed list panel beside it at Wide.
func TestStandaloneRows(t *testing.T) {
	c, st := demoInbox(t)
	items, _ := st.Inbox()
	rows := Rows(items, Filters{}, st.Now(), "")
	for _, sz := range []app.Size{
		{Cols: 54, Rows: 86, Density: app.Compact},
		{Cols: 108, Rows: 86, Density: app.Normal},
		{Cols: 160, Rows: 46, Density: app.Wide},
	} {
		v := New()
		els := v.Render(c, sz)
		n, note, list := 0, false, false
		walk(els, func(nd tern.Node) {
			if nd.Kind == "table" {
				t.Errorf("%v: drew a table", sz.Density)
			}
			switch {
			case prop(nd, "role") == rowRole:
				n++
			case prop(nd, "key") == "note":
				note = true
			case prop(nd, "role") == "mc.inbox.list":
				list = true
			}
		})
		if want := min(len(rows), pageSize(sz)); n != want {
			t.Errorf("%v: %d rows, want %d", sz.Density, n, want)
		}
		if note != (sz.Density != app.Compact) {
			t.Errorf("%v: notification card drawn = %v", sz.Density, note)
		}
		if list != (sz.Density == app.Wide) {
			t.Errorf("%v: list panel drawn = %v", sz.Density, list)
		}
	}
}

// enter opens the row in the mail layout without focusing an embedded panel; Selected stays the row's issue.
func TestMasterEnterKeepsList(t *testing.T) {
	c, st := demoInbox(t)
	items, _ := st.Inbox()
	rows := Rows(items, Filters{}, st.Now(), "")
	i := 0
	for i < len(rows) && rows[i].Item.Issue() == "" {
		i++
	}
	v := New()
	v.panel = fakePanel{ident: "NW-1"}
	v.Render(c, masterSz)
	for range i {
		v.Key(c, tern.Key{Name: "j", Text: "j"})
	}
	v.Key(c, tern.Key{Name: "enter"})
	if v.detail || v.Capturing() {
		t.Fatal("enter focused the embedded panel in the mail layout")
	}
	if got, want := v.Selected(c), deref(rows[i].Item.IssueIdentifier); got != want {
		t.Fatalf("Selected %q want %q", got, want)
	}
}

// Skimming with j in the mail layout marks only the row the cursor rests on read; rows passed over stay
// unread. The standalone page keeps marking each row as it opens.
func TestMasterSkimMarksRestingRowRead(t *testing.T) {
	readDelay = 60 * time.Millisecond
	t.Cleanup(func() { readDelay = 700 * time.Millisecond })
	c, st := demoInbox(t)
	items, _ := st.Inbox()
	rows := Rows(items, Filters{}, st.Now(), "")
	// The first unread row with an unread row between it and the top.
	target, skipped := -1, []int(nil)
	for i := 1; i < len(rows) && target < 0; i++ {
		if !rows[i].Unread() {
			continue
		}
		if len(skipped) > 0 && i >= 2 {
			target = i
			break
		}
		skipped = append(skipped, i)
	}
	if target < 0 {
		t.Skip("demo inbox has too few unread rows")
	}
	unread := func(key string) bool {
		items, _ := st.Inbox()
		for _, r := range Rows(items, Filters{}, st.Now(), "") {
			if r.Key() == key {
				return r.Unread()
			}
		}
		t.Fatalf("row %s left the inbox", key)
		return false
	}

	v := New()
	v.Render(c, masterSz)
	for range target {
		v.Key(c, tern.Key{Name: "j", Text: "j"})
	}
	if !unread(rows[target].Key()) {
		t.Fatal("the resting row was marked read before the delay")
	}
	deadline := time.Now().Add(3 * time.Second)
	for unread(rows[target].Key()) {
		if time.Now().After(deadline) {
			t.Fatal("the resting row was never marked read")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, i := range skipped {
		if !unread(rows[i].Key()) {
			t.Errorf("row %d (%s) was skimmed past but marked read", i, rows[i].Key())
		}
	}
}
