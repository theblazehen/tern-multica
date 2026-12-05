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

// keyPanel is an IssuePanel that takes "e" (its field menu) and records the keys it gets.
type keyPanel struct {
	app.IssuePanel
	got []string
}

func (p *keyPanel) Ident() string   { return "NW-1" }
func (p *keyPanel) Capturing() bool { return false }
func (p *keyPanel) Hints(*app.Ctx) []app.Hint {
	return []app.Hint{{Keys: "s", What: "status"}, {Keys: "e", What: "edit…"}}
}
func (p *keyPanel) Key(_ *app.Ctx, k tern.Key) bool {
	p.got = append(p.got, k.Name)
	return k.Name == "e" || k.Name == "s"
}

func TestActFor(t *testing.T) {
	acts := []act{{key: "e"}, {key: "h"}, {key: "E"}}
	for _, tc := range []struct {
		k    tern.Key
		want string
	}{
		{tern.Key{Name: "e"}, "e"},
		{tern.Key{Name: "e", Shift: true}, "E"},
		{tern.Key{Name: "E"}, "E"},
		{tern.Key{Name: "h"}, "h"},
		{tern.Key{Name: "e", Ctrl: true}, ""},
		{tern.Key{Name: "u"}, ""},
	} {
		a, ok := actFor(acts, tc.k)
		if got := map[bool]string{true: a.key}[ok]; got != tc.want {
			t.Errorf("%+v: %q want %q", tc.k, got, tc.want)
		}
	}
	if h := actHint(act{key: "E", text: "Unsubscribe & archive"}); h.Keys != "shift+e" || h.What != "unsubscribe & archive" {
		t.Errorf("hint %+v", h)
	}
}

// While the issue panel has the keys (compact drill-in, normal enter), the inbox bar's keycaps still act on the
// notification: h snoozes, e archives (not the panel's field menu), and the legend says so.
func TestDetailBarKeys(t *testing.T) {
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
			t.Fatal("demo inbox did not load")
		}
		time.Sleep(20 * time.Millisecond)
	}
	v := New()
	p := &keyPanel{}
	v.panel, v.detail = p, true

	hs := v.Hints(c)
	var keys []string
	for _, h := range hs {
		keys = append(keys, h.Keys+" "+h.What)
	}
	want := map[string]bool{"e archive": true, "h snooze": true, "s status": true}
	for _, k := range keys {
		delete(want, k)
		if k == "e edit…" {
			t.Fatalf("legend still offers the panel's e: %v", keys)
		}
	}
	if len(want) > 0 {
		t.Fatalf("legend %v misses %v", keys, want)
	}

	v.Key(c, tern.Key{Name: "h", Text: "h"})
	if !v.pick.Open() || v.pickFor != "snooze" {
		t.Fatalf("h in the detail did not open the snooze picker (panel got %v)", p.got)
	}
	v.Key(c, tern.Key{Name: "escape"})
	v.Key(c, tern.Key{Name: "s", Text: "s"})
	v.Key(c, tern.Key{Name: "e", Text: "e"})
	if len(p.got) != 1 || p.got[0] != "s" {
		t.Fatalf("panel got %v, want only s", p.got)
	}
	if v.undo == nil {
		t.Fatal("e in the detail did not archive")
	}
}
