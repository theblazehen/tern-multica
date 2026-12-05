package window

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// StatusAge is how long an issue has been in its current status.
type StatusAge struct {
	Since time.Time
	From  string // previous status key ("" when unknown or since creation)
	// Exact is true when Since comes from the timeline (the status_changed activity into the current
	// status, or creation when the status never changed). False means Since is updated_at: an upper
	// bound on how recently anything changed, shown as approximate.
	Exact bool
}

// TimeInStatus derives the time in status from the issue timeline. The web UI has no such number
// (it is derived here): the latest status_changed activity whose `to` is the current status gives the start;
// a loaded timeline with no status change at all means the issue has had its status since creation.
// Anything else (timeline not loaded, or its last change disagrees with the issue) falls back to
// updated_at, marked approximate.
func TimeInStatus(is *domain.Issue, timeline []domain.TimelineEntry, loaded bool) StatusAge {
	approx := StatusAge{Since: is.UpdatedAt.Time}
	if !loaded {
		return approx
	}
	for i := len(timeline) - 1; i >= 0; i-- {
		e := &timeline[i]
		if e.Type != "activity" || e.Action == nil || *e.Action != "status_changed" {
			continue
		}
		var d struct {
			From string `json:"from"`
			To   string `json:"to"`
		}
		if json.Unmarshal(e.Details, &d) != nil || d.To != is.Status {
			return approx
		}
		return StatusAge{Since: e.CreatedAt.Time, From: d.From, Exact: true}
	}
	if !is.CreatedAt.IsZero() {
		return StatusAge{Since: is.CreatedAt.Time, Exact: true}
	}
	return approx
}

// ChecklistItem is one `- [ ]` / `- [x]` line of a description.
type ChecklistItem struct {
	Text string
	Done bool
}

var checkRe = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([ xX])\]\s+(.*\S)\s*$`)

// Checklist extracts the task-list items of a markdown description, skipping fenced code.
func Checklist(desc string) []ChecklistItem {
	var out []ChecklistItem
	fenced := false
	for _, line := range strings.Split(desc, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := checkRe.FindStringSubmatch(line); m != nil {
			out = append(out, ChecklistItem{Text: m[2], Done: m[1] != " "})
		}
	}
	return out
}

// Progress counts done items.
func Progress(items []ChecklistItem) (done, total int) {
	for _, it := range items {
		if it.Done {
			done++
		}
	}
	return done, len(items)
}

var (
	mdLink   = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	mdCode   = regexp.MustCompile("`+([^`]*)`+")
	mdStars  = regexp.MustCompile(`\*{1,3}`)
	mdUnders = regexp.MustCompile(`(^|\W)_{1,3}|_{1,3}(\W|$)`) // emphasis only: snake_case keeps its _
	mdPrefix = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)]|>)\s+`)
)

// plainMarks drops emphasis marks from a line of markdown, keeping inline code verbatim (without its
// backticks) and underscores inside words.
func plainMarks(t string) string {
	var b strings.Builder
	last := 0
	strip := func(s string) string {
		s = mdStars.ReplaceAllString(s, "")
		return mdUnders.ReplaceAllString(s, "$1$2")
	}
	for _, m := range mdCode.FindAllStringSubmatchIndex(t, -1) {
		b.WriteString(strip(t[last:m[0]]))
		b.WriteString(t[m[2]:m[3]])
		last = m[1]
	}
	b.WriteString(strip(t[last:]))
	return b.String()
}

// Summary is the description's first prose paragraph as plain text (headings, task lists, code, tables
// and rules skipped), cut to n runes at a word boundary.
func Summary(desc string, n int) string {
	var para []string
	fenced := false
	for _, line := range strings.Split(desc, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fenced = !fenced
			continue
		}
		skip := fenced || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "|") || checkRe.MatchString(line) ||
			strings.Trim(t, "-*_= ") == "" && t != ""
		if t == "" || skip {
			if len(para) > 0 && t == "" {
				break
			}
			continue
		}
		t = mdPrefix.ReplaceAllString(t, "")
		t = mdLink.ReplaceAllString(t, "$1")
		t = plainMarks(t)
		para = append(para, t)
	}
	s := strings.Join(para, " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}

// ErrNoIdent is returned for input that cannot name an issue.
var ErrNoIdent = errors.New("type an issue number like 42 or an identifier like NW-42")

var identRe = regexp.MustCompile(`^#?([A-Za-z]+)?-?#?(\d+)$`)

// ResolveIdent turns user input into an identifier: "42", "#42" → "<prefix>-42"; "nw-42" →
// "NW-42". A different prefix is kept (the server resolves or rejects it).
func ResolveIdent(input, prefix string) (string, error) {
	s := strings.TrimSpace(input)
	m := identRe.FindStringSubmatch(s)
	if m == nil {
		return "", ErrNoIdent
	}
	n, err := strconv.Atoi(m[2])
	if err != nil || n <= 0 {
		return "", ErrNoIdent
	}
	p := strings.ToUpper(m[1])
	if p == "" {
		if prefix == "" {
			return "", errors.New("workspace prefix unknown yet: type the full identifier (NW-42)")
		}
		p = strings.ToUpper(prefix)
	}
	return p + "-" + strconv.Itoa(n), nil
}

// Mine reports whether the viewer owns the issue's work: assigned to them, or to an agent they own, or
// to a squad led by such an agent (the web's "my work" = assigned + my agents).
func Mine(is *domain.Issue, q *query.Context) bool {
	if q == nil || q.Me == "" {
		return false
	}
	typ, id := is.Assignee()
	ownsAgent := func(aid string) bool {
		a := q.Agents[aid]
		return a != nil && a.OwnerID != nil && *a.OwnerID == q.Me
	}
	switch typ {
	case domain.ActorMember:
		return id == q.Me
	case domain.ActorAgent:
		return ownsAgent(id)
	case domain.ActorSquad:
		if s := q.Squads[id]; s != nil {
			return ownsAgent(s.LeaderID)
		}
	}
	return false
}

func open(is *domain.Issue, q *query.Context) bool {
	c := q.Category(is)
	return c != "done" && c != "closed"
}

func started(is *domain.Issue, q *query.Context) bool { return q.Category(is) == "started" }

// byWork orders issues the way the window lists them: started work first (in progress, review,
// blocked), then todo, then backlog; within a group the most recently updated first.
func byWork(xs []*domain.Issue) {
	slices.SortStableFunc(xs, func(a, b *domain.Issue) int {
		ra, rb := workRank(a), workRank(b)
		if ra != rb {
			return ra - rb
		}
		return b.UpdatedAt.Compare(a.UpdatedAt.Time)
	})
}

func workRank(is *domain.Issue) int {
	switch is.Category() {
	case domain.CategoryInProgress:
		return 0
	case domain.CategoryInReview:
		return 1
	case domain.CategoryBlocked:
		return 2
	case domain.CategoryTodo:
		return 3
	case domain.CategoryBacklog:
		return 4
	}
	return 5
}

// Lists are the unpinned overview: open issues assigned to the viewer (or their agents), and the
// workspace's other started issues.
type Lists struct {
	Mine       []*domain.Issue
	InProgress []*domain.Issue
}

// Overview computes the unpinned lists.
func Overview(all []domain.Issue, q *query.Context) Lists {
	var l Lists
	for i := range all {
		is := &all[i]
		switch {
		case !open(is, q):
		case Mine(is, q):
			l.Mine = append(l.Mine, is)
		case started(is, q):
			l.InProgress = append(l.InProgress, is)
		}
	}
	byWork(l.Mine)
	byWork(l.InProgress)
	return l
}

// CycleSet is what n/p step through: the viewer's open issues; when they have none (an agent token's
// user, a quiet week), the workspace's started issues. The label says which.
func CycleSet(all []domain.Issue, q *query.Context) ([]*domain.Issue, string) {
	l := Overview(all, q)
	if len(l.Mine) > 0 {
		return l.Mine, "your open issues"
	}
	return l.InProgress, "issues in progress"
}

// Step returns the identifier delta steps from cur in set (wrapping); from an issue outside the set,
// +1 goes to the first and -1 to the last.
func Step(set []*domain.Issue, cur string, delta int) string {
	if len(set) == 0 {
		return ""
	}
	i := slices.IndexFunc(set, func(is *domain.Issue) bool { return is.Identifier == cur })
	if i < 0 {
		if delta > 0 {
			return set[0].Identifier
		}
		return set[len(set)-1].Identifier
	}
	n := len(set)
	return set[((i+delta)%n+n)%n].Identifier
}

// LatestComments returns the newest k live comments, newest first.
func LatestComments(cs []domain.Comment, k int) []domain.Comment {
	var out []domain.Comment
	for i := len(cs) - 1; i >= 0 && len(out) < k; i-- {
		if cs[i].DeletedAt.IsZero() && strings.TrimSpace(cs[i].Content) != "" {
			out = append(out, cs[i])
		}
	}
	return out
}

// ChildProgress counts done-category children (the web's sub-issue progress: done / total, cancelled
// included in the total as the web does).
func ChildProgress(children []domain.Issue, q *query.Context) (done, total int) {
	for i := range children {
		if q.Category(&children[i]) == "done" {
			done++
		}
	}
	return done, len(children)
}
