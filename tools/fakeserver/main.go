// Command fakeserver is a local stand-in for a Multica server, for exercising tern-multica's
// first-run and failure modes with the REAL binary (point --server-url at it). It serves a recorded
// fixture through the same in-memory replay the app uses for --source fixture:<dir> (so writes
// apply in memory), plus a /ws endpoint that forwards the replay's events, and injects failures on
// a schedule. It never talks to a real server.
//
//	go run ./tools/fakeserver -fixture fixtures/demo -addr 127.0.0.1:8787 \
//	    -schedule '20s=429,30s=ok,40s=500,50s=ok' -ws drop=15s
//	MULTICA_SERVER_URL=http://127.0.0.1:8787 MULTICA_TOKEN=mul_fake MULTICA_WORKSPACE_ID=<meta workspace_id> tern-multica
//
// Failure modes (-fail at start, or as schedule steps "<after>=<mode>"):
//
//	ok        serve the fixture
//	401       every /api request: 401 {"error":"invalid token"}
//	403       every /api request: 403 {"error":"not a member of this workspace"}
//	429       429 with Retry-After: 5
//	500|502|503  that status with an error body
//	hang      hold the request until the client gives up
//	slow=<d>  delay every response by d
//	flaky=<p> fail a fraction p (0..1) of requests with 503
//
// Other switches: -token (the only accepted bearer token besides the personal tokens minted by the
// sign-in below; "" accepts any), -ws ok|reject|none|drop=<d> (drop closes every socket d after auth;
// reconnects are accepted), -empty (zero issues and projects), -weird (retitle a few issues: very long,
// emoji, RTL, CJK, combining marks), schedule step "<after>=delete:<NW-N>" deletes an issue (and emits
// issue:deleted). Requests whose X-Workspace-ID/Slug do not match the fixture get 404
// {"error":"workspace not found"}.
//
// Browser sign-in (`tern-multica login --server-url URL --app-url URL`), the same origin serving the web
// app and the API:
//
//	GET  /login?cli_callback=&cli_state=  the web app's CLI login: checks the callback like the web
//	                                      (http, loopback; RFC 1918 IPv4 with -allow-private-callback)
//	                                      and answers 302 to <callback>?token=<fake session>&state=<state>,
//	                                      so an HTTP client following redirects stands in for a browser
//	POST /api/tokens                      needs "Authorization: Bearer <fake session>"; mints a mul_ token
//	GET  /api/me, /api/workspaces, …      accept the minted tokens
//
// -workspaces N (0..3, default 1) makes GET /api/workspaces list N workspaces: the fixture's, then
// made-up ones (only the fixture's has data).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/fixture"
)

type server struct {
	rp     *fixture.Replay
	wsID   string
	wsSlug string
	token  string
	wsMode string

	workspaces   int  // how many workspaces GET /api/workspaces lists
	allowPrivate bool // accept RFC 1918 IPv4 callbacks (ALLOW_PRIVATE_CLI_CALLBACK)

	mu      sync.Mutex
	mode    string
	clients map[chan api.Event]struct{}
	n       int
	minted  map[string]bool // personal access tokens issued by POST /api/tokens
}

func main() {
	dir := flag.String("fixture", "fixtures/demo", "fixture directory to serve")
	addr := flag.String("addr", "127.0.0.1:8787", "listen address")
	failMode := flag.String("fail", "ok", "failure mode at start (see package doc)")
	schedule := flag.String("schedule", "", "comma-separated <duration>=<mode|delete:NW-N> steps, relative to start")
	token := flag.String("token", "", "the only accepted bearer token besides minted ones (empty: any non-empty token)")
	wsMode := flag.String("ws", "ok", "websocket: ok, reject, none, drop=<duration>")
	empty := flag.Bool("empty", false, "serve an empty workspace (no issues, no projects)")
	weird := flag.Bool("weird", false, "retitle a few issues with long/emoji/RTL/CJK/combining titles")
	workspaces := flag.Int("workspaces", 1, "how many workspaces GET /api/workspaces lists (0..3; only the fixture's has data)")
	allowPrivate := flag.Bool("allow-private-callback", false, "accept RFC 1918 IPv4 sign-in callbacks, like a server with ALLOW_PRIVATE_CLI_CALLBACK=true")
	flag.Parse()

	src, err := *dir, error(nil)
	if *empty {
		if src, err = emptyCopy(*dir); err != nil {
			log.Fatal(err)
		}
	}
	rp, err := fixture.Load(src)
	if err != nil {
		log.Fatal(err)
	}
	s := newServer(rp, *token, *wsMode, *failMode)
	s.workspaces, s.allowPrivate = max(0, min(*workspaces, 3)), *allowPrivate
	if *weird {
		s.retitle()
	}
	go s.fanout()
	s.runSchedule(*schedule)

	log.Printf("fakeserver: %s on http://%s (workspace %s, mode %s, ws %s, %d workspace(s) listed)", *dir, *addr, s.wsID, s.mode, s.wsMode, s.workspaces)
	log.Fatal(http.ListenAndServe(*addr, s.mux()))
}

func newServer(rp *fixture.Replay, token, wsMode, mode string) *server {
	s := &server{rp: rp, wsID: rp.Meta().WorkspaceID, token: token, wsMode: wsMode, mode: mode, workspaces: 1,
		clients: map[chan api.Event]struct{}{}, minted: map[string]bool{}}
	if b, err := s.replay(http.MethodGet, "/api/workspaces/"+s.wsID, nil); err == nil {
		var w struct{ Slug string }
		_ = json.Unmarshal(b, &w)
		s.wsSlug = w.Slug
	}
	return s
}

func (s *server) mux() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", s.ws)
	mux.HandleFunc("/login", s.login)
	mux.HandleFunc("/", s.api)
	return mux
}

// emptyCopy writes a copy of the fixture without issues, projects, inbox, chat, autopilots, views and
// pins (the workspace, members, agents, statuses and properties stay): a brand-new workspace.
func emptyCopy(dir string) (string, error) {
	out, err := os.MkdirTemp("", "fakeserver-empty-")
	if err != nil {
		return "", err
	}
	drop := []string{"api/issues", "api/projects", "api/inbox", "api/chat", "api/autopilots", "api/issue-views", "api/pins", "api/tasks", "api/working-agents", "api/agent-task-snapshot", "api/agent-activity", "api/agent-run-counts"}
	blank := map[string]string{
		"api/issues@limit=100.json": `{"issues":[],"total":0}`, "api/projects.json": `{"projects":[],"total":0}`,
		"api/projects@include_archived=true.json": `{"projects":[],"total":0}`, "api/inbox.json": `[]`,
		"api/autopilots.json": `{"autopilots":[],"total":0}`, "api/issue-views@scope_type=all.json": `[]`, "api/pins@include=view.json": `[]`,
		"api/chat/sessions@status=all.json": `[]`, "api/agent-task-snapshot.json": `[]`, "api/working-agents@type=issue.json": `[]`,
	}
	err = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		for _, pre := range drop {
			if strings.HasPrefix(rel, pre) {
				return nil
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		dst := filepath.Join(out, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	for rel, body := range blank {
		dst := filepath.Join(out, rel)
		if err == nil {
			err = os.MkdirAll(filepath.Dir(dst), 0o755)
		}
		if err == nil {
			err = os.WriteFile(dst, []byte(body), 0o644)
		}
	}
	return out, err
}

func (s *server) setMode(m string) {
	s.mu.Lock()
	s.mode = m
	s.mu.Unlock()
	log.Printf("fakeserver: mode %s", m)
}

func (s *server) runSchedule(spec string) {
	start := time.Now()
	for _, step := range strings.Split(spec, ",") {
		after, what, ok := strings.Cut(strings.TrimSpace(step), "=")
		if !ok {
			continue
		}
		d, err := time.ParseDuration(after)
		if err != nil {
			log.Fatalf("schedule %q: %v", step, err)
		}
		go func() {
			time.Sleep(time.Until(start.Add(d)))
			if ident, ok := strings.CutPrefix(what, "delete:"); ok {
				_, err := s.replay(http.MethodDelete, "/api/issues/"+ident, nil)
				log.Printf("fakeserver: deleted %s (%v)", ident, err)
				return
			}
			s.setMode(what)
		}()
	}
}

// replay runs one request through the fixture replay as the workspace itself.
func (s *server) replay(method, path string, body []byte) ([]byte, error) {
	u, _ := url.Parse("http://fixture.invalid" + path)
	req, _ := http.NewRequest(method, u.String(), bytes.NewReader(body))
	req.Header.Set("X-Workspace-ID", s.wsID)
	resp, err := s.rp.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return b, fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, b)
	}
	return b, nil
}

func (s *server) retitle() {
	b, err := s.replay(http.MethodGet, "/api/issues?limit=6", nil)
	if err != nil {
		log.Fatal(err)
	}
	var page struct {
		Issues []struct{ ID, Identifier string } `json:"issues"`
	}
	_ = json.Unmarshal(b, &page)
	titles := []string{
		strings.Repeat("A very long issue title that keeps going to test wrapping and truncation in every pane ", 4) + "END",
		"🚀 Emoji everywhere 🎉✨🔥 — with a ZWJ family 👩‍👩‍👧‍👦 and flags 🇩🇪🇯🇵",
		"עברית: כותרת בכיוון ימין לשמאל עם מספר 300 ו-English mixed in",
		"العربية: عنوان طويل من اليمين إلى اليسار",
		"中文标题：测试宽字符的换行与截断，日本語のタイトルも混ぜる",
		"Combining marks: Z̷a̴l̸g̶o̵ te̸x̷t and a\u200bzero\u200bwidth\u200bspace and a tab\there",
	}
	for i, is := range page.Issues {
		if i >= len(titles) {
			break
		}
		body, _ := json.Marshal(map[string]string{"title": titles[i]})
		if _, err := s.replay(http.MethodPut, "/api/issues/"+is.ID, body); err != nil {
			log.Printf("retitle %s: %v", is.ID, err)
		} else {
			log.Printf("retitled %s: %.40s", is.Identifier, titles[i])
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) api(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	mode := s.mode
	s.n++
	n := s.n
	s.mu.Unlock()
	start := time.Now()
	status := s.handle(w, r, mode)
	log.Printf("#%d %s %s -> %d (%s, %v)", n, r.Method, r.URL.RequestURI(), status, mode, time.Since(start).Round(time.Millisecond))
}

func (s *server) handle(w http.ResponseWriter, r *http.Request, mode string) int {
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return http.StatusNotFound
	}
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.URL.Path == "/api/tokens" || r.URL.Path == "/api/tokens/" {
		return s.tokens(w, r, tok)
	}
	if !s.accepts(tok) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return http.StatusUnauthorized
	}
	name, arg, _ := strings.Cut(mode, "=")
	switch name {
	case "401":
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return http.StatusUnauthorized
	case "403":
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not a member of this workspace"})
		return http.StatusForbidden
	case "429":
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit exceeded"})
		return http.StatusTooManyRequests
	case "500", "502", "503":
		code, _ := strconv.Atoi(name)
		writeJSON(w, code, map[string]string{"error": "upstream exploded (fakeserver " + name + ")"})
		return code
	case "hang":
		<-r.Context().Done()
		return 0
	case "slow":
		d, _ := time.ParseDuration(arg)
		select {
		case <-time.After(d):
		case <-r.Context().Done():
			return 0
		}
	case "flaky":
		p, _ := strconv.ParseFloat(arg, 64)
		if rand.Float64() < p {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "flaky (fakeserver)"})
			return http.StatusServiceUnavailable
		}
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/api/workspaces" || r.URL.Path == "/api/workspaces/") && s.workspaces != 1 {
		return s.listWorkspaces(w)
	}
	if id, slug := r.Header.Get("X-Workspace-ID"), r.Header.Get("X-Workspace-Slug"); (id != "" && id != s.wsID) || (id == "" && slug != "" && slug != s.wsSlug) {
		if !strings.HasPrefix(r.URL.Path, "/api/me") && r.URL.Path != "/api/workspaces" {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "workspace not found"})
			return http.StatusNotFound
		}
	}
	r.Header.Set("X-Workspace-ID", s.wsID) // slug clients: the replay keys on the id
	resp, err := s.rp.RoundTrip(r)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return http.StatusBadGateway
	}
	defer resp.Body.Close()
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return resp.StatusCode
}

// fanout copies the replay's mutation events to every connected socket.
func (s *server) fanout() {
	for ev := range s.rp.Events() {
		s.mu.Lock()
		for ch := range s.clients {
			select {
			case ch <- ev:
			default:
			}
		}
		s.mu.Unlock()
	}
}

func (s *server) ws(w http.ResponseWriter, r *http.Request) {
	name, arg, _ := strings.Cut(s.wsMode, "=")
	if name == "none" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := r.Context()
	actx, cancel := context.WithTimeout(ctx, 10*time.Second)
	_, data, err := conn.Read(actx)
	cancel()
	if err != nil {
		return
	}
	var auth struct {
		Payload struct{ Token string } `json:"payload"`
	}
	_ = json.Unmarshal(data, &auth)
	if name == "reject" || api.TokenKind(auth.Payload.Token) == "mat" || !s.accepts(auth.Payload.Token) {
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"error":"invalid token"}`))
		log.Printf("ws: rejected")
		return
	}
	if id, slug := r.URL.Query().Get("workspace_id"), r.URL.Query().Get("workspace_slug"); (id != "" && id != s.wsID) || (id == "" && slug != s.wsSlug) {
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"error":"not a member of this workspace"}`))
		log.Printf("ws: wrong workspace")
		return
	}
	_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"auth_ack"}`))
	log.Printf("ws: connected")
	ch := make(chan api.Event, 256)
	s.mu.Lock()
	s.clients[ch] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		s.mu.Unlock()
	}()
	var drop <-chan time.Time
	if name == "drop" {
		d, _ := time.ParseDuration(arg)
		drop = time.After(d)
	}
	rctx := conn.CloseRead(ctx) // answers pings; app-level {"type":"ping"} frames are ignored
	for {
		select {
		case <-rctx.Done():
			return
		case <-drop:
			log.Printf("ws: dropping connection")
			return
		case ev := <-ch:
			b, _ := json.Marshal(ev)
			if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
				return
			}
		}
	}
}
