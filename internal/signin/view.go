package signin

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/auth"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func init() { app.RegisterStyle("50-signin", css) }

// css draws the page like the web app's login: the page canvas, one centered radius-12 card, a toned icon in a
// soft circle, the options as large rows (the focused one ringed like a selected row), the small print in
// caption.
const css = `
.sf-col[data-role='mc.signin.page'] { min-height: 100%; padding: 28px 16px; background: var(--mc-canvas); }
.sf-col[data-role='mc.signin'] { width: 100%; max-width: 560px; margin: 0 auto; padding: 22px 24px 18px; gap: 14px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-row[data-role='mc.signin.head'] { gap: 12px; }
.mc-si-ic { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 36px; height: 36px; border-radius: 50%; color: var(--mc-brand); background: rgb(from var(--mc-brand) r g b / 12%); }
.mc-si-ic.warn { color: var(--mc-warning); background: rgb(from var(--mc-warning) r g b / 14%); }
.mc-si-ic.ok { color: var(--mc-success); background: rgb(from var(--mc-success) r g b / 14%); }
.mc-si-ic .sf-icon, .mc-si-ic .sf-icon .ico { width: 17px; height: 17px; }
.sf-text[data-role='mc.signin.why'] { font-size: 13.5px; line-height: 21px; color: var(--mc-fg2); }
.sf-text[data-role='mc.signin.note'] { padding: 8px 12px; border-radius: 8px; font-size: 13px; line-height: 19px; color: var(--mc-fg); background: rgb(from var(--mc-mutedbg) r g b / 70%); }
.sf-text[data-role='mc.signin.note'].warn, .sf-text[data-role='mc.signin.warn'] { color: var(--mc-fg); background: rgb(from var(--mc-warning) r g b / 12%); padding: 8px 12px; border-radius: 8px; font-size: 13px; line-height: 19px; }
.sf-text[data-role='mc.signin.error'] { padding: 8px 12px; border-radius: 8px; font-size: 13px; line-height: 19px; color: var(--mc-fg); background: rgb(from var(--mc-danger) r g b / 12%); }
.sf-col[data-role='mc.signin.opts'] { gap: 8px; }
.sf-row[data-role='mc.signin.opt'] { gap: 12px; padding: 10px 12px; border-radius: 10px; cursor: pointer; box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-row[data-role='mc.signin.opt']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.signin.opt'][data-mark~='cursor'] { box-shadow: inset 0 0 0 1.5px var(--mc-brand); background: rgb(from var(--mc-brand) r g b / 6%); }
.mc-si-oic { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 30px; height: 30px; border-radius: 8px; color: var(--mc-fg2); background: rgb(from var(--mc-mutedbg) r g b / 80%); }
.sf-row[data-role='mc.signin.opt'][data-mark~='cursor'] .mc-si-oic { color: var(--mc-on-primary); background: var(--mc-brand); }
.sf-text[data-role='mc.signin.opt.title'] { font-size: 14px; line-height: 20px; font-weight: 600; color: var(--mc-fg); }
.sf-text[data-role='mc.signin.small'] { font-size: 12px; line-height: 17px; color: var(--mc-muted); }
.sf-text[data-role='mc.signin.url'] { font: 12px/18px var(--mono, ui-monospace, monospace); color: var(--mc-fg2); overflow-wrap: anywhere; }
.sf-col[data-role='mc.signin.box'] { gap: 8px; padding: 12px 14px; border-radius: 10px; background: rgb(from var(--mc-mutedbg) r g b / 60%); }
.mc-si-code { padding: 1px 6px; border-radius: 5px; font: 12px/18px var(--mono, ui-monospace, monospace); color: var(--mc-fg); background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line); overflow-wrap: anywhere; }
.sf-row[data-role='mc.signin.actions'] { gap: 8px; flex-wrap: wrap; }
.sf-row[data-role='mc.signin.ws'] { gap: 10px; padding: 8px 10px; border-radius: 8px; cursor: pointer; }
.sf-row[data-role='mc.signin.ws']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.signin.ws'][data-mark~='cursor'] { box-shadow: inset 0 0 0 1.5px var(--mc-brand); background: rgb(from var(--mc-brand) r g b / 6%); }
`

func txt(key, role, s string) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: role}, Wrap: ui.WrapWord, Text: s}
}

func spans(key, role string, sp ...ui.Span) tern.Element {
	return ui.Text{Common: ui.Common{Key: key, Role: role}, Wrap: ui.WrapWord, Spans: sp}
}

func code(key, s string) tern.Element {
	return el.Span{Common: ui.Common{Key: key}, Class: "mc-si-code", Text: s}
}

func head(icon ui.IconName, tone, title, sub string) tern.Element {
	cls := "mc-si-ic"
	if tone != "" {
		cls += " " + tone
	}
	return ui.Row{Common: ui.Common{Key: "head", Role: "mc.signin.head"}, Align: ui.AlignCenter, Children: []tern.Element{
		el.Span{Common: ui.Common{Key: "ic"}, Class: cls, Children: []tern.Element{ui.Icon{Name: icon}}},
		ui.Col{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: []tern.Element{
			ui.Text{Common: ui.Common{Key: "title", Role: kit.RoleTitle}, Wrap: ui.WrapWord, Text: title},
			ui.Text{Common: ui.Common{Key: "sub", Role: kit.RoleCaption}, Wrap: ui.WrapWord, Text: sub},
		}},
	}}
}

// reason says why the page is showing, in words.
func reason(err error) (string, bool) {
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, api.ErrUnauthorized):
		return "Multica rejected the saved token: it expired or was revoked. Sign in again.", true
	case errors.Is(err, api.ErrNoToken):
		return "You’re not signed in yet.", false
	case errors.Is(err, api.ErrNoWorkspace):
		return "You’re signed in, but no workspace is chosen yet.", false
	}
	return "tern-multica couldn’t start: " + err.Error(), true
}

func (m *model) view() tern.View {
	m.mu.Lock()
	defer m.mu.Unlock()
	var kids []tern.Element
	var hints []app.Hint
	server := "Server " + m.cfg.ServerURL
	switch m.step {
	case stepChoose:
		kids, hints = m.chooseView(server)
	case stepAppURL:
		kids = []tern.Element{
			head(ui.IconGlobe, "", "Where is your Multica web app?", server),
			txt("why", "mc.signin.why", "This server is self-hosted, so tern-multica can’t tell where its web app is. Enter the address you open Multica at in your browser; it is often the same as the server."),
			m.appURL.Node("appurl", "https://multica.example.com"),
		}
		hints = []app.Hint{{Keys: "↵", What: "continue"}, {Keys: "esc", What: "back"}}
	case stepWaiting:
		kids, hints = m.waitingView(server)
	case stepToken:
		cur := len([]rune(m.token.String()))
		kids = []tern.Element{
			head(ui.IconKeyRound, "", "Paste a personal access token", server),
			spans("why", "mc.signin.why", kit.Sp("Create one in Multica under ", ""), kit.Sp("Settings → API tokens", "strong"), kit.Sp(". It starts with ", ""), kit.Sp("mul_", "code"), kit.Sp(" and is checked with the server before it is saved.", "")),
			ui.Input{Common: ui.Common{Key: "token"}, Field: ui.Field{Text: m.token.String(), Cursor: &cur, Placeholder: ui.T("mul_…")}, Secret: true, Mono: true},
		}
		hints = []app.Hint{{Keys: "↵", What: "sign in"}, {Keys: "esc", What: "back"}}
	case stepBusy:
		kids = []tern.Element{
			head(ui.IconLogIn, "", "Signing in", server),
			ui.Spinner{Common: ui.Common{Key: "spin"}, Label: ui.T(m.busy)},
		}
		hints = []app.Hint{{Keys: "q", What: "quit"}}
	case stepWorkspace:
		kids, hints = m.workspaceView(server)
	case stepNoWorkspace:
		newURL := auth.NewWorkspaceURL(m.cred.AppURL)
		kids = []tern.Element{
			head(ui.IconUsers, "warn", "No workspace yet", "Signed in as "+m.cred.User.Display()),
			txt("why", "mc.signin.why", "Your account isn’t in a Multica workspace yet. Create one in the web app (or ask a teammate to invite you), then check again."),
			ui.Text{Common: ui.Common{Key: "new"}, Wrap: ui.WrapWord, Spans: []ui.Span{{T: newURL, S: "link", Href: newURL}}},
		}
		hints = []app.Hint{{Keys: "r", What: "check again"}, {Keys: "q", What: "quit"}}
	case stepDone:
		name := ""
		if m.result != nil {
			name = m.result.Workspace
		}
		kids = []tern.Element{
			head(ui.IconCheck, "ok", "Signed in", "Opening "+name+"…"),
		}
	}
	if m.err != "" {
		kids = append(kids, txt("err", "mc.signin.error", m.err))
	}
	if len(hints) > 0 {
		kids = append(kids, kit.Legend(hints))
	}
	card := ui.Col{Common: ui.Common{Key: "card", Role: "mc.signin"}, Children: kids}
	return tern.View{Main: ui.Col{Common: ui.Common{Key: "page", Role: "mc.signin.page"}, Align: ui.AlignCenter, Children: []tern.Element{card}}}
}

func (m *model) option(i int, icon ui.IconName, title, detail string) tern.Element {
	var mark ui.Mark
	end := []tern.Element{}
	if m.cursor == i {
		mark = kit.MarkCursor
		end = append(end, kit.Kbd("↵"))
	}
	return ui.Row{Common: ui.Common{Key: fmt.Sprint("opt", i), Role: "mc.signin.opt", Mark: mark, OnClick: func(*tern.Action) {
		m.mu.Lock()
		defer m.mu.Unlock()
		defer m.redraw()
		if m.step == stepChoose {
			m.choose(i)
		}
	}}, Align: ui.AlignCenter, Children: append([]tern.Element{
		el.Span{Common: ui.Common{Key: "ic"}, Class: "mc-si-oic", Children: []tern.Element{ui.Icon{Name: icon}}},
		ui.Col{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: []tern.Element{
			txt("title", "mc.signin.opt.title", title),
			txt("detail", kit.RoleCaption, detail),
		}},
	}, end...)}
}

func (m *model) chooseView(server string) ([]tern.Element, []app.Hint) {
	kids := []tern.Element{head(ui.IconLogIn, "", "Sign in to Multica", "tern-multica shows your Multica workspace next to your agent.")}
	if why, warn := reason(m.o.Reason); why != "" {
		role := "mc.signin.note"
		if warn {
			role = "mc.signin.warn"
		}
		kids = append(kids, txt("reason", role, why))
	}
	kids = append(kids,
		ui.Col{Common: ui.Common{Key: "opts", Role: "mc.signin.opts"}, Children: []tern.Element{
			m.option(0, ui.IconGlobe, "Sign in with browser", "Opens Multica in your browser; this pane continues by itself. Recommended."),
			m.option(1, ui.IconKeyRound, "Paste a token", "A personal access token (mul_…) from Settings → API tokens."),
		}},
		txt("server", kit.RoleCaption, server),
		spans("other", "mc.signin.small", kit.Sp("Other ways to sign in: ", "strong"), kit.Sp("environment variables (MULTICA_TOKEN, MULTICA_WORKSPACE_SLUG), ", ""), kit.Sp("--token", "code"), kit.Sp(", or the multica CLI config (", ""), kit.Sp("multica login", "code"), kit.Sp("). ", ""), kit.Sp("tern-multica --help", "code"), kit.Sp(" lists them.", "")),
	)
	if m.cfg.Saved.Ignored != "" {
		kids = append(kids, txt("ignored", "mc.signin.small", "Your saved sign-in was not used: "+m.cfg.Saved.Ignored+"."))
	}
	if o := m.cfg.Origin["token"]; o == "env" || o == "flag" {
		what := "MULTICA_TOKEN is set in this pane’s environment"
		if o == "flag" {
			what = "--token was given"
		}
		kids = append(kids, txt("envtok", "mc.signin.small", what+" and wins over a saved sign-in: after signing in here, remove it so the next start uses the new sign-in."))
	}
	return kids, []app.Hint{{Keys: "↵", What: "choose"}, {Keys: "j/k", What: "move"}, {Keys: "q", What: "quit"}}
}

func (m *model) waitingView(server string) ([]tern.Element, []app.Hint) {
	f := m.flow
	if f == nil {
		return []tern.Element{head(ui.IconGlobe, "", "Finish signing in in your browser", server)}, nil
	}
	u := f.LoginURL()
	left := time.Until(f.Deadline()).Round(time.Second)
	if left < 0 {
		left = 0
	}
	sub := fmt.Sprintf("Waiting for the browser · %d:%02d left", int(left.Minutes()), int(left.Seconds())%60)
	kids := []tern.Element{head(ui.IconGlobe, "", "Finish signing in in your browser", sub)}
	if m.openErr == nil {
		kids = append(kids, txt("why", "mc.signin.why", "A browser tab should have opened at Multica. Sign in there; this page continues by itself. No tab? Open the link below on any browser that can reach this machine."))
	} else {
		kids = append(kids, txt("why", "mc.signin.why", "Couldn’t open a browser here ("+m.openErr.Error()+"). Open the link below in your browser to sign in; this page continues by itself."))
	}
	box := []tern.Element{
		ui.Text{Common: ui.Common{Key: "link", Role: "mc.signin.url"}, Wrap: ui.WrapWord, Spans: []ui.Span{{T: u, S: "link", Href: u}}},
		ui.Input{Common: ui.Common{Key: "url", OnAction: map[string]func(*tern.Action){"open": func(*tern.Action) {
			m.mu.Lock()
			defer m.mu.Unlock()
			defer m.redraw()
			m.openURL()
		}}}, Field: ui.Field{Text: u, Readonly: true, Buttons: []ui.FieldButton{
			{Act: "copy", Text: "Copy", Icon: ui.IconCopy, Title: "Copy the sign-in link"},
			{Act: "open", Text: "Open again", Icon: ui.IconGlobe, Title: "Open the sign-in link in a browser"},
		}}, Mono: true},
	}
	kids = append(kids, ui.Col{Common: ui.Common{Key: "box", Role: "mc.signin.box"}, Children: box})
	host := f.CallbackHost()
	if m.ssh && auth.IsLoopback(host) {
		kids = append(kids, ui.Col{Common: ui.Common{Key: "ssh", Role: "mc.signin.box"}, Children: []tern.Element{
			txt("t", "mc.signin.why", "Remote SSH session: the browser on your computer must reach this machine’s port "+fmt.Sprint(f.Port())+". Before opening the link there, forward it in another terminal on your computer:"),
			code("cmd", auth.TunnelHint(f.Port())),
		}})
	}
	if !auth.IsLoopback(host) {
		kids = append(kids, txt("lan", "mc.signin.warn", auth.LANWarning(host)))
	}
	kids = append(kids, ui.Row{Common: ui.Common{Key: "actions", Role: "mc.signin.actions"}, Children: []tern.Element{
		ui.Button{Common: ui.Common{Key: "cancel", OnClick: func(*tern.Action) {
			m.mu.Lock()
			defer m.mu.Unlock()
			defer m.redraw()
			m.back()
		}}, Text: "Cancel", Keys: []string{"esc"}},
	}})
	return kids, []app.Hint{{Keys: "o", What: "open again"}, {Keys: "esc", What: "cancel"}}
}

func (m *model) workspaceView(server string) ([]tern.Element, []app.Hint) {
	sub := "Signed in as " + m.cred.User.Display()
	if !m.fresh {
		sub = server
	}
	rows := make([]tern.Element, 0, len(m.workspaces))
	for i, w := range m.workspaces {
		var mark ui.Mark
		if i == m.cursor {
			mark = kit.MarkCursor
		}
		meta := w.Slug
		if w.IssuePrefix != "" {
			meta += " · " + w.IssuePrefix
		}
		rows = append(rows, ui.Row{Common: ui.Common{Key: "ws-" + w.ID, Role: "mc.signin.ws", Mark: mark, OnClick: func(*tern.Action) {
			m.mu.Lock()
			defer m.mu.Unlock()
			defer m.redraw()
			if m.step == stepWorkspace {
				m.cursor = i
				m.pick(i)
			}
		}}, Align: ui.AlignCenter, Children: []tern.Element{
			kit.Avatar(w.Name, kit.KindSquad, ui.SizeSM), // the web draws workspaces as rounded squares
			ui.Text{Common: ui.Common{Key: "n", Role: "mc.signin.opt.title", Grow: 1, Basis: ui.BasisFrac(0)}, Text: w.Name},
			ui.Text{Common: ui.Common{Key: "m", Role: kit.RoleCaption}, Text: strings.TrimSpace(meta)},
		}})
	}
	kids := []tern.Element{
		head(ui.IconUsers, "", "Choose a workspace", sub),
		txt("why", "mc.signin.why", "Pick the workspace this pane shows. It is saved with your sign-in; run tern-multica login to change it."),
		ui.Col{Common: ui.Common{Key: "list"}, Gap: ui.GapXS, Children: rows},
	}
	return kids, []app.Hint{{Keys: "↵", What: "open"}, {Keys: "j/k", What: "move"}, {Keys: "q", What: "quit"}}
}
