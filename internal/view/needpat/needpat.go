// Package needpat renders the honest state for a feature the server keeps for people: the inbox and chat
// answer 403 to an agent task token (mat_), because they are one person's own data. It explains what the
// app is signed in as and how to give it a personal access token (mul_), using the flags/env/config that
// internal/api's DiscoverConfig reads. Used by the inbox and chat views (and Home's tiles say the same in
// one line).
package needpat

import (
	"errors"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func init() { app.RegisterStyle("50-needpat", css) }

// css draws the card like the web's settings/empty cards: a radius-12 surface card with a hairline, a
// toned icon in a soft circle, a title, the why in body text, numbered steps with round step badges and
// the commands as inline code chips, the small print in caption.
const css = `
.sf-col[data-role='mc.needpat'] { max-width: 680px; padding: 20px 22px 18px; gap: 12px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-row[data-role='mc.needpat.head'] { gap: 12px; }
.mc-np-ic { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 36px; height: 36px; border-radius: 50%; color: var(--mc-warning); background: rgb(from var(--mc-warning) r g b / 14%); }
.mc-np-ic .sf-icon, .mc-np-ic .sf-icon .ico { width: 17px; height: 17px; }
.sf-text[data-role='mc.needpat.why'] { font-size: 13.5px; line-height: 21px; color: var(--mc-fg2); }
.sf-col[data-role='mc.needpat.steps'] { gap: 10px; padding: 12px 14px; border-radius: 10px; background: rgb(from var(--mc-mutedbg) r g b / 60%); }
.sf-row[data-role='mc.needpat.step'] { gap: 10px; align-items: flex-start; }
.mc-np-n { display: inline-flex; flex: none; align-items: center; justify-content: center; width: 20px; height: 20px; margin-top: 0; border-radius: 50%; font: 600 11px/1 var(--sans); color: var(--mc-fg); background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-row[data-role='mc.needpat.way'] { gap: 2px 8px; flex-wrap: wrap; align-items: baseline; }
.sf-row[data-role='mc.needpat.way'] .sf-text[data-role='mc.caption'] { min-width: 15em; }
.mc-np-code { flex: none; padding: 1px 6px; border-radius: 5px; font: 12px/18px var(--mono, ui-monospace, monospace); color: var(--mc-fg); background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line); }
.sf-text[data-role='mc.needpat.small'] { font-size: 12px; line-height: 17px; color: var(--mc-muted); }
`

// TokenKind is the class of the credential the app runs with: "mul", "mat", "jwt", "unknown" (from the
// fixture's recorded token kind when replaying). Never the value.
func TokenKind(c *app.Ctx) string {
	if m, ok := c.Store.Fixture(); ok {
		return m.TokenKind
	}
	return api.TokenKind(c.Store.Client().Config().Token)
}

// Is reports whether err is the server refusing a machine credential on a person's route.
func Is(err error) bool { return api.IsHumanOnly(err) }

// Message is the server's refusal text, for the card's small print.
func Message(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		return e.Message
	}
	return err.Error()
}

// signedAs names the credential kind in words.
func signedAs(kind string) string {
	switch kind {
	case "mul":
		return "a personal access token"
	case "jwt":
		return "a browser session token"
	}
	return "an agent task token (mat_…)"
}

// Card is the designed state: what is missing, why, and exactly how to fix it. feature is "inbox" or
// "chat"; what says what the person would see ("your notifications").
func Card(c *app.Ctx, feature, what string, err error) tern.Element {
	step := func(key, n string, body ...tern.Element) tern.Element {
		return ui.Row{Common: ui.Common{Key: key, Role: "mc.needpat.step"}, Children: append([]tern.Element{
			el.Span{Common: ui.Common{Key: "n"}, Class: "mc-np-n", Text: n},
		}, ui.Col{Common: ui.Common{Key: "b", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapXS, Children: body})}
	}
	text := func(key string, spans ...ui.Span) tern.Element {
		return ui.Text{Common: ui.Common{Key: key}, Wrap: ui.WrapWord, Spans: spans}
	}
	way := func(key, code, note string) tern.Element {
		return ui.Row{Common: ui.Common{Key: key, Role: "mc.needpat.way"}, Children: []tern.Element{
			el.Span{Common: ui.Common{Key: "c"}, Class: "mc-np-code", Text: code},
			// no zero basis: a note that does not fit beside its chip wraps under it instead of into a sliver
			ui.Text{Common: ui.Common{Key: "t", Role: kit.RoleCaption, Grow: 1}, Wrap: ui.WrapWord, Text: note},
		}}
	}
	steps := ui.Col{Common: ui.Common{Key: "steps", Role: "mc.needpat.steps"}, Children: []tern.Element{
		step("s1", "1", text("t", kit.Sp("Create a token in Multica: ", ""), kit.Sp("Settings → API tokens", "strong"), kit.Sp(".", ""))),
		step("s2", "2", text("t", kit.Sp("Give it to tern-multica, any one of:", "")),
			way("w1", "--token mul_…", "flag; wins over a MULTICA_TOKEN the agent's daemon set"),
			way("w2", "MULTICA_TOKEN=mul_…", "environment, where no agent token is set"),
			way("w3", "multica login --token mul_…", "saves ~/.multica/config.json, read when no token is given")),
		step("s3", "3", text("t", kit.Sp("Restart this pane.", ""))),
	}}
	small := "Everything else in this app keeps working with the current token."
	kids := []tern.Element{
		ui.Row{Common: ui.Common{Key: "head", Role: "mc.needpat.head"}, Align: ui.AlignCenter, Children: []tern.Element{
			el.Span{Common: ui.Common{Key: "ic"}, Class: "mc-np-ic", Children: []tern.Element{ui.Icon{Name: ui.IconLock}}},
			ui.Col{Common: ui.Common{Key: "t", Grow: 1, Basis: ui.BasisFrac(0)}, Gap: ui.GapNone, Children: []tern.Element{
				ui.Text{Common: ui.Common{Key: "title", Role: kit.RoleHeading}, Wrap: ui.WrapWord, Text: "The " + feature + " needs your personal access token"},
				ui.Text{Common: ui.Common{Key: "as", Role: kit.RoleCaption}, Wrap: ui.WrapWord, Text: "Signed in with " + signedAs(TokenKind(c))},
			}},
		}},
		ui.Text{Common: ui.Common{Key: "why", Role: "mc.needpat.why"}, Wrap: ui.WrapWord,
			Text: "Multica keeps the " + feature + " for the person it belongs to, so the server only shows " + what + " to a personal access token (mul_…)."},
		steps,
		ui.Text{Common: ui.Common{Key: "rest", Role: "mc.needpat.small"}, Wrap: ui.WrapWord, Text: small},
	}
	if err != nil {
		kids = append(kids, ui.Text{Common: ui.Common{Key: "srv", Role: "mc.needpat.small"}, Wrap: ui.WrapWord, Text: "Server: 403 “" + Message(err) + "”"})
	}
	return ui.Col{Common: ui.Common{Key: "needpat", Role: "mc.needpat"}, Children: kids}
}
