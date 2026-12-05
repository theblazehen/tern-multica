package search

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store"
)

func TestIdentifier(t *testing.T) {
	cases := []struct {
		q, prefix, want string
		ok              bool
	}{
		{"NW-42", "NW", "NW-42", true},
		{"nw-42", "NW", "NW-42", true},
		{" 42 ", "NW", "NW-42", true},
		{"NW-007", "NW", "NW-7", true},
		{"XY-42", "NW", "", false}, // another prefix is not resolved (use-resolve-issue-identifier.ts)
		{"NW-", "NW", "", false},
		{"0", "NW", "", false},
		{"42 bugs", "NW", "", false},
		{"42", "", "", false},
	}
	for _, c := range cases {
		got, ok := Identifier(c.q, c.prefix)
		if got != c.want || ok != c.ok {
			t.Errorf("Identifier(%q,%q) = %q,%v want %q,%v", c.q, c.prefix, got, ok, c.want, c.ok)
		}
	}
}

func TestOrderIndex(t *testing.T) {
	order := []ui.OrderEntry{{Group: "issue"}, {ID: "a"}, {ID: "b"}, {Group: "project"}, {ID: "c"}}
	for n, want := range []int{1, 2, 4} {
		if got := orderIndex(order, n); got != want {
			t.Errorf("orderIndex(%d) = %d, want %d", n, got, want)
		}
	}
}

func openDemo(t *testing.T) *app.Ctx {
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
	return &app.Ctx{Store: st}
}

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func typeIn(o *Overlay, c *app.Ctx, s string) {
	for _, r := range s {
		o.Key(c, tern.Key{Name: string(r), Text: string(r)})
	}
}

// Typing is debounced: a burst of keys costs one server call, made Debounce after the last key.
func TestDebounce(t *testing.T) {
	c := openDemo(t)
	var calls atomic.Int32
	var last atomic.Value
	o := New()
	o.Search = func(_ *app.Ctx, _ context.Context, q string, closed bool) ([]domain.SearchResult, error) {
		calls.Add(1)
		last.Store(q)
		return []domain.SearchResult{{Issue: domain.Issue{ID: "x", Identifier: "NW-1", Title: "hit for " + q}}}, nil
	}
	o.SearchProjects = func(*app.Ctx, context.Context, string, bool) ([]domain.Project, error) { return nil, nil }
	if !o.Key(c, tern.Key{Name: "/", Text: "/"}) || !o.Capturing() {
		t.Fatal("/ did not open")
	}
	start := time.Now()
	typeIn(o, c, "deploy")
	wait(t, "results", func() bool { o.mu.Lock(); defer o.mu.Unlock(); return len(o.issues) > 0 })
	if el := time.Since(start); el < Debounce {
		t.Errorf("searched after %v, before the debounce", el)
	}
	if calls.Load() != 1 || last.Load() != "deploy" {
		t.Errorf("calls %d last %v", calls.Load(), last.Load())
	}
	o.Key(c, tern.Key{Name: "tab"}) // include-closed toggle re-queries
	wait(t, "second call", func() bool { return calls.Load() == 2 })
	o.Key(c, tern.Key{Name: "escape"})
	if o.Capturing() {
		t.Fatal("escape did not close")
	}
}

// Against the fixture server: a word finds issues, the identifier fast path ranks first, and enter
// navigates to the issue.
func TestFixtureSearch(t *testing.T) {
	c := openDemo(t)
	o := New()
	wait(t, "workspace", func() bool { _, st := c.Store.Workspace(); return st.Loaded })
	o.Open(c)
	typeIn(o, c, "onboarding")
	wait(t, "server results", func() bool { o.mu.Lock(); defer o.mu.Unlock(); return !o.loading && len(o.issues) > 0 })

	o.Open(c)
	typeIn(o, c, "42")
	wait(t, "fast path", func() bool {
		o.mu.Lock()
		defer o.mu.Unlock()
		h := o.hitsLocked(c)
		return len(h) > 0 && h[0].Ident == "NW-42" && h[0].Title != unresolved
	})
	el := o.Overlay(c, app.Size{Cols: 100, Rows: 40, Density: app.Normal})
	if txt := tern.Plain(tern.View{Layer: ui.Nodes(el)}, 100); !strings.Contains(txt, "NW-42") {
		t.Errorf("overlay lacks NW-42:\n%s", txt)
	}
	o.Key(c, tern.Key{Name: "enter"})
	if h, ok := o.Result(); !ok || h.Ident != "NW-42" || o.Capturing() {
		t.Fatalf("enter: %+v %v", h, ok)
	}
}
