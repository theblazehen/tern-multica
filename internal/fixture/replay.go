package fixture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// obj is a raw JSON object: replay keeps resources as generic objects so fields it does not
// model survive untouched.
type obj = map[string]any

// Replay serves a fixture directory as an http.RoundTripper. GETs of mutable resources are
// answered from in-memory state; writes mutate that state and emit realtime events on Events().
type Replay struct {
	mu    sync.Mutex
	dir   string
	meta  Meta
	files map[string][]byte
	now   func() time.Time
	seq   int

	me         obj
	workspace  obj
	issues     []obj // in recorded order
	comments   map[string][]obj
	timeline   map[string][]obj
	labels     []obj
	inbox      []obj
	views      []obj
	pins       []obj
	sessions   []obj
	messages   map[string][]obj
	autopilots []obj
	apDetail   map[string]obj
	apRuns     map[string][]obj
	unread     map[string]bool
	subscribed map[string]bool

	events chan api.Event
	hdr    http.Header // headers of the request being served (under mu)
	x      extraState

	// domainIssues cache: rev bumps after every write request and on every emitted event (all
	// state changes); decoding 5k raw issues per listed page made a big fixture load quadratic.
	rev, domRev int
	dom         []domain.Issue
}

// Load opens a fixture directory.
func Load(dir string) (*Replay, error) {
	files, err := loadDir(dir)
	if err != nil {
		return nil, err
	}
	meta, err := ReadMeta(dir)
	if err != nil {
		return nil, fmt.Errorf("fixture meta: %w", err)
	}
	r := &Replay{dir: dir, meta: meta, files: files, comments: map[string][]obj{}, timeline: map[string][]obj{},
		messages: map[string][]obj{}, apDetail: map[string]obj{}, apRuns: map[string][]obj{},
		unread: map[string]bool{}, subscribed: map[string]bool{}, events: make(chan api.Event, 4096)}
	r.now = time.Now
	if !meta.Now.IsZero() {
		start, frozen := time.Now(), meta.Now
		r.now = func() time.Time { return frozen.Add(time.Since(start)) }
	}
	if err := r.index(); err != nil {
		return nil, err
	}
	r.initExtra()
	return r, nil
}

// Meta returns the fixture's meta.json (Synthetic/Banner for the UI).
func (r *Replay) Meta() Meta { return r.meta }

// Events implements api.EventSource: events matching applied mutations.
func (r *Replay) Events() <-chan api.Event { return r.events }

// Now is the replay clock.
func (r *Replay) Now() time.Time { return r.now() }

func (r *Replay) decode(key string, out any) bool {
	b, ok := r.files[key]
	if !ok {
		return false
	}
	return json.Unmarshal(b, out) == nil
}

func (r *Replay) index() error {
	r.decode("api/me.json", &r.me)
	for k := range r.files {
		if strings.HasPrefix(k, "api/workspaces/") && strings.Count(k, "/") == 2 && !strings.Contains(k, "@") {
			r.decode(k, &r.workspace)
		}
	}
	// Issues: every recorded page, then richer detail files override.
	seen := map[string]int{}
	keys := make([]string, 0)
	for k := range r.files {
		if k == "api/issues.json" || strings.HasPrefix(k, "api/issues@") {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b string) int { return pageOffset(a) - pageOffset(b) })
	for _, k := range keys {
		var page struct {
			Issues []obj `json:"issues"`
		}
		if !r.decode(k, &page) {
			return fmt.Errorf("fixture %s: bad issue page", k)
		}
		for _, is := range page.Issues {
			id, _ := is["id"].(string)
			if _, dup := seen[id]; dup || id == "" {
				continue
			}
			seen[id] = len(r.issues)
			r.issues = append(r.issues, is)
		}
	}
	for k, b := range r.files {
		rest, ok := strings.CutPrefix(k, "api/issues/")
		if !ok {
			continue
		}
		id, sub, _ := strings.Cut(strings.TrimSuffix(rest, ".json"), "/")
		switch sub {
		case "":
			var is obj
			if json.Unmarshal(b, &is) == nil {
				if i, ok := seen[id]; ok {
					r.issues[i] = is
				} else if is["id"] != nil {
					seen[id] = len(r.issues)
					r.issues = append(r.issues, is)
				}
			}
		case "comments":
			var cs []obj
			if json.Unmarshal(b, &cs) == nil {
				r.comments[id] = cs
			}
		case "timeline":
			var ts []obj
			if json.Unmarshal(b, &ts) == nil {
				r.timeline[id] = ts
			}
		}
	}
	var labels struct {
		Labels []obj `json:"labels"`
	}
	r.decode(Key("/api/labels", url.Values{"resource_type": {"issue"}}), &labels)
	r.labels = labels.Labels
	r.decode("api/inbox.json", &r.inbox)
	r.decode(Key("/api/issue-views", url.Values{"scope_type": {"all"}}), &r.views)
	r.decode(Key("/api/pins", url.Values{"include": {"view"}}), &r.pins)
	r.decode(Key("/api/chat/sessions", url.Values{"status": {"all"}}), &r.sessions)
	for _, s := range r.sessions {
		id, _ := s["id"].(string)
		var ms []obj
		r.decode("api/chat/sessions/"+id+"/messages.json", &ms)
		r.messages[id] = ms
	}
	var aps struct {
		Autopilots []obj `json:"autopilots"`
	}
	r.decode("api/autopilots.json", &aps)
	r.autopilots = aps.Autopilots
	for _, a := range r.autopilots {
		id, _ := a["id"].(string)
		var d obj
		if r.decode("api/autopilots/"+id+".json", &d) {
			r.apDetail[id] = d
		}
		var runs struct {
			Runs []obj `json:"runs"`
		}
		r.decode("api/autopilots/"+id+"/runs.json", &runs)
		r.apRuns[id] = runs.Runs
	}
	var ids struct {
		IssueIDs []string `json:"issue_ids"`
	}
	if r.decode("api/issues/subscribed.json", &ids) {
		for _, id := range ids.IssueIDs {
			r.subscribed[id] = true
		}
	}
	var unread struct {
		Items []struct {
			IssueID string `json:"issue_id"`
		} `json:"items"`
	}
	if r.decode("api/issues/unread.json", &unread) {
		for _, it := range unread.Items {
			r.unread[it.IssueID] = true
		}
	}
	return nil
}

func pageOffset(key string) int {
	_, q, _ := strings.Cut(strings.TrimSuffix(key, ".json"), "@")
	v, _ := url.ParseQuery(q)
	n, _ := strconv.Atoi(v.Get("offset"))
	return n
}

// ---- http.RoundTripper ----

type httpErr struct {
	status int
	msg    string
	code   string
}

func (e *httpErr) Error() string { return e.msg }

func fail(status int, format string, args ...any) error {
	return &httpErr{status: status, msg: fmt.Sprintf(format, args...)}
}

// failCode is fail with a machine-readable code (e.g. invalid_cron).
func failCode(status int, code, format string, args ...any) error {
	return &httpErr{status: status, msg: fmt.Sprintf(format, args...), code: code}
}

// RoundTrip implements http.RoundTripper.
func (r *Replay) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		b, err := io.ReadAll(req.Body)
		req.Body.Close()
		if err != nil {
			return nil, err
		}
		body = b
	}
	r.mu.Lock()
	r.hdr = req.Header
	status, out, err := r.serveExtra(req.Method, req.URL.Path, req.URL.Query(), body)
	if status == 0 && err == nil {
		status, out, err = r.serve(req.Method, req.URL.Path, req.URL.Query(), body)
	}
	if req.Method != http.MethodGet {
		r.rev++
	}
	r.mu.Unlock()
	if err != nil {
		if he, ok := err.(*httpErr); ok {
			status = he.status
			m := map[string]string{"error": he.msg}
			if he.code != "" {
				m["code"] = he.code
			}
			out, _ = json.Marshal(m)
		} else {
			status = http.StatusBadRequest
			out, _ = json.Marshal(map[string]string{"error": err.Error()})
		}
	}
	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(out)),
		ContentLength: int64(len(out)), Request: req, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
	}, nil
}

func ok(v any) (int, []byte, error) {
	b, err := json.Marshal(v)
	return http.StatusOK, b, err
}

func created(v any) (int, []byte, error) {
	b, err := json.Marshal(v)
	return http.StatusCreated, b, err
}

func noContent() (int, []byte, error) { return http.StatusNoContent, nil, nil }

// file serves a recorded response: exact key, then the path without query; recorded error
// envelopes replay their status.
func (r *Replay) file(path string, q url.Values) (int, []byte, error) {
	for _, k := range []string{Key(path, q), Key(path, nil)} {
		if b, okk := r.files[k]; okk {
			return http.StatusOK, b, nil
		}
		if b, okk := r.files[errorKey(k)]; okk {
			var env errorEnvelope
			if json.Unmarshal(b, &env) == nil {
				return env.Status, env.Body, nil
			}
		}
	}
	return 0, nil, fail(http.StatusNotFound, "fixture: %s not recorded", path)
}

func segs(path string) []string { return strings.Split(strings.Trim(path, "/"), "/") }

func (r *Replay) serve(method, path string, q url.Values, body []byte) (int, []byte, error) {
	s := segs(path)
	if len(s) < 2 || s[0] != "api" {
		return 0, nil, fail(http.StatusNotFound, "fixture: unknown path %s", path)
	}
	switch s[1] {
	case "issues":
		return r.serveIssues(method, s[2:], q, body)
	case "comments":
		return r.serveComments(method, s[2:], body)
	case "inbox":
		return r.serveInbox(method, s[2:], q, body)
	case "issue-views":
		return r.serveViews(method, s[2:], q, body)
	case "pins":
		return r.servePins(method, s[2:], body)
	case "chat":
		if len(s) >= 3 && s[2] == "sessions" {
			return r.serveChat(method, s[3:], q, body)
		}
	case "autopilots":
		return r.serveAutopilots(method, s[2:], q, body)
	case "labels":
		if method == http.MethodGet && len(s) == 2 {
			return ok(obj{"labels": r.labels, "total": len(r.labels)})
		}
	case "issue-statuses", "issue-workflows", "properties", "projects", "agents", "squads", "runtimes", "me", "workspaces", "tasks", "agent-task-snapshot", "working-agents", "attachments":
	}
	if method != http.MethodGet {
		return 0, nil, fail(http.StatusMethodNotAllowed, "fixture: %s %s is not supported in replay", method, path)
	}
	return r.file(path, q)
}

// ---- helpers over raw objects ----

// num reads a JSON number whether it came from decoding (float64) or was set in Go (int).
func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return 0
}

func str(o obj, k string) string {
	s, _ := o[k].(string)
	return s
}

func (r *Replay) stamp() string { return r.now().UTC().Format(time.RFC3339Nano) }

func (r *Replay) meID() string { return str(r.me, "id") }

// newID returns a deterministic-looking unique id for created rows.
func (r *Replay) newID() string {
	r.seq++
	return fmt.Sprintf("f1170000-0000-4000-8000-%012d", r.seq)
}

func (r *Replay) emit(typ string, payload any) {
	ev := api.NewEvent(typ, payload)
	r.rev++
	ev.ActorID = r.meID()
	select {
	case r.events <- ev:
	default:
	}
}

func toObj(v any) obj {
	b, _ := json.Marshal(v)
	var o obj
	_ = json.Unmarshal(b, &o)
	return o
}

func decodeInto(o obj, v any) error {
	b, err := json.Marshal(o)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func (r *Replay) findIssue(idOrIdent string) (int, obj) {
	for i, is := range r.issues {
		if str(is, "id") == idOrIdent || strings.EqualFold(str(is, "identifier"), idOrIdent) {
			return i, is
		}
	}
	return -1, nil
}

// domainIssues decodes the current issue set (cached until the next state change; read-only).
func (r *Replay) domainIssues() []domain.Issue {
	if r.dom != nil && r.domRev == r.rev {
		return r.dom
	}
	out := make([]domain.Issue, 0, len(r.issues))
	for _, o := range r.issues {
		var is domain.Issue
		if decodeInto(o, &is) == nil {
			out = append(out, is)
		}
	}
	r.dom, r.domRev = out, r.rev
	return out
}

// queryContext builds the engine context from the recorded catalogs and current state.
func (r *Replay) queryContext() *query.Context {
	var cat query.Catalog
	cat.Me = r.meID()
	cat.Now = r.now()
	var st domain.IssueStatusList
	r.decode("api/issue-statuses.json", &st)
	cat.Statuses = st.Statuses
	var pl domain.ProjectList
	r.decode("api/projects.json", &pl)
	cat.Projects = pl.Projects
	for _, l := range r.labels {
		var dl domain.Label
		if decodeInto(l, &dl) == nil {
			cat.Labels = append(cat.Labels, dl)
		}
	}
	var props struct {
		Properties []domain.PropertyDef `json:"properties"`
	}
	r.decode("api/properties.json", &props)
	cat.Properties = props.Properties
	r.decode("api/agents.json", &cat.Agents)
	r.decode("api/squads.json", &cat.Squads)
	if id := str(r.workspace, "id"); id != "" {
		r.decode("api/workspaces/"+id+"/members.json", &cat.Members)
	}
	r.decode("api/agent-task-snapshot.json", &cat.Tasks)
	for id := range r.unread {
		cat.Unread = append(cat.Unread, id)
	}
	for id := range r.subscribed {
		cat.Subscribed = append(cat.Subscribed, id)
	}
	return query.NewContext(cat)
}
