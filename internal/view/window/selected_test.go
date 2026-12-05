package window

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

func openFixture(t *testing.T) *app.Ctx {
	dir := filepath.Join("..", "..", "..", "fixtures", "demo")
	if _, err := os.Stat(filepath.Join(dir, "meta.json")); err != nil {
		t.Skip("fixture missing")
	}
	src, _ := api.ParseSource("fixture:" + dir)
	s, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	// Wait until the issues and every catalog the views derive from (the viewer, statuses, members, agents,
	// tasks, …: QueryContext reads them all) have loaded and no fetch is in flight, several polls in a row.
	// Asserting earlier compares lists computed before and after a catalog landed (a different "Mine").
	quiet := 0
	for deadline := time.Now().Add(30 * time.Second); quiet < 5; time.Sleep(20 * time.Millisecond) {
		_, a := s.Issues()
		_, b := s.Statuses()
		s.QueryContext()
		if a.Loaded && b.Loaded && !s.Pending() {
			quiet++
		} else {
			quiet = 0
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture did not load")
		}
	}
	return &app.Ctx{Store: s, Window: "test-pane"}
}

func TestSelectedPeekAndUnpinnedCursor(t *testing.T) {
	c := openFixture(t)
	all, _ := c.Store.Issues()
	if len(all) == 0 {
		t.Skip("no issues in fixture")
	}
	v := New()
	if rows := v.unpinnedRows(c); len(rows) > 0 {
		v.cursor = len(rows) - 1
		if got := v.Selected(c); got != rows[len(rows)-1].Identifier {
			t.Fatalf("unpinned: got %q, want the cursor row %q", got, rows[len(rows)-1].Identifier)
		}
	}
	v.Open(c, all[0].ID) // a peek by uuid still reports the identifier
	if got := v.Selected(c); got != all[0].Identifier {
		t.Fatalf("peek by uuid: got %q, want %q", got, all[0].Identifier)
	}
	v.Key(c, tern.Key{Name: "escape"}) // back to the (absent) pin: the cursor again
	if v.peek != "" {
		t.Fatalf("escape kept the peek %q", v.peek)
	}
	v.cursor = 1 << 20
	if got := v.Selected(c); got != "" {
		t.Fatalf("cursor past the rows: got %q, want none", got)
	}
}
