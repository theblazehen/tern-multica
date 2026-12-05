package views

import (
	"slices"
	"testing"

	"github.com/theblazehen/tern-multica/internal/app"
)

func TestMovePin(t *testing.T) {
	ids := []string{"a", "b", "c"}
	cases := []struct {
		i, delta int
		want     []string
		ok       bool
	}{
		{1, -1, []string{"b", "a", "c"}, true},
		{1, 1, []string{"a", "c", "b"}, true},
		{0, -1, ids, false},
		{2, 1, ids, false},
	}
	for _, tc := range cases {
		got, ok := movePin(ids, tc.i, tc.delta)
		if ok != tc.ok || !slices.Equal(got, tc.want) {
			t.Errorf("movePin(%d,%+d) = %v %v", tc.i, tc.delta, got, ok)
		}
	}
	if !slices.Equal(ids, []string{"a", "b", "c"}) {
		t.Fatal("movePin must not edit its input")
	}
}

func TestLayoutAndTabOpen(t *testing.T) {
	v := &View{tab: "all", cursor: "builtin:all_issues"}
	if got := app.LayoutOf(v); got != app.PaneFull {
		t.Fatalf("LayoutOf = %v, want PaneFull", got)
	}
	cases := []struct {
		ident, tab, cursor string
		ok                 bool
	}{
		{"tab:pins", "pins", "", true},
		{"tab:pins", "pins", "", true},
		{"tab:nope", "pins", "", false},
		{"view:v1", "all", "view:v1", true},
		{"tab:all", "all", "view:v1", true}, // already there: the cursor stays
		{"tab:mine", "mine", "", true},
		{"NW-1", "mine", "", false},
	}
	for _, tc := range cases {
		ok := v.Open(nil, tc.ident)
		if ok != tc.ok || v.tab != tc.tab || v.cursor != tc.cursor {
			t.Errorf("Open(%q) = %v tab %q cursor %q, want %v %q %q", tc.ident, ok, v.tab, v.cursor, tc.ok, tc.tab, tc.cursor)
		}
	}
}

func TestGridColumnsByDensity(t *testing.T) {
	shown := func(d app.Density) []string {
		var out []string
		for _, gc := range gridCols {
			if densityRank(d) >= densityRank(gc.from) {
				out = append(out, gc.id)
			}
		}
		return out
	}
	if got := shown(app.Compact); len(got) != 0 {
		t.Errorf("compact keeps name + star only, got %v", got)
	}
	if got := shown(app.Normal); !slices.Equal(got, []string{"where", "vis"}) {
		t.Errorf("normal: %v", got)
	}
	if got := shown(app.Wide); !slices.Equal(got, []string{"where", "n", "vis", "owner"}) {
		t.Errorf("wide: %v", got)
	}
}
