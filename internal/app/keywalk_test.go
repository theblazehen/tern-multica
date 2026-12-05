package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	_ "github.com/theblazehen/tern-multica/internal/all"
	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

// TestKeyWalk drives the adaptive shell in every mode over every view of the demo fixture and presses
// each key the legend advertises (the view's hints) on a fresh run. It reports keys the shell takes
// before the view (a collision with the view's legend) and keys after which nothing on screen changed
// (a dead key, or one whose effect is off screen). Opt-in: TM_KEYWALK=1 (it prints a report; the known
// intentional cases are listed in docs/QA.md).
func TestKeyWalk(t *testing.T) {
	if os.Getenv("TM_KEYWALK") == "" {
		t.Skip("set TM_KEYWALK=1 to walk every legend key")
	}
	src, err := api.ParseSource("fixture:../../fixtures/demo")
	if err != nil {
		t.Fatal(err)
	}
	modes := []struct {
		name string
		cols int
		rows int
	}{{"compact", 54, 86}, {"companion", 108, 86}, {"management", 160, 46}}
	var report []string
	for _, m := range modes {
		st, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		ids := func() []string {
			var out []string
			for _, v := range app.NewRegistryForTest().Views() {
				out = append(out, v.ID())
			}
			return out
		}()
		for _, id := range ids {
			run := newRun(t, st, m.cols, m.rows, id)
			hints := run.r.Current().Hints(run.c)
			for _, h := range hints {
				for _, k := range parseKeys(h.Keys) {
					run := newRun(t, st, m.cols, m.rows, id)
					before := run.frame()
					took := run.press(k)
					after := run.frame()
					switch {
					case took == "shell":
						report = append(report, fmt.Sprintf("%-10s %-10s %-8s shell took it (legend: %q %s)", m.name, id, keyName(k), h.Keys, h.What))
					case before == after:
						report = append(report, fmt.Sprintf("%-10s %-10s %-8s no change on screen (legend: %q %s; %s)", m.name, id, keyName(k), h.Keys, h.What, took))
					}
				}
			}
		}
		st.Close()
	}
	sort.Strings(report)
	t.Logf("key walk:\n%s", strings.Join(report, "\n"))
}

type run struct {
	t  *testing.T
	c  *app.Ctx
	r  *app.Registry
	sh app.Shell
	sz app.Size
}

func newRun(t *testing.T, st *store.Store, cols, rows int, view string) *run {
	mk, ok := app.LookupShellForTest("adaptive")
	if !ok {
		t.Fatal("no adaptive shell")
	}
	r := app.NewRegistryForTest()
	r.Go(view)
	c := &app.Ctx{Store: st, Window: "keywalk", Opts: app.Options{Shell: "adaptive", View: view, Window: "keywalk", Mode: "auto"}}
	st.Pins().Pin("keywalk", "NW-42")
	x := &run{t: t, c: c, r: r, sh: mk(), sz: app.Size{Cols: cols, Rows: rows, Density: app.DensityFor(cols)}}
	x.frame()
	return x
}

// frame renders until the output settles (lazy loads land on goroutines) and returns the node tree as
// JSON (kinds, props and marks: a moved cursor changes it even where plain text would not).
func (x *run) frame() string {
	var last string
	for i := range 12 {
		app.ApplyNavForTest(x.c, x.r)
		v := x.sh.Render(x.c, x.r, x.sz)
		var b strings.Builder
		for _, e := range []tern.Element{v.Main, v.Dock, v.Layer} {
			dump(&b, e)
		}
		out := b.String()
		if out == last && i >= 2 {
			return out
		}
		last = out
		time.Sleep(30 * time.Millisecond)
	}
	return last
}

func dump(b *strings.Builder, e tern.Element) {
	if e == nil {
		return
	}
	if ns, ok := e.(tern.Nodes); ok {
		for _, n := range ns {
			dump(b, n)
		}
		return
	}
	n := e.Node()
	props, _ := json.Marshal(n.Props)
	b.WriteString(n.Kind)
	b.Write(props)
	b.WriteByte('{')
	for _, c := range n.Children {
		dump(b, c)
	}
	keys := make([]string, 0, len(n.Slots))
	for k := range n.Slots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(k + ":")
		dump(b, n.Slots[k])
	}
	b.WriteByte('}')
}

// press routes k as app.route does and says who used it: "shell", "view", "capture" or "nobody".
func (x *run) press(k tern.Key) string {
	v := x.r.Current()
	switch {
	case v != nil && v.Capturing():
		v.Key(x.c, k)
		return "capture"
	case x.sh.Key(x.c, x.r, k):
		return "shell"
	case v != nil && v.Key(x.c, k):
		return "view"
	}
	return "nobody"
}

func keyName(k tern.Key) string {
	s := k.Name
	if k.Shift {
		s = "⇧" + s
	}
	if k.Ctrl {
		s = "^" + s
	}
	return s
}

var arrows = map[rune]string{'←': "left", '→': "right", '↑': "up", '↓': "down", '⏎': "enter", '↵': "enter", '⌫': "backspace"}

// parseKeys turns a legend's key label ("j/k", "⇧P", "ctrl+s", "←↑↓→", "1-9", "enter", "/") into keys.
func parseKeys(label string) []tern.Key {
	if label == "/" || label == "?" {
		return []tern.Key{{Name: label, Text: label}}
	}
	var out []tern.Key
	for _, tok := range strings.FieldsFunc(label, func(r rune) bool { return r == '/' || r == ' ' || r == ',' || r == '\u00a0' }) {
		switch {
		case tok == "type", tok == "drag", tok == "click":
		case tok == "esc":
			out = append(out, tern.Key{Name: "escape"})
		case tok == "enter", tok == "space", tok == "tab", tok == "backspace", tok == "home", tok == "end", tok == "pgup", tok == "pgdn":
			out = append(out, tern.Key{Name: tok})
		case strings.HasPrefix(tok, "ctrl+"), strings.HasPrefix(tok, "ctrl-"), strings.HasPrefix(tok, "⌃"):
			n := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(tok, "ctrl+"), "ctrl-"), "⌃")
			out = append(out, tern.Key{Name: strings.ToLower(n), Ctrl: true})
		case strings.HasPrefix(tok, "shift+"):
			n := strings.TrimPrefix(tok, "shift+")
			out = append(out, tern.Key{Name: strings.ToLower(n), Text: strings.ToUpper(n), Shift: true})
		case strings.HasPrefix(tok, "⇧"):
			n := strings.TrimPrefix(tok, "⇧")
			if n == "tab" {
				out = append(out, tern.Key{Name: "tab", Shift: true})
			} else {
				out = append(out, tern.Key{Name: strings.ToLower(n), Text: n, Shift: true})
			}
		case len(tok) == 3 && tok[1] == '-': // 1-9
			out = append(out, tern.Key{Name: tok[:1], Text: tok[:1]})
		default:
			for _, r := range tok {
				if a, ok := arrows[r]; ok {
					out = append(out, tern.Key{Name: a})
				} else {
					s := string(r)
					if l := strings.ToLower(s); l != s { // "⇧H/L": the L is shifted too
						out = append(out, tern.Key{Name: l, Text: s, Shift: true})
						continue
					}
					out = append(out, tern.Key{Name: s, Text: s})
				}
			}
		}
	}
	return out
}
