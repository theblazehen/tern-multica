package store

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

type fakeServer struct {
	mu      sync.Mutex
	issue   domain.Issue
	failPut bool
	gate    chan struct{} // when non-nil, PUT waits on it
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/api/issues" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(map[string]any{"issues": []domain.Issue{f.issue}, "total": 1})
	case r.URL.Path == "/api/issues/i1" && r.Method == http.MethodGet:
		json.NewEncoder(w).Encode(f.issue)
	case r.URL.Path == "/api/issues/i1" && r.Method == http.MethodPut:
		gate := f.gate
		f.mu.Unlock()
		if gate != nil {
			<-gate
		}
		f.mu.Lock()
		if f.failPut {
			w.WriteHeader(http.StatusInternalServerError)
			io.WriteString(w, `{"error":"boom"}`)
			return
		}
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		if s, ok := m["status"].(string); ok {
			f.issue.Status = s
		}
		f.issue.Revision++
		json.NewEncoder(w).Encode(f.issue)
	default:
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":"not found"}`)
	}
}

func newTestStore(t *testing.T, h http.Handler) *Store {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := api.New(api.Config{ServerURL: srv.URL, Token: "mul_x", WorkspaceID: "ws"}, api.WithRetries(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	s := New(context.Background(), c, nil, Options{})
	t.Cleanup(s.Close)
	return s
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func statusOf(s *Store) string {
	all, _ := s.Issues()
	if len(all) == 0 {
		return ""
	}
	return all[0].Status
}

// A failing server must not be re-asked on every read: before the backoff, each failed issue load
// notified, the redraw re-read and reloaded at once (thousands of requests per second on a 401).
func TestFailedLoadsBackOff(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	s := newTestStore(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid token"}`)
	}))
	changes := s.Subscribe()
	read := func() (State, State) {
		_, a := s.Issues()
		_, b := s.Labels()
		return a, b
	}
	read()
	deadline := time.After(300 * time.Millisecond)
	for done := false; !done; { // a render loop: re-read on every change, as the app does
		select {
		case <-changes:
			read()
		case <-deadline:
			done = true
		default:
			read() // and on key presses
			time.Sleep(time.Millisecond)
		}
	}
	is, ls := read()
	if !errors.Is(is.Err, api.ErrUnauthorized) || !errors.Is(ls.Err, api.ErrUnauthorized) {
		t.Fatalf("errors not surfaced: %v / %v", is.Err, ls.Err)
	}
	mu.Lock()
	defer mu.Unlock()
	if hits["/api/issues"] != 1 || hits["/api/labels"] != 1 {
		t.Fatalf("storm: %v", hits)
	}
}

func TestRetryDelay(t *testing.T) {
	ra := &api.Error{Status: 429, RetryAfter: 90 * time.Second}
	for _, c := range []struct {
		n    int
		err  error
		want time.Duration
	}{
		{1, errors.New("x"), 2 * time.Second}, {2, errors.New("x"), 4 * time.Second}, {5, errors.New("x"), 32 * time.Second},
		{9, errors.New("x"), time.Minute}, {1, ra, 90 * time.Second},
	} {
		if got := retryDelay(c.n, c.err); got != c.want {
			t.Errorf("retryDelay(%d, %v) = %v, want %v", c.n, c.err, got, c.want)
		}
	}
}

func TestOptimisticRollback(t *testing.T) {
	fs := &fakeServer{issue: domain.Issue{ID: "i1", Identifier: "NW-1", Status: "todo", Revision: 1}, failPut: true, gate: make(chan struct{})}
	s := newTestStore(t, fs)
	changes := s.Subscribe()
	if _, st := s.Issues(); st.Loaded || !st.Loading {
		t.Fatalf("first read must be loading: %+v", st)
	}
	waitFor(t, "issues loaded", func() bool { _, st := s.Issues(); return st.Loaded })

	done := make(chan error)
	go func() {
		_, err := s.SetStatus(context.Background(), "i1", "done")
		done <- err
	}()
	waitFor(t, "optimistic status", func() bool { return statusOf(s) == "done" })
	close(fs.gate) // server answers 500
	if err := <-done; !errors.Is(err, api.ErrServer) {
		t.Fatalf("err %v", err)
	}
	if got := statusOf(s); got != "todo" {
		t.Fatalf("rollback: status %s", got)
	}
	// Subscribers saw issue changes (coalesced).
	select {
	case c := <-changes:
		if c.Kind != api.KindIssue {
			t.Fatalf("change %+v", c)
		}
	case <-time.After(time.Second):
		t.Fatal("no change notification")
	}
}

func TestOptimisticCommit(t *testing.T) {
	fs := &fakeServer{issue: domain.Issue{ID: "i1", Status: "todo", Revision: 1}}
	s := newTestStore(t, fs)
	waitFor(t, "loaded", func() bool { _, st := s.Issues(); return st.Loaded })
	is, err := s.SetStatus(context.Background(), "i1", "in_review")
	if err != nil || is.Revision != 2 {
		t.Fatalf("%+v %v", is, err)
	}
	all, _ := s.Issues()
	if all[0].Status != "in_review" || all[0].Revision != 2 {
		t.Fatalf("server value not committed: %+v", all[0])
	}
}

func TestSubscribeCoalesces(t *testing.T) {
	s := New(context.Background(), nil, nil, Options{})
	defer s.Close()
	ch := s.Subscribe()
	time.Sleep(10 * time.Millisecond)
	for i := range 50 {
		s.notify(Change{Kind: api.KindIssue, IDs: []string{string(rune('a' + i%5))}})
	}
	s.notify(Change{Kind: api.KindInbox})
	time.Sleep(50 * time.Millisecond)
	var got []Change
	timeout := time.After(200 * time.Millisecond)
loop:
	for {
		select {
		case c := <-ch:
			got = append(got, c)
		case <-timeout:
			break loop
		}
	}
	// The first issue change may be delivered alone; the rest merge into one issue change with
	// the 5 distinct ids, plus one inbox change.
	issues, inbox, ids := 0, 0, map[string]bool{}
	for _, c := range got {
		switch c.Kind {
		case api.KindIssue:
			issues++
			for _, id := range c.IDs {
				ids[id] = true
			}
		case api.KindInbox:
			inbox++
		}
	}
	if issues > 2 || inbox != 1 || len(ids) != 5 {
		t.Fatalf("not coalesced: %d issue changes, %d inbox, ids %v", issues, inbox, ids)
	}
}

func TestApplyIssueEvent(t *testing.T) {
	fs := &fakeServer{issue: domain.Issue{ID: "i1", Status: "todo", Revision: 1, Labels: &[]domain.Label{{ID: "l1"}}}}
	s := newTestStore(t, fs)
	waitFor(t, "loaded", func() bool { _, st := s.Issues(); return st.Loaded })
	s.Apply(api.NewEvent(api.EvIssueUpdated, map[string]any{"issue": map[string]any{"id": "i1", "status": "blocked", "revision": 3}, "status_changed": true}))
	all, _ := s.Issues()
	if all[0].Status != "blocked" || all[0].Labels == nil || (*all[0].Labels)[0].ID != "l1" {
		t.Fatalf("event not applied or labels dropped: %+v", all[0])
	}
	s.Apply(api.NewEvent(api.EvIssueLabelsChanged, map[string]any{"issue_id": "i1", "labels": []any{map[string]any{"id": "l2"}}, "issue_revision": 4}))
	all, _ = s.Issues()
	if (*all[0].Labels)[0].ID != "l2" || all[0].Revision != 4 {
		t.Fatalf("labels event: %+v", all[0])
	}
	s.Apply(api.NewEvent(api.EvIssueDeleted, map[string]any{"issue_id": "i1"}))
	if all, _ = s.Issues(); len(all) != 0 {
		t.Fatal("delete event")
	}
}

func TestTaskMessageMergeBySeq(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"task_id":"t1","seq":1,"type":"text","content":"a"},{"task_id":"t1","seq":3,"type":"text","content":"c"}]`)
	})
	s := newTestStore(t, h)
	s.TaskMessages("t1")
	waitFor(t, "transcript", func() bool { _, st := s.TaskMessages("t1"); return st.Loaded })
	s.Apply(api.NewEvent(api.EvTaskMessage, map[string]any{"task_id": "t1", "seq": 2, "type": "text", "content": "b"}))
	s.Apply(api.NewEvent(api.EvTaskMessage, map[string]any{"task_id": "t1", "seq": 3, "type": "text", "content": "c2"}))
	ms, _ := s.TaskMessages("t1")
	var got []string
	for _, m := range ms {
		got = append(got, m.Content)
	}
	if strings.Join(got, ",") != "a,b,c2" {
		t.Fatalf("merge: %v", got)
	}
}

func TestComputeListBoard(t *testing.T) {
	is := func(id, status, prio string) domain.Issue {
		return domain.Issue{ID: id, Status: status, Priority: domain.Priority(prio), CreatedAt: domain.Time{Time: time.Unix(int64(len(id)), 0)}}
	}
	data := []domain.Issue{is("a", "todo", "low"), is("bb", "todo", "urgent"), is("c", "cancelled", "high"), is("d", "done", "none")}
	c := query.NewContext(query.Catalog{})
	res := ComputeList(data, ListSpec{Display: domain.ViewDisplay{SortBy: "priority", SortDirection: "asc"}}, c)
	if res.Total != 3 || len(res.Groups) != 6 { // 7 built-ins minus hidden cancelled; the cancelled issue is not shown
		t.Fatalf("groups %d total %d", len(res.Groups), res.Total)
	}
	if g := res.Groups[1]; g.Key != "status:todo" || g.Issues[0].ID != "bb" {
		t.Fatalf("todo column sorted by priority: %+v", g)
	}
	res = ComputeList(data, ListSpec{Grouping: "none", Hidden: []string{}, Query: domain.ViewQuery{PriorityFilters: []string{"none"}, NegatedFilters: []string{"priority"}}}, c)
	if res.Total != 3 || len(res.Groups) != 1 {
		t.Fatalf("negated priority, no grouping: %+v", res)
	}
}

func TestPinStore(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	ps, err := NewPinStore("")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ps.Get("ws", "window-A"); ok {
		t.Fatal("empty store has a pin")
	}
	if err := ps.Set("ws", "window-A", WindowPin{IssueID: "i1", Identifier: "NW-1"}); err != nil {
		t.Fatal(err)
	}
	ps.Set("ws", "window-B", WindowPin{IssueID: "i2"})
	p, ok, _ := ps.Get("ws", "window-A")
	if !ok || p.IssueID != "i1" || p.PinnedAt.IsZero() {
		t.Fatalf("%+v %v", p, ok)
	}
	if _, ok, _ := ps.Get("other-ws", "window-A"); ok {
		t.Fatal("pins must be per workspace")
	}
	ps2, _ := NewPinStore("") // persisted across instances
	if p, ok, _ := ps2.Get("ws", "window-B"); !ok || p.IssueID != "i2" {
		t.Fatal("not persisted")
	}
	ps.Clear("ws", "window-A")
	if _, ok, _ := ps.Get("ws", "window-A"); ok {
		t.Fatal("clear")
	}
	if !strings.HasPrefix(ps.dir, dir) {
		t.Fatalf("not under XDG_STATE_HOME: %s", ps.dir)
	}
}
