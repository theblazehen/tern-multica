package list

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/view/list/filter"
)

// Views: built-in pseudo-views (K/issue-views/builtin-issue-views.ts) and saved views
// (/api/issue-views). A ref is "builtin:<key>" or "view:<id>", the ids the web sidebar uses.

// BuiltinRef / SavedRef build view refs.
func BuiltinRef(key string) string { return "builtin:" + key }
func SavedRef(id string) string    { return "view:" + id }

// Builtin returns a built-in view's name and query.
func Builtin(key string) (string, domain.ViewQuery, bool) {
	for _, b := range domain.BuiltinViews {
		if b.ID == key {
			return b.Name, b.Query, true
		}
	}
	return "", domain.ViewQuery{}, false
}

// CanManage mirrors canManageIssueView: the owner, or a workspace owner/admin for shared views.
func CanManage(c *app.Ctx, v *domain.IssueView) bool {
	me, _ := c.Store.Me()
	members, _ := c.Store.Members()
	role := ""
	for _, m := range members {
		if m.UserID == me.ID {
			role = m.Role
		}
	}
	if me.ID == "" || role == "guest" {
		return false
	}
	if v.OwnerID == me.ID {
		return true
	}
	return v.Visibility == "workspace" && (role == "owner" || role == "admin")
}

// webBase is the web app origin: the API server URL, or in fixture mode the recorded server.
func webBase(c *app.Ctx) string {
	if m, ok := c.Store.Fixture(); ok && m.Server != "" {
		return "https://" + m.Server
	}
	return strings.TrimRight(c.Store.Client().Config().ServerURL, "/")
}

// ViewLink is the web URL that opens a saved view (`?view=<id>`).
func ViewLink(c *app.Ctx, v *domain.IssueView) string {
	base := webBase(c)
	ws, _ := c.Store.Workspace()
	page := "/issues"
	switch v.ScopeType {
	case "my":
		page = "/my-issues"
	case "project":
		if v.ScopeID != nil {
			page = "/projects/" + *v.ScopeID
		}
	}
	return base + "/" + ws.Slug + page + "?view=" + v.ID
}

// TargetFor is the view id ("list" or "mine") that shows a saved view's scope.
func TargetFor(v *domain.IssueView) string {
	if v.ScopeType == "my" {
		return "mine"
	}
	return "list"
}

var pending struct {
	sync.Mutex
	refs map[string]string // target view id → ref to apply on its next render
}

// ApplyView asks the list ("list") or My issues ("mine") view to apply a view ref on its next
// render and navigates there. The views directory uses it.
func ApplyView(c *app.Ctx, target, ref string) {
	pending.Lock()
	if pending.refs == nil {
		pending.refs = map[string]string{}
	}
	pending.refs[target] = ref
	pending.Unlock()
	c.Navigate(target, "")
}

func takePending(target string) (string, bool) {
	pending.Lock()
	defer pending.Unlock()
	ref, ok := pending.refs[target]
	delete(pending.refs, target)
	return ref, ok
}

// applied is the view the list currently shows and its definition fingerprint at apply time.
type applied struct {
	ref  string
	name string
	base string
}

// definition is the comparable state a view stores.
func (v *View) definition() string {
	b, _ := json.Marshal(struct {
		Q domain.ViewQuery
		D domain.ViewDisplay
		R string
	}{v.f.Query, v.disp.viewDisplay(), v.rel})
	return string(b)
}

// modified reports unsaved changes against the applied view.
func (v *View) modified() bool { return v.cur.base != "" && v.cur.base != v.definition() }

func (v *View) savedView(c *app.Ctx, ref string) (*domain.IssueView, bool) {
	id, ok := strings.CutPrefix(ref, "view:")
	if !ok {
		return nil, false
	}
	views, _ := c.Store.Views()
	for i := range views {
		if views[i].ID == id {
			return &views[i], true
		}
	}
	return nil, false
}

// applyRef loads a view into the list: built-ins set the query and default display; saved views
// set query + display (+ project scope, + My issues relation).
func (v *View) applyRef(c *app.Ctx, ref string) bool {
	v.resetPosition()
	if key, ok := strings.CutPrefix(ref, "builtin:"); ok {
		name, q, ok := Builtin(key)
		if !ok {
			return false
		}
		v.f = filter.Model{Query: q, Scope: v.f.Scope}
		v.disp, v.project = defaultDisplay(), ""
		v.cur = applied{ref: ref, name: name}
		v.cur.base = v.definition()
		return true
	}
	sv, ok := v.savedView(c, ref)
	if !ok {
		c.Toast("That view is not available (deleted or not shared with you).", "warning")
		return false
	}
	q, d, err := sv.Definition()
	if err != nil {
		c.Errorf("%v", err)
		return false
	}
	v.f = filter.Model{Query: q, Scope: v.f.Scope}
	v.disp = displayFrom(d)
	v.project = ""
	if sv.ScopeType == "project" && sv.ScopeID != nil {
		v.project = *sv.ScopeID
	}
	if v.kind == kindMine && sv.ScopeVariant != nil {
		if rel := relFromVariant(*sv.ScopeVariant); rel != "" {
			v.rel = rel
		}
	}
	v.cur = applied{ref: ref, name: sv.Name}
	v.cur.base = v.definition()
	return true
}

func relFromVariant(s string) string {
	switch s {
	case "any", "all":
		return "all"
	case "assigned", "created", "agents":
		return s
	}
	return ""
}

func variantFromRel(rel string) string {
	if rel == "all" {
		return "any"
	}
	return rel
}

// viewItems are the views the `v` picker offers for this list.
func (v *View) viewItems(c *app.Ctx) []kit.PickItem {
	var items []kit.PickItem
	if v.kind == kindList {
		for _, b := range domain.BuiltinViews {
			items = append(items, kit.PickItem{ID: BuiltinRef(b.ID), Label: b.Name, Detail: "built-in"})
		}
	}
	views, _ := c.Store.Views()
	for i := range views {
		sv := &views[i]
		if TargetFor(sv) != v.id() {
			continue
		}
		detail := sv.Visibility
		if sv.ScopeType == "project" {
			detail = "project · " + detail
		}
		items = append(items, kit.PickItem{ID: SavedRef(sv.ID), Label: sv.Name, Detail: detail})
	}
	return items
}

// saveMenu is the header menu of the applied view (V/issue-views/view-header.tsx).
func (v *View) openSaveMenu(c *app.Ctx) {
	sv, saved := v.savedView(c, v.cur.ref)
	var items []kit.PickItem
	manage := saved && CanManage(c, sv)
	if saved && manage && v.modified() {
		items = append(items, kit.PickItem{ID: "save", Label: "Save changes to “" + sv.Name + "”"})
	}
	items = append(items, kit.PickItem{ID: "save-as", Label: "Save as new view…"})
	if v.modified() {
		items = append(items, kit.PickItem{ID: "reset", Label: "Reset changes"})
	}
	if saved {
		if manage {
			items = append(items, kit.PickItem{ID: "rename", Label: "Rename…"})
			other := map[string]string{"private": "workspace", "workspace": "private"}[sv.Visibility]
			items = append(items, kit.PickItem{ID: "visibility", Label: "Make " + map[string]string{"private": "private", "workspace": "shared with the workspace"}[other]})
		}
		items = append(items, kit.PickItem{ID: "duplicate", Label: "Duplicate"}, kit.PickItem{ID: "link", Label: "Copy link"})
		if manage {
			items = append(items, kit.PickItem{ID: "delete", Label: "Delete view…"})
		}
	}
	v.act.reset()
	v.act.kind = "viewmenu"
	v.act.pick = kit.OpenPick("View · "+v.cur.name, "action", items, false)
}

// viewMenuPicked runs a save-menu choice.
func (v *View) viewMenuPicked(c *app.Ctx, choice string) {
	sv, saved := v.savedView(c, v.cur.ref)
	a := &v.act
	a.reset()
	switch choice {
	case "save":
		if !saved {
			return
		}
		q, d := v.f.Query, v.disp.viewDisplay()
		v.viewWrite(c, "Saved “"+sv.Name+"”", func(ctx context.Context) (string, error) {
			_, err := c.Store.UpdateView(ctx, sv.ID, api.UpdateViewRequest{Query: &q, Display: &d, ExpectedRevision: sv.Revision})
			return "", err
		})
		v.cur.base = v.definition()
	case "save-as":
		a.prompt, a.pKind, a.pTitle, a.pHint = kit.NewLine("", false), "save-as", "Save as new view", "View name"
	case "rename":
		if saved {
			a.prompt, a.pKind, a.pTitle, a.pHint = kit.NewLine(sv.Name, false), "rename", "Rename view", "View name"
		}
	case "reset":
		v.applyRef(c, v.cur.ref)
	case "visibility":
		if saved {
			vis := map[string]string{"private": "workspace", "workspace": "private"}[sv.Visibility]
			v.viewWrite(c, "Visibility → "+vis, func(ctx context.Context) (string, error) {
				_, err := c.Store.UpdateView(ctx, sv.ID, api.UpdateViewRequest{Visibility: &vis, ExpectedRevision: sv.Revision})
				return "", err
			})
		}
	case "duplicate":
		if saved {
			q, d, err := sv.Definition()
			if err != nil {
				c.Errorf("%v", err)
				return
			}
			req := api.CreateViewRequest{Name: sv.Name + " (copy)", ScopeType: sv.ScopeType, ScopeID: sv.ScopeID, ScopeVariant: sv.ScopeVariant,
				Visibility: "private", Query: q, Display: d}
			v.viewWrite(c, "Duplicated “"+sv.Name+"”", func(ctx context.Context) (string, error) {
				nv, err := c.Store.CreateView(ctx, req)
				return nv.ID, err
			})
		}
	case "link":
		if saved {
			a.copy = &copySheet{title: "Link to “" + sv.Name + "”", text: ViewLink(c, sv)}
		}
	case "delete":
		if saved {
			a.conf = &confirmSheet{title: "Delete “" + sv.Name + "”?", text: "The view is removed for everyone it is shared with. Issues are not touched.",
				opts: []confirmOpt{{key: "enter", label: "Delete view", variant: "danger", run: func() {
					v.viewWrite(c, "Deleted “"+sv.Name+"”", func(ctx context.Context) (string, error) { return "", c.Store.DeleteView(ctx, sv.ID) })
					ref := ""
					if v.kind == kindList {
						ref = BuiltinRef("all_issues")
						v.applyRef(c, ref)
					} else {
						v.cur = applied{name: "My issues"}
					}
				}}}}
		}
	}
	c.Redraw()
}

// viewWrite runs a saved-view write in the background with a toast; a returned id is applied.
func (v *View) viewWrite(c *app.Ctx, done string, call func(ctx context.Context) (string, error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		id, err := call(ctx)
		if err != nil {
			if errors.Is(err, api.ErrConflict) {
				c.Errorf("Someone changed this view meanwhile; reopen it and try again.")
				return
			}
			c.Errorf("%v", err)
			return
		}
		if id != "" {
			ApplyView(c, v.id(), SavedRef(id))
		}
		c.Toast(done, "success")
	}()
}

func (v *View) submitViewName(c *app.Ctx, name string) {
	a := &v.act
	name = strings.TrimSpace(name)
	if name == "" {
		a.pErr = "Give the view a name."
		return
	}
	kind := a.pKind
	a.reset()
	switch kind {
	case "save-as":
		scope := "workspace"
		var scopeID, variant *string
		if v.kind == kindMine {
			scope = "my"
			variant = new(variantFromRel(v.rel))
		} else if v.project != "" {
			scope, scopeID = "project", new(v.project)
		}
		req := api.CreateViewRequest{Name: name, ScopeType: scope, ScopeID: scopeID, ScopeVariant: variant, Visibility: "private",
			Query: v.f.Query, Display: v.disp.viewDisplay()}
		v.viewWrite(c, "Saved view “"+name+"”", func(ctx context.Context) (string, error) {
			nv, err := c.Store.CreateView(ctx, req)
			return nv.ID, err
		})
	case "rename":
		sv, ok := v.savedView(c, v.cur.ref)
		if !ok {
			return
		}
		v.viewWrite(c, "Renamed to “"+name+"”", func(ctx context.Context) (string, error) {
			_, err := c.Store.UpdateView(ctx, sv.ID, api.UpdateViewRequest{Name: &name, ExpectedRevision: sv.Revision})
			return "", err
		})
		v.cur.name = name
	}
}
