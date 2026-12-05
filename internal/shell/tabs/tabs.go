// Package tabs is the reference shell, the baseline other shells vary: a head row (workspace and data
// source), a tab per view, the active view's content and the key legend at the foot. It keeps no state.
package tabs

import (
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/shell/chrome"
)

func init() { app.RegisterShell("tabs", func() app.Shell { return shell{} }) }

type shell struct{}

func (shell) Name() string { return "tabs" }

func (shell) Render(c *app.Ctx, r *app.Registry, sz app.Size) tern.View {
	views := r.Views()
	items := make([]ui.Tab, len(views))
	for i, v := range views {
		label := []ui.Span{kit.Sp(v.Title(), "")}
		if b := v.Badge(c); b != "" {
			label = append(label, kit.Muted(" "+b))
		}
		items[i] = ui.Tab{ID: v.ID(), Label: ui.Spans(label...)}
	}
	cur := r.Current()
	title := "Multica"
	if ws, st := c.Store.Workspace(); st.Loaded && ws.Name != "" {
		title = ws.Name
	}
	nav := ui.Tabs{Common: ui.Common{Key: "nav", OnSelect: func(ev *tern.Select) { r.Go(kit.ItemKey(ev.ID, ev.Item)); c.Redraw() }},
		Items: items, Active: cur.ID()}
	main := []tern.Element{kit.Head(title, "", chrome.Source(c, sz.Density == app.Compact)), nav, chrome.ViewCol(c, cur, sz)}

	hints := cur.Hints(c)
	if !cur.Capturing() {
		hints = append(hints, app.Hint{Keys: "tab", What: "next view"}, app.Hint{Keys: "1-9", What: "jump"}, app.Hint{Keys: "q", What: "quit"})
	}
	var layer []tern.Element
	if o := cur.Overlay(c, sz); o != nil {
		layer = append(layer, o)
	}
	layer = append(layer, kit.Toasts(c)...)
	return tern.View{Main: ui.Nodes(main...), Dock: ui.Nodes(chrome.Footer("", hints, 2)), Layer: ui.Nodes(layer...)}
}

func (shell) Key(c *app.Ctx, r *app.Registry, k tern.Key) bool {
	if k.Ctrl || k.Alt || k.Meta {
		return false
	}
	switch {
	case k.Name == "tab" && !k.Shift, k.Name == "]":
		r.Step(1)
	case k.Name == "tab" && k.Shift, k.Name == "backtab", k.Name == "[":
		r.Step(-1)
	default:
		i, ok := jump(k.Name, len(r.Views()))
		if !ok {
			return false
		}
		r.Go(r.Views()[i].ID())
	}
	return true
}

// jump maps 1-9 onto the first nine of n views.
func jump(name string, n int) (int, bool) {
	if len(name) != 1 || name[0] < '1' || name[0] > '9' {
		return 0, false
	}
	i := int(name[0] - '1')
	return i, i < n
}
