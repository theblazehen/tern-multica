package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

func testClient(t *testing.T, h http.HandlerFunc, opts ...Option) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Config{ServerURL: srv.URL, Token: "mul_test", WorkspaceID: "ws-1"}, opts...)
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func TestHeadersAndPagination(t *testing.T) {
	const total = 230
	var calls []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer mul_test" {
			t.Errorf("auth header %q", got)
		}
		if got := r.Header.Get("X-Workspace-ID"); got != "ws-1" {
			t.Errorf("workspace header %q", got)
		}
		calls = append(calls, r.URL.RawQuery)
		lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		off, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		var page []domain.Issue
		for i := off; i < total && i < off+lim; i++ {
			page = append(page, domain.Issue{ID: strconv.Itoa(i), Number: i})
		}
		json.NewEncoder(w).Encode(map[string]any{"issues": page, "total": total, "future_field": 1})
	})
	all, err := c.ListAllIssues(context.Background(), ListIssuesParams{Statuses: []string{"todo", "in_review"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != total || all[229].Number != 229 {
		t.Fatalf("got %d issues", len(all))
	}
	want := []string{"limit=100&statuses=todo%2Cin_review", "limit=100&offset=100&statuses=todo%2Cin_review", "limit=100&offset=200&statuses=todo%2Cin_review"}
	if len(calls) != len(want) {
		t.Fatalf("calls %v", calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Errorf("call %d = %q, want %q", i, calls[i], want[i])
		}
	}
}

func TestListParamsEncoding(t *testing.T) {
	q := ListIssuesParams{
		AssigneeFilters: []domain.ActorRef{{Type: "agent", ID: "a1"}, {Type: "member", ID: "u1"}}, IncludeNoAssignee: true,
		IDs: []string{}, Limit: 500, Sort: "priority", Direction: "desc",
		Properties: map[string][]domain.PropertyFilterValue{"p1": {{Eq: "opt"}, {Op: "gt", Eq: "3"}}},
	}.Values()
	if q.Get("assignee_filters") != "agent:a1,member:u1" || q.Get("include_no_assignee") != "true" {
		t.Errorf("assignee params: %v", q)
	}
	if _, ok := q["ids"]; !ok || q.Get("ids") != "" {
		t.Errorf("empty ids must be sent present-but-empty: %v", q)
	}
	if q.Get("limit") != "100" {
		t.Errorf("limit must clamp to 100, got %s", q.Get("limit"))
	}
	if q.Get("properties") != `{"p1":["opt",{"op":"gt","value":"3"}]}` {
		t.Errorf("properties = %s", q.Get("properties"))
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status   int
		body     string
		sentinel error
		human    bool
	}{
		{401, `{"error":"invalid token"}`, ErrUnauthorized, false},
		{403, `{"error":"inbox access requires the runtime owner's verified human trigger"}`, ErrForbidden, true},
		{404, `{"error":"issue not found"}`, ErrNotFound, false},
		{409, `{"error":"resource changed since it was loaded","code":"revision_conflict"}`, ErrConflict, false},
		{500, `oops`, ErrServer, false},
	}
	for _, tc := range cases {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, tc.body)
		})
		_, err := c.Inbox(context.Background())
		if !errors.Is(err, tc.sentinel) {
			t.Errorf("%d: %v is not %v", tc.status, err, tc.sentinel)
		}
		if IsHumanOnly(err) != tc.human {
			t.Errorf("%d: IsHumanOnly = %v", tc.status, !tc.human)
		}
		var ae *Error
		if errors.As(err, &ae) && tc.status == 409 && ae.Code != "revision_conflict" {
			t.Errorf("code not parsed: %+v", ae)
		}
	}
}

func TestRateLimitRetry(t *testing.T) {
	var n atomic.Int32
	var slept []time.Duration
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) <= 2 {
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"too many requests"}`)
			return
		}
		io.WriteString(w, `{"id":"u1","name":"Maya"}`)
	})
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	me, err := c.Me(context.Background())
	if err != nil || me.Name != "Maya" {
		t.Fatalf("me=%+v err=%v", me, err)
	}
	if len(slept) != 2 || slept[0] != 3*time.Second {
		t.Fatalf("slept %v", slept)
	}

	// POST is never retried; the 429 surfaces with RetryAfter.
	n.Store(0)
	c2 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"reason_code":"quota_exceeded"}`)
	})
	_, err = c2.TriggerAutopilot(context.Background(), "ap1", "")
	var ae *Error
	if !errors.As(err, &ae) || !errors.Is(err, ErrRateLimited) || ae.RetryAfter != 120*time.Second || n.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, n.Load())
	}

	// A Retry-After beyond maxWait is not slept on.
	n.Store(0)
	c3 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	}, WithRetries(3, 30*time.Second))
	if _, err := c3.Me(context.Background()); !errors.Is(err, ErrRateLimited) || n.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, n.Load())
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if d := parseRetryAfter("7", now); d != 7*time.Second {
		t.Error(d)
	}
	if d := parseRetryAfter(now.Add(90*time.Second).Format(http.TimeFormat), now); d != 90*time.Second {
		t.Error(d)
	}
	if d := parseRetryAfter("soon", now); d != 0 {
		t.Error(d)
	}
}

func TestIssueUpdateKeyPresence(t *testing.T) {
	var got map[string]any
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/issues/NW-1" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"id":"i1","status":"done"}`)
	})
	if _, err := c.Assign(context.Background(), "NW-1", "", "", true); err != nil {
		t.Fatal(err)
	}
	if v, ok := got["assignee_id"]; !ok || v != nil {
		t.Errorf("unassign must send assignee_id:null, got %v", got)
	}
	if got["suppress_run"] != true || len(got) != 3 {
		t.Errorf("body %v", got)
	}
	status := "done"
	c.UpdateIssue(context.Background(), "NW-1", IssueUpdate{Status: &status, DueDate: Clear[string](), StartDate: Set("2026-12-24")})
	if got["status"] != "done" || got["start_date"] != "2026-12-24" {
		t.Errorf("body %v", got)
	}
	if v, ok := got["due_date"]; !ok || v != nil {
		t.Errorf("due_date clear: %v", got)
	}
	if _, ok := got["title"]; ok {
		t.Errorf("absent fields must not be sent: %v", got)
	}
}

func TestMoveRequestAlwaysSendsNeighbours(t *testing.T) {
	b, _ := json.Marshal(MoveRequest{Status: new("in_review")})
	var m map[string]any
	json.Unmarshal(b, &m)
	if v, ok := m["before_id"]; !ok || v != nil {
		t.Errorf("before_id must be present and null: %s", b)
	}
	if _, ok := m["after_id"]; !ok {
		t.Errorf("after_id missing: %s", b)
	}
}

func TestDiscoverConfig(t *testing.T) {
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, ".multica", "profiles", "work"), 0o755)
	os.WriteFile(filepath.Join(home, ".multica", "config.json"), []byte(`{"server_url":"https://cli.example/","workspace_id":"ws-cli","token":"mul_cli","device_name":"x"}`), 0o600)
	os.WriteFile(filepath.Join(home, ".multica", "profiles", "work", "config.json"), []byte(`{"server_url":"https://work.example","workspace_id":"ws-work","token":"mul_work"}`), 0o600)
	env := func(m map[string]string) Env {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}

	c, err := discoverConfig(ConfigFlags{}, env(nil), home)
	if err != nil || c.ServerURL != "https://cli.example" || c.Token != "mul_cli" || c.WorkspaceID != "ws-cli" {
		t.Fatalf("cli fallback: %+v %v", c, err)
	}
	c, _ = discoverConfig(ConfigFlags{WorkspaceID: "ws-flag"}, env(map[string]string{"MULTICA_TOKEN": "mul_env"}), home)
	if c.Token != "mul_env" || c.WorkspaceID != "ws-flag" || c.Origin["token"] != "env" || c.Origin["workspace_id"] != "flag" {
		t.Fatalf("precedence: %+v", c)
	}
	c, _ = discoverConfig(ConfigFlags{Profile: "work"}, env(nil), home)
	if c.Token != "mul_work" || c.ServerURL != "https://work.example" {
		t.Fatalf("profile: %+v", c)
	}
	// An agent task token keeps REST on mat_ but borrows the CLI PAT for /ws.
	c, _ = discoverConfig(ConfigFlags{}, env(map[string]string{"MULTICA_TOKEN": "mat_task", "MULTICA_WORKSPACE_ID": "ws-cli", "MULTICA_SERVER_URL": "https://x"}), home)
	if c.Token != "mat_task" || c.RealtimeToken != "mul_cli" {
		t.Fatalf("realtime token: %+v", c)
	}
	// ...but not for a different workspace.
	c, _ = discoverConfig(ConfigFlags{}, env(map[string]string{"MULTICA_TOKEN": "mat_task", "MULTICA_WORKSPACE_ID": "other", "MULTICA_SERVER_URL": "https://x"}), home)
	if c.RealtimeToken != "" {
		t.Fatalf("borrowed a PAT for another workspace")
	}
	if _, err := discoverConfig(ConfigFlags{}, env(nil), t.TempDir()); err == nil {
		t.Fatal("expected missing-token error")
	}
	if s := (Config{Token: "mul_secretvalue"}).String(); strings.Contains(s, "secretvalue") {
		t.Fatalf("String leaks token: %s", s)
	}
}

func TestParseSource(t *testing.T) {
	for in, want := range map[string]Source{
		"":                   {Kind: SourceLive},
		"live":               {Kind: SourceLive},
		"fixture:fixtures/x": {Kind: SourceFixture, Dir: "fixtures/x"},
	} {
		got, err := ParseSource(in)
		if err != nil || got != want {
			t.Errorf("%q → %+v %v", in, got, err)
		}
	}
	for _, bad := range []string{"fixture:", "fixtures/demo", "replay"} {
		if _, err := ParseSource(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
