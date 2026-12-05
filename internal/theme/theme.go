// Package theme is the global stylesheet that makes tern-multica look like the Multica web app
// (docs/styling.md). It registers, from init, a few sheets that install before every view's own sheet
// (sheets install sorted by name):
//
//	00-theme   tokens (the web palette in light and dark), the remap of Tern's own variables, the page
//	           canvas and the type roles
//	10-kinds   Tern's stock kinds restyled the web way, so every view changes with no code change:
//	           tables, tabs, lists and nav, cards, sections, buttons, badges, keys, kv, inputs, overlays,
//	           pickers, toasts, scrollbars
//	20-kit     the kit components (internal/kit web.go, rows.go): status and priority glyphs, label and
//	           meta chips, avatars, issue rows and group heads, board columns and cards, property rows
//
// Tern scopes the sheets to our surface. Rules lead with `.sf-sans` (the region class of our sans
// surface) so they outrank Tern's chat-skin rules by one class without !important.
package theme

import (
	"embed"
	"strings"

	"github.com/theblazehen/tern-multica/internal/app"
)

// FollowTernTheme switches the neutral palette (text, lines, canvas, surfaces, selection, brand) from
// the web app's own colors to whatever Tern theme the user runs. Status, priority and label colors stay
// the web's either way. false (the default) is the faithful web look; set true to follow Tern themes.
const FollowTernTheme = false

//go:embed css/*.css
var files embed.FS

// Sheets returns the stylesheets in install order as (name, css) pairs.
func Sheets() [][2]string {
	tokens := "css/tokens-web.css"
	if FollowTernTheme {
		tokens = "css/tokens-tern.css"
	}
	return [][2]string{
		{"00-theme", read(tokens) + "\n" + read("css/base.css")},
		{"10-kinds", read("css/kinds.css")},
		{"20-kit", read("css/kit.css")},
	}
}

func read(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic("theme: " + err.Error()) // embedded at build time: a missing file is a build bug
	}
	return strings.TrimSpace(string(b))
}

func init() {
	for _, s := range Sheets() {
		app.RegisterStyle(s[0], s[1])
	}
}
