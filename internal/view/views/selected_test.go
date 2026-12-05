package views

import (
	"testing"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func TestSelectedPin(t *testing.T) {
	rs := []pinRow{
		{pin: domain.Pin{ID: "p1", ItemType: "view", ItemID: "v1"}, kind: "view"},
		{pin: domain.Pin{ID: "p2", ItemType: "issue", ItemID: "u2"}, kind: "issue", ident: "NW-2"},
		{pin: domain.Pin{ID: "p3", ItemType: "issue", ItemID: "u3"}, kind: "issue"},
		{pin: domain.Pin{ID: "p4", ItemType: "project", ItemID: "pr4"}, kind: "project"},
	}
	cases := []struct {
		rows   []pinRow
		cursor string
		want   string
	}{
		{rs, "p2", "NW-2"},
		{rs, "p3", "u3"}, // issue not loaded: the pinned uuid
		{rs, "p1", ""},   // view pin
		{rs, "p4", ""},   // project pin
		{rs, "gone", ""}, // stale cursor falls back to the first row (a view)
		{rs[1:], "gone", "NW-2"},
		{nil, "p2", ""},
	}
	for _, tc := range cases {
		if got := selectedPin(tc.rows, tc.cursor); got != tc.want {
			t.Errorf("selectedPin(%d rows, %q) = %q, want %q", len(tc.rows), tc.cursor, got, tc.want)
		}
	}
}
