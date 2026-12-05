package kit

import (
	"strings"
	"unicode/utf16"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
)

// Line is a key-driven text field. Tern does not edit for the program: the app owns the text and the caret
// and re-renders the field after every key. Line handles the keys a terminal user expects (typing, paste,
// backspace/delete, arrows, home/end, ctrl-a/e/u/k/w, word moves) and, in Multi mode, newlines.
type Line struct {
	Text []rune
	Cur  int
	// Multi makes the field multi-line: shift+enter or alt+enter inserts a newline, plain enter submits.
	Multi bool
}

// NewLine returns a field with initial text, the caret at its end.
func NewLine(s string, multi bool) *Line { l := &Line{Multi: multi}; l.Set(s); return l }

// Set replaces the text and puts the caret at the end.
func (l *Line) Set(s string) { l.Text = []rune(s); l.Cur = len(l.Text) }

// String is the text.
func (l *Line) String() string { return string(l.Text) }

// Empty reports whether the field is blank (whitespace only).
func (l *Line) Empty() bool { return strings.TrimSpace(string(l.Text)) == "" }

// Clear empties the field.
func (l *Line) Clear() { l.Text, l.Cur = nil, 0 }

func (l *Line) insert(r []rune) {
	out := make([]rune, 0, len(l.Text)+len(r))
	out = append(out, l.Text[:l.Cur]...)
	out = append(out, r...)
	out = append(out, l.Text[l.Cur:]...)
	l.Text, l.Cur = out, l.Cur+len(r)
}

func (l *Line) del(from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(l.Text) {
		to = len(l.Text)
	}
	if from >= to {
		return
	}
	l.Text = append(l.Text[:from:from], l.Text[to:]...)
	l.Cur = from
}

func (l *Line) wordLeft() int {
	i := l.Cur
	for i > 0 && l.Text[i-1] == ' ' {
		i--
	}
	for i > 0 && l.Text[i-1] != ' ' {
		i--
	}
	return i
}

func (l *Line) wordRight() int {
	i := l.Cur
	for i < len(l.Text) && l.Text[i] == ' ' {
		i++
	}
	for i < len(l.Text) && l.Text[i] != ' ' {
		i++
	}
	return i
}

// Result of feeding a key to a Line.
type Result int

const (
	Ignored   Result = iota // the key is not an editing key (the caller may use it)
	Edited                  // the text or caret changed
	Submitted               // enter: the caller should take String()
	Cancelled               // escape
)

// Key applies a key press.
func (l *Line) Key(k tern.Key) Result {
	switch {
	case k.Name == "escape":
		return Cancelled
	case k.Name == "enter":
		if l.Multi && (k.Shift || k.Alt) {
			l.insert([]rune{'\n'})
			return Edited
		}
		return Submitted
	case k.Name == "paste":
		l.insert([]rune(strings.ReplaceAll(k.Text, "\r\n", "\n")))
		return Edited
	case k.Name == "backspace":
		if k.Ctrl || k.Alt {
			l.del(l.wordLeft(), l.Cur)
		} else {
			l.del(l.Cur-1, l.Cur)
		}
		return Edited
	case k.Name == "delete":
		l.del(l.Cur, l.Cur+1)
		return Edited
	case k.Name == "left":
		if k.Ctrl || k.Alt {
			l.Cur = l.wordLeft()
		} else if l.Cur > 0 {
			l.Cur--
		}
		return Edited
	case k.Name == "right":
		if k.Ctrl || k.Alt {
			l.Cur = l.wordRight()
		} else if l.Cur < len(l.Text) {
			l.Cur++
		}
		return Edited
	case k.Name == "home" || (k.Ctrl && k.Name == "a"):
		l.Cur = 0
		return Edited
	case k.Name == "end" || (k.Ctrl && k.Name == "e"):
		l.Cur = len(l.Text)
		return Edited
	case k.Ctrl && k.Name == "u":
		l.del(0, l.Cur)
		return Edited
	case k.Ctrl && k.Name == "k":
		l.del(l.Cur, len(l.Text))
		return Edited
	case k.Ctrl && k.Name == "w":
		l.del(l.wordLeft(), l.Cur)
		return Edited
	case k.Name == "space" && !k.Ctrl:
		l.insert([]rune{' '})
		return Edited
	case k.Text != "" && !k.Ctrl && !k.Meta && !k.Alt:
		l.insert([]rune(k.Text))
		return Edited
	}
	return Ignored
}

// cursor16 is the caret in UTF-16 units, which is what Tern's cursor props use.
func (l *Line) cursor16() int { return len(utf16.Encode(l.Text[:l.Cur])) }

// Node renders the field as an input (single line) or editor (multi-line) with the caret drawn.
func (l *Line) Node(key, placeholder string, buttons ...ui.FieldButton) tern.Element {
	cur := l.cursor16()
	f := ui.Field{Text: l.String(), Cursor: &cur, Placeholder: ui.T(placeholder), Buttons: buttons}
	if l.Multi {
		return ui.Editor{Common: ui.Common{Key: key}, Field: f, MaxLines: 8}
	}
	return ui.Input{Common: ui.Common{Key: key}, Field: f}
}
