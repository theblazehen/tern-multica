package chrome

import (
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
)

func TestMode(t *testing.T) {
	for _, tc := range []struct {
		mode, text string
		tone       ui.Tone
	}{
		{"realtime", "Live", ui.ToneSuccess},
		{"realtime (reconnecting)", "Reconnecting", ui.ToneWarning},
		{"polling", "Polling", ui.ToneMuted},
		{"fixture", "Fixture", ui.ToneMuted},
		{"", "Connecting", ui.ToneMuted},
	} {
		if got := ModeText(tc.mode); got != tc.text {
			t.Errorf("ModeText(%q) = %q want %q", tc.mode, got, tc.text)
		}
		if got := ModeTone(tc.mode); got != tc.tone {
			t.Errorf("ModeTone(%q) = %q want %q", tc.mode, got, tc.tone)
		}
	}
}

func TestIcon(t *testing.T) {
	if Icon("board") != "kanban" || Icon("inbox") != "inbox" {
		t.Error("known views keep the web sidebar's icons")
	}
	if Icon("someday") != "box" {
		t.Error("an unknown view gets the fallback icon")
	}
}

// TestHomeTrail: esc returns to Home only from the view reached from Home, until navigation moves on.
func TestHomeTrail(t *testing.T) {
	var h HomeTrail
	steps := []struct {
		active string
		back   bool
	}{ // started elsewhere (no trail), a hop from Home, redraws, moved on (forgotten), back home
		{"window", false},
		{"home", false},
		{"mine", true},
		{"mine", true},
		{"board", false},
		{"mine", false},
		{"home", false},
		{"window", true},
		{"home", false},
	}
	for i, s := range steps {
		h.Track(s.active)
		if got := h.Back(s.active); got != s.back {
			t.Errorf("step %d (%s): back=%v want %v", i, s.active, got, s.back)
		}
	}
	if got := WithBack(nil, true); len(got) != 1 || got[0] != BackHint {
		t.Errorf("WithBack adds the hint: %v", got)
	}
	if own := []app.Hint{{Keys: "esc", What: "close"}}; len(WithBack(own, true)) != 1 {
		t.Errorf("WithBack keeps a view's own esc")
	}
}
