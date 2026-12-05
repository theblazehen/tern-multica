package frontier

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

// fakePanel stands in for the detail IssuePanel; ident moves when the user follows a link inside it.
type fakePanel struct{ ident string }

func (p *fakePanel) Open(_ *app.Ctx, ident string)           { p.ident = ident }
func (p *fakePanel) Ident() string                           { return p.ident }
func (p *fakePanel) Render(*app.Ctx, app.Size) tern.Element  { return nil }
func (p *fakePanel) Overlay(*app.Ctx, app.Size) tern.Element { return nil }
func (p *fakePanel) Key(*app.Ctx, tern.Key) bool             { return false }
func (p *fakePanel) Capturing() bool                         { return false }
func (p *fakePanel) Hints(*app.Ctx) []app.Hint               { return nil }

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
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		_, a := s.Issues()
		_, b := s.Statuses()
		_, c := s.Projects()
		if a.Loaded && b.Loaded && c.Loaded {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fixture did not load")
		}
	}
	return &app.Ctx{Store: s}
}

func TestSelectedFollowsCursorThenPanel(t *testing.T) {
	c := openFixture(t)
	prev := app.NewIssuePanel
	fp := &fakePanel{}
	app.NewIssuePanel = func() app.IssuePanel { return fp }
	t.Cleanup(func() { app.NewIssuePanel = prev })

	v := New()
	v.Key(c, tern.Key{Name: "r"}) // ready queue: a plain list
	p, _ := v.plan(c)
	xs := v.order(p)
	if len(xs) < 2 {
		t.Skipf("fixture ready queue has %d issues", len(xs))
	}
	if got := v.Selected(c); got != xs[0].Identifier {
		t.Fatalf("default: got %q, want first ready %q", got, xs[0].Identifier)
	}
	v.Key(c, tern.Key{Name: "j"})
	if got := v.Selected(c); got != xs[1].Identifier {
		t.Fatalf("after j: got %q, want %q", got, xs[1].Identifier)
	}
	v.Key(c, tern.Key{Name: "enter"}) // drill into the panel, then follow a link inside it
	fp.ident = "NW-9999"
	if got := v.Selected(c); got != "NW-9999" {
		t.Fatalf("panel focused: got %q, want the panel's issue", got)
	}
	v.Key(c, tern.Key{Name: "escape"})
	if got := v.Selected(c); got != xs[1].Identifier {
		t.Fatalf("after esc: got %q, want the cursor %q again", got, xs[1].Identifier)
	}
}
