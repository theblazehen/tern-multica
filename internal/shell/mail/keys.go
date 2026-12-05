package mail

import (
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
)

// pane is one of the three areas that can hold the keyboard.
type pane int

const (
	paneFolders pane = iota
	paneMiddle
	paneReading
)

func (p pane) String() string { return [...]string{"Folders", "List", "Reading"}[p] }

// panes are the focusable panes for the current view: a list-detail view has a reading pane, a full view
// does not.
func panes(listDetail bool) []pane {
	if listDetail {
		return []pane{paneFolders, paneMiddle, paneReading}
	}
	return []pane{paneFolders, paneMiddle}
}

// cycle is tab / shift-tab through the panes, wrapping.
func cycle(cur pane, listDetail bool, delta int) pane {
	ps := panes(listDetail)
	i := 0
	for n, p := range ps {
		if p == cur {
			i = n
		}
	}
	n := len(ps)
	return ps[((i+delta)%n+n)%n]
}

// clampPane keeps the focus on a pane that exists for the current view.
func clampPane(p pane, listDetail bool) pane {
	if p == paneReading && !listDetail {
		return paneMiddle
	}
	return p
}

// act is what the shell does with a key.
type act int

const (
	actNone    act = iota // not the shell's: the focused pane gets it
	actFocus              // focus decision.to
	actStep               // step the active folder by decision.n
	actJump               // jump to the n-th top-level folder
	actFold               // ctrl+b
	actSwap               // `|`: the other of middle/reading becomes the wider
	actEqual              // `=`
	actOpen               // enter in the list: the view handles it, then the reading pane takes the keys
	actSwallow            // a key the focused folder pane does not use: nobody else gets it
	actSearch             // `/` with the folders focused: the search sheet
	actNew                // `c` with the folders focused: the new-issue form
)

// facts is the state a key decision depends on (the focused pane's view/panel is not capturing).
type facts struct {
	focus      pane
	listDetail bool // the middle view is a list with a reading pane
	selected   bool // the middle view has an issue under its cursor
	claimsH    bool // the focused content's legend uses h (h then belongs to it, not to pane focus)
	claimsL    bool
	claimsEq   bool // the middle view uses = or |
	folders    int  // top-level folder count (digit range)
}

type decision struct {
	act act
	to  pane
	n   int
}

// keyIs reports whether k is the printable key s with no modifiers but shift.
func keyIs(k tern.Key, s string) bool {
	return !k.Ctrl && !k.Alt && !k.Meta && (k.Name == s || k.Text == s)
}

// decide maps a key to a shell action.
func decide(f facts, k tern.Key) decision {
	switch {
	case k.Ctrl && k.Name == "b":
		return decision{act: actFold}
	case k.Ctrl || k.Alt || k.Meta:
		return decision{}
	case k.Name == "tab" && !k.Shift:
		return decision{act: actFocus, to: cycle(f.focus, f.listDetail, 1)}
	case k.Name == "backtab", k.Name == "tab" && k.Shift:
		return decision{act: actFocus, to: cycle(f.focus, f.listDetail, -1)}
	case keyIs(k, "]"):
		return decision{act: actStep, n: 1}
	case keyIs(k, "["):
		return decision{act: actStep, n: -1}
	case f.listDetail && !f.claimsEq && (keyIs(k, "|") || keyIs(k, `\`)):
		return decision{act: actSwap}
	case f.listDetail && !f.claimsEq && keyIs(k, "="):
		return decision{act: actEqual}
	}
	switch f.focus {
	case paneFolders:
		switch {
		case k.Name == "j" || k.Name == "down":
			return decision{act: actStep, n: 1}
		case k.Name == "k" || k.Name == "up":
			return decision{act: actStep, n: -1}
		case k.Name == "enter" || k.Name == "l" || k.Name == "right":
			return decision{act: actFocus, to: paneMiddle}
		case k.Name == "/":
			return decision{act: actSearch}
		case k.Name == "c":
			return decision{act: actNew}
		case k.Name == "q":
			return decision{} // quits
		}
		if i := indexForDigit(k.Name); i >= 0 {
			if i < f.folders {
				return decision{act: actJump, n: i}
			}
		}
		return decision{act: actSwallow}
	case paneMiddle:
		switch {
		case k.Name == "h" && !f.claimsH:
			return decision{act: actFocus, to: paneFolders}
		case k.Name == "l" && !f.claimsL && f.listDetail:
			return decision{act: actFocus, to: paneReading}
		case k.Name == "enter" && f.listDetail && f.selected:
			return decision{act: actOpen}
		}
	case paneReading:
		switch {
		case k.Name == "escape", k.Name == "h" && !f.claimsH:
			return decision{act: actFocus, to: paneMiddle}
		}
	}
	return decision{}
}

// claims reports which of h, l and =/| a legend already uses. Hints are the views' honest key lists ("h/l",
// "j k", "⇧E"), so the shell yields those keys rather than shadowing them.
func claims(h []app.Hint) (hKey, lKey, eq bool) {
	for _, x := range h {
		for _, tok := range strings.FieldsFunc(x.Keys, func(r rune) bool { return r == ' ' || r == '/' || r == ',' || r == '\u00a0' }) {
			switch {
			case tok == "=", tok == "|":
				eq = true
			case strings.Trim(tok, "hjkl←↑↓→") == "": // "h", "hjkl", "←→": a vim/arrow cluster names each key
				hKey = hKey || strings.ContainsAny(tok, "h←")
				lKey = lKey || strings.ContainsAny(tok, "l→")
			}
		}
	}
	return hKey, lKey, eq
}

// shellHints is the shell's part of the legend after the focused pane's own; it offers exactly the keys
// decide takes in this state.
func shellHints(f facts, rail railMode) []app.Hint {
	var h []app.Hint
	switch f.focus {
	case paneFolders:
		h = append(h, app.Hint{Keys: "j/k", What: "folder"}, app.Hint{Keys: "1-9", What: "jump"}, app.Hint{Keys: "enter", What: "open"},
			app.Hint{Keys: "/", What: "search"}, app.Hint{Keys: "c", What: "new issue"})
	case paneMiddle:
		if f.listDetail && f.selected {
			h = append(h, app.Hint{Keys: "enter", What: "read"})
		}
	case paneReading:
		h = append(h, app.Hint{Keys: "esc", What: "back to list"})
	}
	h = append(h, app.Hint{Keys: "tab", What: "pane"}, app.Hint{Keys: "[\u00a0]", What: "folder"})
	fold := "fold folders"
	if rail == railIcons {
		fold = "unfold folders"
	}
	h = append(h, app.Hint{Keys: "⌃b", What: fold})
	if f.listDetail && !f.claimsEq {
		h = append(h, app.Hint{Keys: "|", What: "swap widths"})
	}
	return append(h, app.Hint{Keys: "q", What: "quit"})
}

// dedupe drops hints whose keys an earlier hint already explains.
func dedupe(h []app.Hint) []app.Hint {
	seen := map[string]bool{}
	out := h[:0:0]
	for _, x := range h {
		if !seen[x.Keys] {
			seen[x.Keys] = true
			out = append(out, x)
		}
	}
	return out
}
