package list

import (
	"testing"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// fakePanel is an app.IssuePanel showing a fixed issue.
type fakePanel struct {
	app.IssuePanel
	ident string
}

func (p *fakePanel) Ident() string { return p.ident }

func TestSelected(t *testing.T) {
	groups := []grp{{Key: "status:todo", Issues: []*domain.Issue{iss("1", "todo"), iss("2", "todo")}, Total: 3}}
	rows := flatten(groups, map[string]bool{}, true) // g:status:todo, 1, 2, more:status:todo
	cases := []struct {
		name   string
		cursor string
		search []domain.SearchResult
		active bool
		scur   int
		detail string
		focus  bool
		want   string
	}{
		{name: "issue row", cursor: "2", want: "NW-2"},
		{name: "group header", cursor: "g:status:todo", want: ""},
		{name: "more row", cursor: "more:status:todo", want: ""},
		{name: "peek without focus follows cursor", cursor: "1", detail: "NW-9", want: "NW-1"},
		{name: "focused panel wins", cursor: "1", detail: "NW-9", focus: true, want: "NW-9"},
		{name: "focused empty panel falls back", cursor: "1", focus: true, want: "NW-1"},
		{name: "search cursor", cursor: "1", active: true, scur: 1, search: []domain.SearchResult{{Issue: domain.Issue{Identifier: "NW-7"}}, {Issue: domain.Issue{Identifier: "NW-8"}}}, want: "NW-8"},
		{name: "search without results", cursor: "1", active: true, want: ""},
	}
	for _, tc := range cases {
		v := newView(kindList)
		v.groups, v.rows, v.cursor = groups, rows, tc.cursor
		v.search.active, v.search.cur, v.search.results = tc.active, tc.scur, tc.search
		v.detail, v.detailFocus = &fakePanel{ident: tc.detail}, tc.focus
		if got := v.Selected(nil); got != tc.want {
			t.Errorf("%s: Selected = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := newView(kindMine).Selected(nil); got != "" {
		t.Errorf("empty mine: Selected = %q, want \"\"", got)
	}
}
