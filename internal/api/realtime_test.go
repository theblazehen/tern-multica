package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeWS speaks the server side of /ws: first-frame auth, then a script of frames.
func fakeWS(t *testing.T, conns *atomic.Int32, script func(n int32, c *websocket.Conn)) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ws" || r.URL.Query().Get("workspace_id") != "ws-1" {
			http.Error(w, `{"error":"workspace_id or workspace_slug required"}`, http.StatusBadRequest)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		_, data, err := c.Read(ctx)
		if err != nil {
			return
		}
		var auth struct {
			Type    string `json:"type"`
			Payload struct {
				Token string `json:"token"`
			} `json:"payload"`
		}
		json.Unmarshal(data, &auth)
		if auth.Type != "auth" || auth.Payload.Token != "mul_ok" {
			c.Write(ctx, websocket.MessageText, []byte(`{"error":"invalid token"}`))
			return
		}
		c.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_ack"}`))
		script(conns.Add(1), c)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func nextEvent(t *testing.T, ch <-chan Event) Event {
	t.Helper()
	select {
	case ev, ok := <-ch:
		if !ok {
			t.Fatal("events closed")
		}
		return ev
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for event")
	}
	return Event{}
}

func TestRealtimeEventsAndReconnect(t *testing.T) {
	var conns atomic.Int32
	srv := fakeWS(t, &conns, func(n int32, c *websocket.Conn) {
		ctx := context.Background()
		if n == 1 {
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"pong"}`))
			c.Write(ctx, websocket.MessageText, []byte(`{"type":"issue:updated","payload":{"issue":{"id":"i1","status":"done","project_id":"p1"},"status_changed":true,"prev_status":"in_review"},"actor_id":"u1","actor_type":"member"}`))
			c.Close(websocket.StatusGoingAway, "restart") // force a reconnect
			return
		}
		c.Write(ctx, websocket.MessageText, []byte(`{"type":"task:message","payload":{"task_id":"t1","issue_id":"i1","seq":4,"type":"text","content":"hi"},"actor_id":"","actor_type":"system"}`))
		time.Sleep(200 * time.Millisecond)
	})
	rt := NewRealtime(Config{ServerURL: srv.URL, Token: "mul_ok", WorkspaceID: "ws-1"}, WithBackoff(10*time.Millisecond, 50*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()

	if ev := nextEvent(t, rt.Events()); ev.Type != ConnConnected {
		t.Fatalf("first event %q", ev.Type)
	}
	ev := nextEvent(t, rt.Events())
	if ev.Type != EvIssueUpdated || ev.Kind() != KindIssue || ev.ActorID != "u1" {
		t.Fatalf("got %+v", ev)
	}
	var ch IssueChange
	if err := ev.Decode(&ch); err != nil || !ch.StatusChanged || ch.Issue.Status != "done" || ch.PrevStatus != "in_review" {
		t.Fatalf("decode %+v %v", ch, err)
	}
	if r := ev.Refs(); r.IssueID != "i1" || r.ProjectID != "p1" {
		t.Fatalf("refs %+v", r)
	}
	if ev := nextEvent(t, rt.Events()); ev.Type != ConnDisconnected {
		t.Fatalf("want disconnect, got %q", ev.Type)
	}
	if ev := nextEvent(t, rt.Events()); ev.Type != ConnConnected {
		t.Fatalf("want reconnect, got %q", ev.Type)
	}
	ev = nextEvent(t, rt.Events())
	if ev.Type != EvTaskMessage || ev.Refs().TaskID != "t1" || ev.Refs().IssueID != "i1" {
		t.Fatalf("got %+v", ev)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("run returned %v", err)
	}
}

func TestRealtimeAuthRejectedStops(t *testing.T) {
	var conns atomic.Int32
	srv := fakeWS(t, &conns, func(int32, *websocket.Conn) {})
	rt := NewRealtime(Config{ServerURL: srv.URL, Token: "mul_bad", WorkspaceID: "ws-1"}, WithBackoff(time.Millisecond, time.Millisecond))
	err := rt.Run(context.Background())
	if !errors.Is(err, ErrRealtimeAuth) {
		t.Fatalf("err = %v", err)
	}
	if st, _ := rt.State(); st != "stopped" {
		t.Fatalf("state %s", st)
	}
	// Agent task tokens are refused before dialling.
	rt = NewRealtime(Config{ServerURL: srv.URL, Token: "mat_x", WorkspaceID: "ws-1"})
	if err := rt.Run(context.Background()); !errors.Is(err, ErrRealtimeAuth) {
		t.Fatalf("mat_: %v", err)
	}
	// ...unless a PAT is supplied for realtime.
	rt = NewRealtime(Config{ServerURL: srv.URL, Token: "mat_x", RealtimeToken: "mul_ok", WorkspaceID: "ws-1"})
	if rt.token != "mul_ok" {
		t.Fatal("RealtimeToken not used")
	}
}

// A server that never accepts must surface as a disconnect with the reason (the UI shows
// "Reconnecting", not a live connection that never came up), and keep retrying.
func TestRealtimeUnreachableReportsDisconnect(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // connection refused from now on
	rt := NewRealtime(Config{ServerURL: url, Token: "mul_ok", WorkspaceID: "ws-1"}, WithBackoff(time.Millisecond, 5*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rt.Run(ctx) }()
	for i := range 2 {
		if ev := nextEvent(t, rt.Events()); ev.Type != ConnDisconnected || ev.Error == "" {
			t.Fatalf("attempt %d: %+v", i, ev)
		}
	}
	if st, err := rt.State(); st != "reconnecting" || err == nil {
		t.Fatalf("state %s %v", st, err)
	}
	cancel()
	<-done
}

func TestParseFrameAndKinds(t *testing.T) {
	for _, f := range []string{`{"type":"pong"}`, `{"type":"auth_ack"}`, `{"error":"invalid token"}`, `not json`, `{"type":"subscribe_ack","payload":{}}`} {
		if _, ok := ParseFrame([]byte(f)); ok {
			t.Errorf("control frame %s passed", f)
		}
	}
	cases := map[string]Kind{
		"inbox:new": KindInbox, "chat:done": KindChat, "autopilot:run_start": KindAutopilot, "issue_labels:changed": KindIssue,
		"comment:resolved": KindComment, "reaction:added": KindComment, "activity:created": KindTimeline, "pin:deleted": KindPin,
		"issue_view:changed": KindView, "issue_status:changed": KindStatus, "daemon:register": KindRuntime, "github_installation:created": KindOther,
	}
	for typ, want := range cases {
		ev, ok := ParseFrame([]byte(`{"type":"` + typ + `","payload":{}}`))
		if !ok || ev.Kind() != want {
			t.Errorf("%s → %s, want %s", typ, ev.Kind(), want)
		}
	}
	ev, _ := ParseFrame([]byte(`{"type":"inbox:new","payload":{"item":{"id":"n1","issue_id":"i9","recipient_id":"u1"}}}`))
	if r := ev.Refs(); r.InboxItemID != "n1" || r.IssueID != "i9" || r.RecipientID != "u1" {
		t.Errorf("inbox refs %+v", r)
	}
	ev, _ = ParseFrame([]byte(`{"type":"comment:deleted","payload":{"comment_id":"c1","issue_id":"i2"}}`))
	var cc CommentChange
	if ev.Decode(&cc); cc.CommentID != "c1" || cc.IssueID != "i2" {
		t.Errorf("comment change %+v", cc)
	}
}

func TestBackoffBounds(t *testing.T) {
	rt := NewRealtime(Config{}, WithBackoff(time.Second, 30*time.Second))
	for attempt, base := range []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second} {
		for range 20 {
			d := rt.backoff(attempt)
			if d < base*8/10 || d > base*12/10 {
				t.Fatalf("attempt %d: %v outside ±20%% of %v", attempt, d, base)
			}
		}
	}
}

func TestWSURL(t *testing.T) {
	rt := NewRealtime(Config{ServerURL: "https://project.example/", WorkspaceSlug: "blaze"})
	u, err := rt.WSURL()
	if err != nil || u != "wss://project.example/ws?client_platform=tern-multica&workspace_slug=blaze" {
		t.Fatalf("%s %v", u, err)
	}
}
