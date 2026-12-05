package inbox

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

// fakePanel is an IssuePanel that only reports the issue it shows.
type fakePanel struct {
	app.IssuePanel
	ident string
}

func (p fakePanel) Ident() string { return p.ident }

// Selected follows the list cursor by identifier, and the panel's issue while it has focus.
func TestSelected(t *testing.T) {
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
	c := &app.Ctx{Store: st}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if items, s := st.Inbox(); s.Loaded && len(Rows(items, Filters{}, st.Now(), "")) >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("demo inbox did not load two rows")
		}
		time.Sleep(20 * time.Millisecond)
	}
	items, _ := st.Inbox()
	rows := Rows(items, Filters{}, st.Now(), "")

	v := New()
	for i := range 2 {
		want := deref(rows[i].Item.IssueIdentifier)
		if rows[i].Item.Issue() == "" {
			want = ""
		}
		if got := v.Selected(c); got != want {
			t.Fatalf("row %d: %q want %q", i, got, want)
		}
		v.Key(c, tern.Key{Name: "j", Text: "j"})
	}

	onList := v.Selected(c)
	v.panel, v.detail = fakePanel{ident: "NW-1"}, true
	if got := v.Selected(c); got != "NW-1" {
		t.Fatalf("panel focus: %q want NW-1", got)
	}
	v.detail = false
	if got := v.Selected(c); got != onList {
		t.Fatalf("back on the list: %q want %q", got, onList)
	}
}
