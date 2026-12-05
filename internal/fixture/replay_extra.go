package fixture

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// extraState holds replay state for projects, preferences, PRs, chat turns and autopilot extras.
type extraState struct {
	projects     []obj
	prefs        map[string]obj // scope_type → preference
	prs          map[string]obj // issue id → {pull_requests, auto_complete}
	pending      map[string]obj // chat session id → pending-task
	reveal       map[string]*revealState
	idem         map[string]obj // Idempotency-Key → autopilot run
	quickActions []obj
}

// revealState streams an in-flight chat turn's transcript: one message every revealEvery.
type revealState struct {
	sessionID string
	msgs      []obj
	shown     int
	started   time.Time
	done      bool
}

const revealEvery = 2 * time.Second

func (r *Replay) initExtra() {
	x := &r.x
	x.prefs, x.prs, x.pending = map[string]obj{}, map[string]obj{}, map[string]obj{}
	x.reveal, x.idem = map[string]*revealState{}, map[string]obj{}
	var pl struct {
		Projects []obj `json:"projects"`
	}
	if !r.decode(Key("/api/projects", url.Values{"include_archived": {"true"}}), &pl) {
		r.decode("api/projects.json", &pl)
	}
	x.projects = pl.Projects
	for _, s := range r.sessions {
		sid := str(s, "id")
		var p obj
		if r.decode("api/chat/sessions/"+sid+"/pending-task.json", &p) {
			x.pending[sid] = p
		}
	}
}

// serveExtra handles the routes added after the first replay cut. Status 0 with a nil error means
// "not mine": fall through to serve.
func (r *Replay) serveExtra(method, path string, q url.Values, body []byte) (int, []byte, error) {
	s := segs(path)
	if len(s) < 2 || s[0] != "api" {
		return 0, nil, nil
	}
	r.tickReveals()
	switch s[1] {
	case "projects":
		return r.serveProjects(method, s[2:], q, body)
	case "issue-view-preferences":
		return r.servePrefs(method, q, body)
	case "agent-run-counts", "agent-activity-30d":
		if _, _, err := r.file(path, nil); err != nil {
			return ok([]any{})
		}
	case "labels":
		if method == http.MethodPost && len(s) == 2 {
			var req struct {
				Name, Color, Description string
			}
			if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Name) == "" {
				return 0, nil, fail(http.StatusBadRequest, "name is required")
			}
			for _, l := range r.labels {
				if strings.EqualFold(str(l, "name"), req.Name) {
					return 0, nil, fail(http.StatusConflict, "label already exists")
				}
			}
			l := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "resource_type": "issue", "name": req.Name,
				"description": req.Description, "color": req.Color, "usage_count": 0, "created_at": r.stamp(), "updated_at": r.stamp()}
			r.labels = append(r.labels, l)
			r.emit("label:created", obj{"label": l})
			return created(l)
		}
	case "quick-actions":
		if len(s) == 2 && method == http.MethodGet {
			return ok(obj{"quick_actions": r.quickActions()})
		}
	case "tasks":
		if len(s) == 4 && s[3] == "messages" && method == http.MethodGet {
			return r.taskMessages(s[2], q)
		}
	case "issues":
		return r.serveIssuesExtra(method, s[2:], q, body)
	case "inbox":
		return r.serveInboxExtra(method, s[2:])
	case "chat":
		if len(s) >= 4 && s[2] == "sessions" {
			return r.serveChatExtra(method, s[3:], body)
		}
	case "autopilots":
		return r.serveAutopilotsExtra(method, s[2:], q, body)
	}
	return 0, nil, nil
}

// ---- projects ----

func (r *Replay) findProject(id string) (int, obj) {
	for i, p := range r.x.projects {
		if str(p, "id") == id {
			return i, p
		}
	}
	return -1, nil
}

type projCount struct{ total, completed, started, cancelled int }

// projectCounts tallies issues per project by status category (one pass for a whole request).
func (r *Replay) projectCounts() map[string]*projCount {
	c := r.queryContext()
	out := map[string]*projCount{}
	for _, is := range r.domainIssues() {
		pid := is.Project()
		if pid == "" {
			continue
		}
		n := out[pid]
		if n == nil {
			n = &projCount{}
			out[pid] = n
		}
		n.total++
		switch c.Category(&is) {
		case "done":
			n.completed++
		case "closed":
			n.cancelled++
		case "started":
			n.started++
		}
	}
	return out
}

// withCounts returns p with issue_count/done_count/progress from the current issue set
// (counts from projectCounts; nil computes them).
func (r *Replay) withCounts(p obj, counts map[string]*projCount) obj {
	if counts == nil {
		counts = r.projectCounts()
	}
	n := counts[str(p, "id")]
	if n == nil {
		n = &projCount{}
	}
	scope := n.total - n.cancelled
	pct := 0
	if scope > 0 {
		pct = n.completed * 100 / scope
	}
	out := obj{}
	for k, v := range p {
		out[k] = v
	}
	out["issue_count"], out["done_count"] = n.total, n.completed+n.cancelled
	out["progress"] = obj{"unit": "issues", "scope": scope, "completed": n.completed, "started": n.started,
		"unstarted": scope - n.completed - n.started, "cancelled": n.cancelled, "percent": pct}
	return out
}

func (r *Replay) serveProjects(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if len(s) == 0 {
		switch method {
		case http.MethodGet:
			term := strings.ToLower(strings.TrimSpace(q.Get("q")))
			counts := r.projectCounts()
			out := []obj{}
			for _, p := range r.x.projects {
				archived := p["archived_at"] != nil
				if (archived && q.Get("include_archived") != "true" && q.Get("archived") != "only") || (!archived && q.Get("archived") == "only") {
					continue
				}
				if term != "" && !strings.Contains(strings.ToLower(str(p, "title")), term) {
					continue
				}
				out = append(out, r.withCounts(p, counts))
			}
			return ok(obj{"projects": out, "total": len(out), "has_more": false})
		case http.MethodPost:
			var m map[string]any
			if json.Unmarshal(body, &m) != nil || strings.TrimSpace(fmt.Sprint(m["title"])) == "" || m["title"] == nil {
				return 0, nil, fail(http.StatusBadRequest, "title is required")
			}
			p := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "description": nil, "icon": nil, "status": "planned",
				"priority": "none", "lead_type": nil, "lead_id": nil, "creator_type": "member", "creator_id": r.meID(),
				"start_date": nil, "due_date": nil, "created_at": r.stamp(), "updated_at": r.stamp(), "last_activity_at": r.stamp(),
				"resource_count": 0, "workflow_id": nil, "visibility": "workspace", "archived_at": nil, "archived_by_type": nil, "archived_by_id": nil}
			for _, k := range []string{"title", "description", "icon", "status", "priority", "lead_type", "lead_id", "start_date", "due_date", "visibility", "workflow_id"} {
				if v, has := m[k]; has && v != nil && v != "" {
					p[k] = v
				}
			}
			r.x.projects = append(r.x.projects, p)
			out := r.withCounts(p, nil)
			r.emit("project:created", obj{"project": out})
			return created(out)
		}
		return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
	}
	if s[0] == "search" && method == http.MethodGet {
		term := strings.ToLower(strings.TrimSpace(q.Get("q")))
		limit := 20
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 {
			limit = n
		}
		counts := r.projectCounts()
		out := []obj{}
		for _, p := range r.x.projects {
			st := str(p, "status")
			if p["archived_at"] != nil && q.Get("include_archived") != "true" {
				continue
			}
			if (st == "completed" || st == "cancelled") && q.Get("include_closed") != "true" {
				continue
			}
			if term == "" || strings.Contains(strings.ToLower(str(p, "title")), term) {
				o := r.withCounts(p, counts)
				o["match_source"] = "title"
				out = append(out, o)
			}
			if len(out) >= limit {
				break
			}
		}
		return ok(obj{"projects": out})
	}
	idx, p := r.findProject(s[0])
	if p == nil {
		return 0, nil, fail(http.StatusNotFound, "project not found")
	}
	id := str(p, "id")
	sub := ""
	if len(s) > 1 {
		sub = s[1]
	}
	switch {
	case sub == "" && method == http.MethodGet:
		return ok(r.withCounts(p, nil))
	case sub == "" && method == http.MethodPut:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid body")
		}
		for _, k := range []string{"title", "description", "icon", "status", "priority", "lead_type", "lead_id", "start_date", "due_date", "visibility"} {
			if raw, has := m[k]; has {
				var v any
				_ = json.Unmarshal(raw, &v)
				if k == "status" && !slices.Contains([]string{"planned", "in_progress", "paused", "completed", "cancelled"}, fmt.Sprint(v)) {
					return 0, nil, fail(http.StatusBadRequest, "invalid status")
				}
				if v == "" && (k == "start_date" || k == "due_date") {
					v = nil
				}
				p[k] = v
			}
		}
		p["updated_at"] = r.stamp()
		out := r.withCounts(p, nil)
		r.emit("project:updated", obj{"project": out})
		return ok(out)
	case sub == "" && method == http.MethodDelete:
		r.x.projects = slices.Delete(r.x.projects, idx, idx+1)
		r.emit("project:deleted", obj{"project_id": id})
		return noContent()
	case (sub == "archive" || sub == "restore") && method == http.MethodPost:
		if sub == "archive" {
			if p["archived_at"] != nil {
				return 0, nil, fail(http.StatusConflict, "project is already archived")
			}
			p["archived_at"], p["archived_by_type"], p["archived_by_id"] = r.stamp(), "member", r.meID()
			for _, a := range r.autopilots { // archiving pauses the project's autopilots
				if str(a, "project_id") == id && str(a, "status") == "active" {
					a["status"], a["pause_reason"] = "paused", "project_archived"
					r.emit("autopilot:updated", obj{"autopilot": a})
				}
			}
		} else {
			p["archived_at"], p["archived_by_type"], p["archived_by_id"] = nil, nil, nil
		}
		p["updated_at"] = r.stamp()
		out := r.withCounts(p, nil)
		r.emit("project:updated", obj{"project": out})
		return ok(out)
	case sub == "progress" && method == http.MethodGet:
		return r.projectProgress(p)
	case (sub == "activity" || sub == "members" || sub == "resources") && method == http.MethodGet:
		st, b, err := r.file("/api/projects/"+id+"/"+sub, nil)
		if err == nil && st == http.StatusOK {
			if sub == "activity" && q.Get("before") != "" {
				return ok(obj{"entries": []any{}, "next_cursor": nil})
			}
			return st, b, nil
		}
		empty := map[string]obj{"activity": {"entries": []any{}, "next_cursor": nil}, "members": {"members": []any{}, "total": 0, "manager_id": nil},
			"resources": {"resources": []any{}, "total": 0}}[sub]
		return ok(empty)
	}
	return 0, nil, nil
}

// projectProgress recomputes the breakdowns from the issue set; history/forecast come from the
// recording when present.
func (r *Replay) projectProgress(p obj) (int, []byte, error) {
	id := str(p, "id")
	c := r.queryContext()
	type acc struct{ scope, completed, started int }
	byA, byL := map[string]*acc{}, map[string]*acc{}
	var orderA, orderL []string
	bump := func(m map[string]*acc, order *[]string, key, cat string) {
		a := m[key]
		if a == nil {
			a = &acc{}
			m[key] = a
			*order = append(*order, key)
		}
		if cat == "closed" {
			return
		}
		a.scope++
		switch cat {
		case "done":
			a.completed++
		case "started":
			a.started++
		}
	}
	for _, is := range r.domainIssues() {
		if is.Project() != id {
			continue
		}
		cat := c.Category(&is)
		t, aid := is.Assignee()
		bump(byA, &orderA, t+"|"+aid, cat)
		ids := is.LabelIDs()
		if len(ids) == 0 {
			ids = []string{""}
		}
		for _, l := range ids {
			bump(byL, &orderL, l, cat)
		}
	}
	nilIf := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	var byAssignee, byLabel []obj
	for _, k := range orderA {
		t, aid, _ := strings.Cut(k, "|")
		a := byA[k]
		byAssignee = append(byAssignee, obj{"assignee_type": nilIf(t), "assignee_id": nilIf(aid), "scope": a.scope, "completed": a.completed, "started": a.started})
	}
	for _, k := range orderL {
		a := byL[k]
		byLabel = append(byLabel, obj{"label_id": nilIf(k), "scope": a.scope, "completed": a.completed, "started": a.started})
	}
	out := obj{"progress": r.withCounts(p, nil)["progress"], "by_assignee": orEmptyObjs(byAssignee), "by_label": orEmptyObjs(byLabel), "history": []any{}, "forecast": nil}
	var rec obj
	if r.decode("api/projects/"+id+"/progress.json", &rec) {
		if h, ok := rec["history"]; ok && h != nil {
			out["history"] = h
		}
		out["forecast"] = rec["forecast"]
	}
	return ok(out)
}

func orEmptyObjs(v []obj) any {
	if v == nil {
		return []any{}
	}
	return v
}

// ---- view preferences ----

func (r *Replay) servePrefs(method string, q url.Values, body []byte) (int, []byte, error) {
	switch method {
	case http.MethodGet:
		scope := q.Get("scope_type")
		if scope == "" {
			return 0, nil, fail(http.StatusBadRequest, "scope_type is required")
		}
		if p, ok2 := r.x.prefs[scope+"|"+q.Get("scope_id")]; ok2 {
			return ok(p)
		}
		if st, b, err := r.file("/api/issue-view-preferences", q); err == nil && st == http.StatusOK {
			return st, b, nil
		}
		return ok(obj{"scope_type": scope, "scope_id": nil, "prefs": obj{}, "updated_at": ""})
	case http.MethodPut:
		var req struct {
			ScopeType string          `json:"scope_type"`
			ScopeID   *string         `json:"scope_id"`
			Prefs     json.RawMessage `json:"prefs"`
		}
		if json.Unmarshal(body, &req) != nil || req.ScopeType == "" {
			return 0, nil, fail(http.StatusBadRequest, "scope_type is required")
		}
		sid := ""
		if req.ScopeID != nil {
			sid = *req.ScopeID
		}
		var prefs any
		_ = json.Unmarshal(req.Prefs, &prefs)
		p := obj{"scope_type": req.ScopeType, "scope_id": req.ScopeID, "prefs": prefs, "updated_at": r.stamp()}
		r.x.prefs[req.ScopeType+"|"+sid] = p
		r.emit("issue_view_preference:changed", obj{"scope_type": req.ScopeType, "scope_id": req.ScopeID})
		return ok(p)
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

// ---- issues ----

var mentionAgentRe = regexp.MustCompile(`mention://agent/([0-9a-fA-F-]{36})`)

func (r *Replay) agentName(id string) string {
	var agents []obj
	r.decode("api/agents.json", &agents)
	for _, a := range agents {
		if str(a, "id") == id {
			return str(a, "name")
		}
	}
	return ""
}

func (r *Replay) serveIssuesExtra(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	switch {
	case len(s) == 0 && method == http.MethodPost:
		// Duplicate guard: an open issue with the same title, project and parent.
		var req struct {
			Title          string  `json:"title"`
			ProjectID      *string `json:"project_id"`
			ParentIssueID  *string `json:"parent_issue_id"`
			AllowDuplicate bool    `json:"allow_duplicate"`
		}
		if json.Unmarshal(body, &req) != nil || req.AllowDuplicate {
			return 0, nil, nil
		}
		c := r.queryContext()
		for _, is := range r.domainIssues() {
			cat := c.Category(&is)
			if cat == "done" || cat == "closed" || !strings.EqualFold(strings.TrimSpace(is.Title), strings.TrimSpace(req.Title)) ||
				is.Project() != deref(req.ProjectID) || is.Parent() != deref(req.ParentIssueID) {
				continue
			}
			_, o := r.findIssue(is.ID)
			b, _ := json.Marshal(obj{"code": "active_duplicate_issue", "error": "an open issue with this title already exists: " + is.Identifier, "issue": o})
			return http.StatusConflict, b, nil
		}
		return 0, nil, nil
	case len(s) == 1 && s[0] == "batch-delete" && method == http.MethodPost:
		var req struct {
			IssueIDs []string `json:"issue_ids"`
			DryRun   bool     `json:"dry_run"`
		}
		if json.Unmarshal(body, &req) != nil || len(req.IssueIDs) == 0 {
			return 0, nil, fail(http.StatusBadRequest, "issue_ids is required")
		}
		results := []obj{}
		n := 0
		for _, id := range req.IssueIDs {
			idx, is := r.findIssue(id)
			if is == nil {
				results = append(results, obj{"issue_id": id, "outcome": "skipped", "code": "not_found"})
				continue
			}
			n++
			if req.DryRun {
				results = append(results, obj{"issue_id": str(is, "id"), "identifier": str(is, "identifier"), "outcome": "would_delete"})
				continue
			}
			r.issues = slices.Delete(r.issues, idx, idx+1)
			results = append(results, obj{"issue_id": str(is, "id"), "identifier": str(is, "identifier"), "outcome": "deleted"})
			r.emit("issue:deleted", obj{"issue_id": str(is, "id"), "project_id": is["project_id"]})
		}
		if req.DryRun {
			return ok(obj{"deleted": 0, "results": results, "dry_run": true})
		}
		return ok(obj{"deleted": n, "results": results})
	case len(s) == 1 && s[0] == "preview-trigger" && method == http.MethodPost:
		return r.previewTrigger(body)
	case len(s) == 1 && s[0] == "quick-create" && method == http.MethodPost:
		var req struct {
			AgentID string `json:"agent_id"`
			SquadID string `json:"squad_id"`
			Prompt  string `json:"prompt"`
		}
		if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Prompt) == "" || (req.AgentID == "" && req.SquadID == "") {
			return 0, nil, fail(http.StatusBadRequest, "prompt and agent_id or squad_id are required")
		}
		tid := r.newID()
		r.emit("task:queued", obj{"task_id": tid, "agent_id": req.AgentID, "issue_id": "", "status": "queued"})
		return created(obj{"task_id": tid})
	case len(s) < 2:
		return 0, nil, nil
	}
	_, is := r.findIssue(s[0])
	if is == nil {
		return 0, nil, nil
	}
	id := str(is, "id")
	switch sub := s[1]; {
	case sub == "workflow-handoff" && method == http.MethodGet:
		return r.workflowHandoff(is, q.Get("status"))
	case sub == "quick-actions" && len(s) == 4 && s[3] == "run" && method == http.MethodPost:
		return r.runQuickAction(id, s[2])
	case sub == "duplicates" && method == http.MethodGet:
		var dups []obj
		for _, o := range r.issues {
			if d, _ := o["duplicate_of"].(map[string]any); d != nil && str(d, "id") == id {
				dups = append(dups, o)
			}
		}
		return ok(obj{"duplicate_of": is["duplicate_of"], "duplicates": orEmptyObjs(dups)})
	case sub == "subscribers" && method == http.MethodGet:
		st, b, err := r.file("/api/issues/"+id+"/subscribers", nil)
		var subs []obj
		if err == nil && st == http.StatusOK {
			_ = json.Unmarshal(b, &subs)
		}
		me := r.meID()
		subs = slices.DeleteFunc(subs, func(o obj) bool { return str(o, "user_id") == me && !r.subscribed[id] })
		if r.subscribed[id] && !slices.ContainsFunc(subs, func(o obj) bool { return str(o, "user_id") == me }) {
			subs = append(subs, obj{"issue_id": id, "user_type": "member", "user_id": me, "reason": "manual", "created_at": r.stamp()})
		}
		return ok(orEmptyObjs(subs))
	case sub == "comments" && len(s) == 3 && s[2] == "trigger-preview" && method == http.MethodPost:
		var req struct {
			Content string `json:"content"`
		}
		_ = json.Unmarshal(body, &req)
		agents := []obj{}
		seen := map[string]bool{}
		add := func(aid, source, reason string) {
			if aid == "" || seen[aid] {
				return
			}
			seen[aid] = true
			agents = append(agents, obj{"id": aid, "name": r.agentName(aid), "source": source, "reason": reason})
		}
		if !strings.HasPrefix(strings.TrimSpace(req.Content), "/note") {
			if str(is, "assignee_type") == "agent" {
				add(str(is, "assignee_id"), "assignee", "assigned to this issue")
			}
			for _, m := range mentionAgentRe.FindAllStringSubmatch(req.Content, -1) {
				add(m[1], "mention", "mentioned")
			}
		}
		return ok(obj{"agents": agents})
	case sub == "pull-requests":
		return r.servePRs(method, id, s[2:], body)
	case sub == "pr-auto-complete" && method == http.MethodPut:
		var req struct {
			Disabled *bool `json:"disabled"`
		}
		if json.Unmarshal(body, &req) != nil || req.Disabled == nil {
			return 0, nil, fail(http.StatusBadRequest, "disabled is required")
		}
		prs := r.issuePRs(id)
		ac, _ := prs["auto_complete"].(map[string]any)
		if ac == nil {
			ac = obj{"state": "none", "pull_request_ids": []any{}, "workspace_enabled": true, "target_status": "done"}
		}
		ac["issue_disabled"] = *req.Disabled
		prs["auto_complete"] = ac
		r.emit("pull_request:updated", obj{"issue_id": id})
		return ok(prs)
	}
	return 0, nil, nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func (r *Replay) issuePRs(issueID string) obj {
	if p, ok2 := r.x.prs[issueID]; ok2 {
		return p
	}
	p := obj{}
	if !r.decode("api/issues/"+issueID+"/pull-requests.json", &p) {
		p = obj{"pull_requests": []any{}, "auto_complete": obj{"state": "none", "pull_request_ids": []any{}, "issue_disabled": false, "workspace_enabled": true, "target_status": "done"}}
	}
	if p["pull_requests"] == nil {
		p["pull_requests"] = []any{}
	}
	r.x.prs[issueID] = p
	return p
}

var prURLRe = regexp.MustCompile(`^https?://[^/]+/([^/]+)/([^/]+)/pull/(\d+)`)

func (r *Replay) servePRs(method, issueID string, s []string, body []byte) (int, []byte, error) {
	prs := r.issuePRs(issueID)
	list, _ := prs["pull_requests"].([]any)
	switch {
	case len(s) == 0 && method == http.MethodGet:
		return ok(prs)
	case len(s) == 0 && method == http.MethodPost:
		var req struct {
			URL string `json:"url"`
		}
		_ = json.Unmarshal(body, &req)
		m := prURLRe.FindStringSubmatch(strings.TrimSpace(req.URL))
		if m == nil {
			if req.URL == "" {
				return 0, nil, fail(http.StatusBadRequest, "url is required")
			}
			return 0, nil, fail(http.StatusNotFound, "pull request not found; it appears here once its repository is connected and the PR has been synced")
		}
		n, _ := strconv.Atoi(m[3])
		pr := obj{"id": r.newID(), "provider": "github", "workspace_id": str(r.workspace, "id"), "repo_owner": m[1], "repo_name": m[2],
			"number": n, "title": fmt.Sprintf("%s/%s#%d", m[1], m[2], n), "state": "open", "html_url": m[0], "branch": nil, "author_login": nil,
			"merged_at": nil, "closed_at": nil, "pr_created_at": r.stamp(), "pr_updated_at": r.stamp(), "link_source": "manual",
			"checks_conclusion": "pending", "checks_total": 0, "checks_passed": 0, "checks_failed": 0, "checks_running": 0, "checks_pending": 0,
			"failed_check_names": []any{}, "additions": 0, "deletions": 0, "changed_files": 0, "synthetic": true}
		prs["pull_requests"] = append([]any{pr}, list...)
		r.emit("pull_request:updated", obj{"issue_id": issueID})
		return ok(prs)
	case len(s) == 1 && method == http.MethodDelete:
		before := len(list)
		list = slices.DeleteFunc(list, func(x any) bool { o, _ := x.(map[string]any); return str(o, "id") == s[0] })
		if len(list) == before {
			return 0, nil, fail(http.StatusNotFound, "pull request not found")
		}
		prs["pull_requests"] = list
		r.emit("pull_request:updated", obj{"issue_id": issueID})
		return ok(prs)
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

// workflowHandoff answers GET /api/issues/{id}/workflow-handoff?status= from the recorded
// workflows: a handoff happens when the target step has a handler other than none.
func (r *Replay) workflowHandoff(is obj, to string) (int, []byte, error) {
	if to == "" {
		return 0, nil, fail(http.StatusBadRequest, "status is required")
	}
	var wfs struct {
		Workflows []domain.Workflow `json:"workflows"`
	}
	r.decode("api/issue-workflows.json", &wfs)
	pid := str(is, "project_id")
	var wf *domain.Workflow
	for i := range wfs.Workflows {
		w := &wfs.Workflows[i]
		if slices.Contains(w.ProjectIDs, pid) || (wf == nil && w.IsDefault) {
			wf = w
		}
	}
	out := obj{"handoff": false, "from_status": str(is, "status"), "to_status": to,
		"previous_assignee_type": is["assignee_type"], "previous_assignee_id": is["assignee_id"], "previous_runs": []any{}}
	var snap []obj
	r.decode("api/agent-task-snapshot.json", &snap)
	var runs []any
	for _, t := range snap {
		if str(t, "issue_id") == str(is, "id") && (str(t, "status") == "running" || str(t, "status") == "queued" || str(t, "status") == "dispatched") {
			runs = append(runs, obj{"task_id": t["id"], "agent_id": t["agent_id"], "status": t["status"], "started_at": t["started_at"]})
		}
	}
	if runs != nil {
		out["previous_runs"] = runs
	}
	if wf == nil || pid == "" || to == "backlog" || to == "done" || to == "cancelled" {
		return ok(out)
	}
	out["workflow_name"] = wf.Name
	for _, st := range wf.Steps {
		if st.StatusKey == to && st.Handler.Type != "" && st.Handler.Type != "none" {
			out["handoff"], out["handler_type"] = true, st.Handler.Type
			if st.Handler.ID != "" {
				out["handler_id"] = st.Handler.ID
			}
			out["brief"] = st.Instructions
		}
	}
	return ok(out)
}

// previewTrigger approximates the server's run rules: an agent/squad assignee outside backlog
// and terminal statuses starts a run.
func (r *Replay) previewTrigger(body []byte) (int, []byte, error) {
	var req struct {
		IssueIDs     []string `json:"issue_ids"`
		IsCreate     bool     `json:"is_create"`
		AssigneeType *string  `json:"assignee_type"`
		AssigneeID   *string  `json:"assignee_id"`
		Status       *string  `json:"status"`
	}
	if json.Unmarshal(body, &req) != nil {
		return 0, nil, fail(http.StatusBadRequest, "invalid body")
	}
	runs := func(at, aid, st string) bool {
		return (at == "agent" || at == "squad") && aid != "" && st != "backlog" && st != "done" && st != "cancelled"
	}
	triggers := []obj{}
	pick := func(issueID, at, aid, st string) {
		if runs(at, aid, st) {
			triggers = append(triggers, obj{"issue_id": issueID, "agent_id": aid, "source": "assignment"})
		}
	}
	if req.IsCreate {
		st := "todo"
		if req.Status != nil {
			st = *req.Status
		}
		pick("", deref(req.AssigneeType), deref(req.AssigneeID), st)
	}
	for _, id := range req.IssueIDs {
		_, is := r.findIssue(id)
		if is == nil {
			continue
		}
		at, aid, st := str(is, "assignee_type"), str(is, "assignee_id"), str(is, "status")
		if req.AssigneeType != nil || req.AssigneeID != nil {
			at, aid = deref(req.AssigneeType), deref(req.AssigneeID)
		}
		if req.Status != nil {
			st = *req.Status
		}
		pick(str(is, "id"), at, aid, st)
	}
	return ok(obj{"triggers": triggers, "total_count": len(triggers)})
}

// ---- inbox ----

func (r *Replay) serveInboxExtra(method string, s []string) (int, []byte, error) {
	switch {
	case len(s) == 1 && method == http.MethodDelete:
		n := len(r.inbox)
		r.inbox = slices.DeleteFunc(r.inbox, func(it obj) bool { return str(it, "id") == s[0] })
		if len(r.inbox) == n {
			return 0, nil, fail(http.StatusNotFound, "inbox item not found")
		}
		r.emit("inbox:deleted", obj{"item_id": s[0], "recipient_id": r.meID(), "count": 1})
		return noContent()
	case len(s) == 1 && s[0] == "archive-completed" && method == http.MethodPost:
		n := 0
		for _, it := range r.inbox {
			st := str(it, "issue_status")
			if it["archived"] != true && (st == "done" || st == "cancelled") {
				it["archived"] = true
				n++
			}
		}
		r.emit("inbox:batch-archived", obj{"recipient_id": r.meID(), "count": n, "reason": "completed"})
		return ok(obj{"count": n})
	}
	return 0, nil, nil
}

// ---- chat ----

func (r *Replay) session(sid string) obj {
	for _, s := range r.sessions {
		if str(s, "id") == sid {
			return s
		}
	}
	return nil
}

func (r *Replay) pendingFor(sid string) obj {
	p := r.x.pending[sid]
	if p == nil {
		p = obj{"supports_queue": true, "can_supplement": false}
		r.x.pending[sid] = p
	}
	return p
}

func (r *Replay) serveChatExtra(method string, s []string, body []byte) (int, []byte, error) {
	ses := r.session(s[0])
	if ses == nil {
		return 0, nil, nil
	}
	sid := s[0]
	sub := ""
	if len(s) > 1 {
		sub = s[1]
	}
	switch {
	case sub == "pending-task" && method == http.MethodGet:
		p := r.pendingFor(sid)
		if tid := str(p, "task_id"); tid != "" {
			r.startReveal(tid, sid)
		}
		return ok(p)
	case sub == "" && method == http.MethodPatch:
		var m map[string]json.RawMessage
		if json.Unmarshal(body, &m) != nil || len(m) == 0 {
			return 0, nil, fail(http.StatusBadRequest, "title or project_id is required")
		}
		if raw, has := m["title"]; has {
			var t string
			if json.Unmarshal(raw, &t) != nil || len([]rune(t)) > 200 {
				return 0, nil, fail(http.StatusBadRequest, "invalid title")
			}
			ses["title"] = t
		}
		if raw, has := m["project_id"]; has {
			var v any
			_ = json.Unmarshal(raw, &v)
			ses["project_id"] = v
		}
		ses["updated_at"] = r.stamp()
		r.emit("chat:session_updated", obj{"chat_session_id": sid, "title": ses["title"], "updated_at": ses["updated_at"], "project_id": ses["project_id"]})
		return ok(ses)
	case sub == "" && method == http.MethodDelete:
		r.sessions = slices.DeleteFunc(r.sessions, func(x obj) bool { return str(x, "id") == sid })
		delete(r.messages, sid)
		delete(r.x.pending, sid)
		r.emit("chat:session_deleted", obj{"chat_session_id": sid})
		return noContent()
	case sub == "messages" && len(s) == 2 && method == http.MethodPost:
		p := r.pendingFor(sid)
		tid := str(p, "task_id")
		if tid == "" {
			return 0, nil, nil // idle: the plain replay answers with a canned reply
		}
		var req struct {
			Content string `json:"content"`
			Steer   bool   `json:"steer"`
		}
		if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Content) == "" {
			return 0, nil, fail(http.StatusBadRequest, "content is required")
		}
		msg := obj{"id": r.newID(), "chat_session_id": sid, "role": "user", "content": req.Content, "task_id": nil, "created_at": r.stamp(),
			"failure_reason": nil, "elapsed_ms": nil, "message_kind": "message", "quick_actions": []any{}}
		r.messages[sid] = append(r.messages[sid], msg)
		r.emit("chat:message", obj{"chat_session_id": sid, "message_id": msg["id"], "role": "user", "content": req.Content, "created_at": msg["created_at"]})
		res := obj{"message_id": msg["id"], "supports_queue": true, "queued": false, "message_created_at": msg["created_at"], "created_at": msg["created_at"]}
		if req.Steer && p["can_supplement"] == true {
			res["task_id"], res["steered"] = tid, true
			return created(res)
		}
		qid := r.newID()
		msg["task_id"] = qid
		queued, _ := p["queued_tasks"].([]any)
		p["queued_tasks"] = append(queued, obj{"task_id": qid, "status": "queued", "created_at": r.stamp(), "message_id": msg["id"], "content": req.Content})
		res["task_id"], res["queued"] = qid, true
		r.emit("task:queued", obj{"task_id": qid, "status": "queued", "chat_session_id": sid, "issue_id": ""})
		return created(res)
	}
	return 0, nil, nil
}

// taskMessages serves a transcript; in-flight chat turns reveal progressively.
func (r *Replay) taskMessages(tid string, q url.Values) (int, []byte, error) {
	var msgs []obj
	if rv := r.x.reveal[tid]; rv != nil {
		msgs = rv.msgs[:rv.shown]
	} else {
		for sid, p := range r.x.pending {
			if str(p, "task_id") == tid {
				rv := r.startReveal(tid, sid)
				msgs = rv.msgs[:rv.shown]
			}
		}
		if msgs == nil {
			st, b, err := r.file("/api/tasks/"+tid+"/messages", nil)
			if err != nil || st != http.StatusOK {
				return st, b, err
			}
			_ = json.Unmarshal(b, &msgs)
		}
	}
	since, _ := strconv.Atoi(q.Get("since"))
	out := []obj{}
	for _, m := range msgs {
		if int(num(m["seq"])) > since {
			out = append(out, m)
		}
	}
	return ok(out)
}

func (r *Replay) startReveal(tid, sid string) *revealState {
	if rv := r.x.reveal[tid]; rv != nil {
		return rv
	}
	var msgs []obj
	r.decode("api/tasks/"+tid+"/messages.json", &msgs)
	rv := &revealState{sessionID: sid, msgs: msgs, started: time.Now()}
	if len(msgs) > 0 {
		rv.shown = 1
	}
	r.x.reveal[tid] = rv
	go func() {
		t := time.NewTicker(revealEvery / 2)
		defer t.Stop()
		for range t.C {
			r.mu.Lock()
			r.tickReveals()
			done := rv.done
			r.mu.Unlock()
			if done {
				return
			}
		}
	}()
	return rv
}

// tickReveals advances every streaming turn to its time-based position (called under mu).
func (r *Replay) tickReveals() {
	for tid, rv := range r.x.reveal {
		if rv.done {
			continue
		}
		want := 1 + int(time.Since(rv.started)/revealEvery)
		for rv.shown < len(rv.msgs) && rv.shown < want {
			m := rv.msgs[rv.shown]
			rv.shown++
			r.emit("task:message", m)
		}
		if rv.shown >= len(rv.msgs) && want > len(rv.msgs) {
			rv.done = true
			r.finishTurn(tid, rv)
		}
	}
}

// finishTurn appends the assistant reply for a streamed chat turn and starts the next queued one.
func (r *Replay) finishTurn(tid string, rv *revealState) {
	sid := rv.sessionID
	reply := "Done."
	for i := len(rv.msgs) - 1; i >= 0; i-- {
		if str(rv.msgs[i], "type") == "text" {
			reply = str(rv.msgs[i], "content")
			break
		}
	}
	elapsed := time.Since(rv.started).Milliseconds()
	asst := obj{"id": r.newID(), "chat_session_id": sid, "role": "assistant", "content": reply, "task_id": tid, "created_at": r.stamp(),
		"failure_reason": nil, "elapsed_ms": elapsed, "message_kind": "message", "quick_actions": []any{}, "synthetic": true}
	r.messages[sid] = append(r.messages[sid], asst)
	if ses := r.session(sid); ses != nil {
		ses["last_message"] = obj{"content": reply, "role": "assistant", "created_at": r.stamp(), "failure_reason": nil, "message_kind": "message"}
		ses["updated_at"], ses["has_unread"] = r.stamp(), true
	}
	r.markTask(tid, "completed")
	r.emit("task:completed", obj{"task_id": tid, "status": "completed", "chat_session_id": sid, "issue_id": ""})
	r.emit("chat:done", obj{"chat_session_id": sid, "task_id": tid, "message_id": asst["id"], "content": reply, "elapsed_ms": elapsed, "created_at": asst["created_at"], "message_kind": "message"})
	p := r.pendingFor(sid)
	delete(p, "task_id")
	delete(p, "status")
	delete(p, "created_at")
	queued, _ := p["queued_tasks"].([]any)
	delete(p, "queued_tasks")
	for _, q := range queued { // queued turns get canned replies in order
		qo, _ := q.(map[string]any)
		ans := obj{"id": r.newID(), "chat_session_id": sid, "role": "assistant", "task_id": qo["task_id"], "created_at": r.stamp(),
			"content": "Fixture replay: queued message handled after the previous turn (canned reply).", "failure_reason": nil,
			"elapsed_ms": 0, "message_kind": "message", "quick_actions": []any{}, "synthetic": true}
		r.messages[sid] = append(r.messages[sid], ans)
		r.emit("chat:done", obj{"chat_session_id": sid, "task_id": qo["task_id"], "message_id": ans["id"], "content": ans["content"], "created_at": ans["created_at"], "message_kind": "message"})
	}
}

// markTask updates a task row's status in the snapshot file data served to readers.
func (r *Replay) markTask(tid, status string) {
	var snap []obj
	if !r.decode("api/agent-task-snapshot.json", &snap) {
		return
	}
	for _, t := range snap {
		if str(t, "id") == tid {
			t["status"], t["completed_at"] = status, r.stamp()
		}
	}
	b, _ := json.Marshal(snap)
	r.files["api/agent-task-snapshot.json"] = b
}

// ---- autopilots ----

func (r *Replay) findAutopilot(id string) obj {
	for _, a := range r.autopilots {
		if str(a, "id") == id {
			return a
		}
	}
	return nil
}

func (r *Replay) apTriggers(id string) []any {
	d := r.apDetail[id]
	if d == nil {
		d = obj{"triggers": []any{}, "collaborators": []any{}}
		r.apDetail[id] = d
	}
	ts, _ := d["triggers"].([]any)
	return ts
}

func (r *Replay) setTriggers(id string, ts []any) {
	r.apTriggers(id)
	r.apDetail[id]["triggers"] = ts
	a := r.findAutopilot(id)
	if a == nil {
		return
	}
	kinds := []any{}
	var next any
	for _, t := range ts {
		to, _ := t.(map[string]any)
		if to["enabled"] == true {
			if !slices.Contains(kinds, any(str(to, "kind"))) {
				kinds = append(kinds, str(to, "kind"))
			}
			if n := str(to, "next_run_at"); n != "" && (next == nil || n < next.(string)) {
				next = n
			}
		}
	}
	a["trigger_kinds"], a["next_run_at"] = kinds, next
}

func (r *Replay) nextRun(cron, tz string) (any, error) {
	spec, err := parseCron(cron, tz)
	if err != nil {
		return nil, err
	}
	if n := spec.next(r.now(), 1); len(n) > 0 {
		return n[0].Format(time.RFC3339), nil
	}
	return nil, nil
}

func cronErr(err error) error {
	if errors.Is(err, errInvalidTZ) {
		return failCode(http.StatusBadRequest, "invalid_timezone", "%v", err)
	}
	return failCode(http.StatusBadRequest, "invalid_cron", "%v", err)
}

func (r *Replay) serveAutopilotsExtra(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if len(s) == 0 && method == http.MethodPost {
		var req struct {
			Title              string  `json:"title"`
			Description        *string `json:"description"`
			ProjectID          *string `json:"project_id"`
			AssigneeType       *string `json:"assignee_type"`
			AssigneeID         string  `json:"assignee_id"`
			ExecutionMode      string  `json:"execution_mode"`
			IssueTitleTemplate *string `json:"issue_title_template"`
		}
		if json.Unmarshal(body, &req) != nil || strings.TrimSpace(req.Title) == "" || req.AssigneeID == "" {
			return 0, nil, fail(http.StatusBadRequest, "title and assignee_id are required")
		}
		at := "agent"
		if req.AssigneeType != nil && *req.AssigneeType != "" {
			at = *req.AssigneeType
		}
		mode := req.ExecutionMode
		if mode == "" {
			mode = "create_issue"
		}
		if mode != "create_issue" && mode != "run_only" {
			return 0, nil, fail(http.StatusBadRequest, "invalid execution_mode")
		}
		a := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "title": req.Title, "description": req.Description,
			"project_id": req.ProjectID, "assignee_type": at, "assignee_id": req.AssigneeID, "status": "active", "pause_reason": nil,
			"execution_mode": mode, "issue_title_template": req.IssueTitleTemplate, "created_by_type": "member", "created_by_id": r.meID(),
			"last_run_at": nil, "created_at": r.stamp(), "updated_at": r.stamp(), "trigger_kinds": []any{}, "subscribers": []any{}, "can_write": true}
		r.autopilots = append(r.autopilots, a)
		r.apDetail[str(a, "id")] = obj{"triggers": []any{}, "collaborators": []any{}}
		r.apRuns[str(a, "id")] = []obj{}
		r.emit("autopilot:created", obj{"autopilot": a})
		return created(a)
	}
	if len(s) == 1 && s[0] == "cron-preview" && method == http.MethodGet {
		expr := q.Get("expr")
		if expr == "" {
			return 0, nil, failCode(http.StatusBadRequest, "invalid_cron", "expr is required")
		}
		spec, err := parseCron(expr, q.Get("tz"))
		if err != nil {
			return 0, nil, cronErr(err)
		}
		runs := []string{}
		for _, t := range spec.next(r.now(), 3) {
			runs = append(runs, t.Format(time.RFC3339))
		}
		return ok(obj{"next_runs": runs})
	}
	if len(s) == 0 {
		return 0, nil, nil
	}
	a := r.findAutopilot(s[0])
	if a == nil {
		return 0, nil, nil
	}
	id := str(a, "id")
	switch {
	case len(s) == 1 && method == http.MethodDelete:
		r.autopilots = slices.DeleteFunc(r.autopilots, func(o obj) bool { return str(o, "id") == id })
		delete(r.apDetail, id)
		delete(r.apRuns, id)
		r.emit("autopilot:deleted", obj{"autopilot_id": id})
		return noContent()
	case len(s) == 2 && s[1] == "trigger" && method == http.MethodPost:
		key := r.hdr.Get("Idempotency-Key")
		if run, seen := r.x.idem[id+"|"+key]; key != "" && seen {
			return ok(run)
		}
		st, b, err := r.serveAutopilots(method, s, q, body)
		if err == nil && st == http.StatusOK && key != "" {
			var run obj
			_ = json.Unmarshal(b, &run)
			r.x.idem[id+"|"+key] = run
		}
		return st, b, err
	case len(s) == 2 && s[1] == "triggers" && method == http.MethodPost:
		var req struct {
			Kind           string          `json:"kind"`
			CronExpression *string         `json:"cron_expression"`
			Timezone       *string         `json:"timezone"`
			Label          *string         `json:"label"`
			Provider       *string         `json:"provider"`
			EventFilters   json.RawMessage `json:"event_filters"`
		}
		if json.Unmarshal(body, &req) != nil || !slices.Contains([]string{"schedule", "webhook", "api"}, req.Kind) {
			return 0, nil, fail(http.StatusBadRequest, "kind must be schedule, webhook or api")
		}
		t := obj{"id": r.newID(), "autopilot_id": id, "kind": req.Kind, "enabled": true, "cron_expression": nil, "timezone": nil,
			"next_run_at": nil, "webhook_token": nil, "webhook_path": nil, "webhook_url": nil, "provider": nil, "has_signing_secret": false,
			"signing_secret_hint": nil, "label": req.Label, "last_fired_at": nil, "created_at": r.stamp(), "updated_at": r.stamp()}
		switch req.Kind {
		case "schedule":
			if req.CronExpression == nil || *req.CronExpression == "" {
				return 0, nil, failCode(http.StatusBadRequest, "invalid_cron", "cron_expression is required")
			}
			next, err := r.nextRun(*req.CronExpression, deref(req.Timezone))
			if err != nil {
				return 0, nil, cronErr(err)
			}
			t["cron_expression"], t["timezone"], t["next_run_at"] = *req.CronExpression, req.Timezone, next
		case "webhook":
			r.setWebhookToken(t)
			prov := "generic"
			if req.Provider != nil && *req.Provider != "" {
				prov = *req.Provider
			}
			t["provider"] = prov
			if len(req.EventFilters) > 0 && string(req.EventFilters) != "null" {
				var ef any
				_ = json.Unmarshal(req.EventFilters, &ef)
				t["event_filters"] = ef
			}
		}
		r.setTriggers(id, append(r.apTriggers(id), t))
		r.emit("autopilot:updated", obj{"autopilot_id": id, "trigger": t})
		return created(t)
	case len(s) >= 3 && s[1] == "triggers":
		ts := r.apTriggers(id)
		var t obj
		idx := -1
		for i, x := range ts {
			if xo, _ := x.(map[string]any); str(xo, "id") == s[2] {
				t, idx = xo, i
			}
		}
		if t == nil {
			return 0, nil, fail(http.StatusNotFound, "trigger not found")
		}
		switch {
		case len(s) == 3 && method == http.MethodDelete:
			r.setTriggers(id, slices.Delete(ts, idx, idx+1))
			r.emit("autopilot:updated", obj{"autopilot_id": id})
			return noContent()
		case len(s) == 3 && method == http.MethodPatch:
			var m map[string]json.RawMessage
			if err := json.Unmarshal(body, &m); err != nil {
				return 0, nil, fail(http.StatusBadRequest, "invalid body")
			}
			for _, k := range []string{"enabled", "cron_expression", "timezone", "label", "event_filters"} {
				if raw, has := m[k]; has {
					var v any
					_ = json.Unmarshal(raw, &v)
					if k == "event_filters" && v == nil {
						continue
					}
					t[k] = v
				}
			}
			if str(t, "kind") == "schedule" {
				next, err := r.nextRun(str(t, "cron_expression"), str(t, "timezone"))
				if err != nil {
					return 0, nil, cronErr(err)
				}
				t["next_run_at"] = next
			}
			t["updated_at"] = r.stamp()
			r.setTriggers(id, ts)
			r.emit("autopilot:updated", obj{"autopilot_id": id, "trigger": t})
			return ok(t)
		case len(s) == 4 && s[3] == "rotate-webhook-token" && method == http.MethodPost:
			if str(t, "kind") != "webhook" {
				return 0, nil, fail(http.StatusBadRequest, "only webhook triggers have a token")
			}
			r.setWebhookToken(t)
			t["updated_at"] = r.stamp()
			r.emit("autopilot:updated", obj{"autopilot_id": id, "trigger": t})
			return ok(t)
		}
	}
	return 0, nil, nil
}

func (r *Replay) setWebhookToken(t obj) {
	r.seq++
	tok := fmt.Sprintf("whk_fixture%08d", r.seq)
	t["webhook_token"], t["webhook_path"] = tok, "/api/webhooks/autopilots/"+tok
	t["webhook_url"] = "https://fixture.invalid/api/webhooks/autopilots/" + tok
}

// ---- quick actions ----

func (r *Replay) quickActions() []obj {
	if r.x.quickActions == nil {
		var l struct {
			QuickActions []obj `json:"quick_actions"`
		}
		r.decode("api/quick-actions.json", &l)
		r.x.quickActions = l.QuickActions
		if r.x.quickActions == nil {
			r.x.quickActions = []obj{}
		}
	}
	return r.x.quickActions
}

// runQuickAction posts the mention comment the server builds (buildQuickActionBody).
func (r *Replay) runQuickAction(issueID, qaID string) (int, []byte, error) {
	var qa obj
	for _, q := range r.quickActions() {
		if str(q, "id") == qaID {
			qa = q
		}
	}
	if qa == nil {
		return 0, nil, fail(http.StatusNotFound, "quick action not found")
	}
	if str(qa, "status") != "active" {
		return 0, nil, fail(http.StatusBadRequest, "quick action is archived")
	}
	content := str(qa, "prompt")
	if at := str(qa, "assignee_type"); at != "" {
		name := str(qa, "target_name")
		if name == "" {
			name = r.agentName(str(qa, "assignee_id"))
		}
		content = fmt.Sprintf("[@%s](mention://%s/%s)\n\n%s", name, at, str(qa, "assignee_id"), content)
	}
	body, _ := json.Marshal(obj{"content": content})
	st, b, err := r.createComment(issueID, body)
	if err != nil {
		return st, b, err
	}
	cs := r.comments[issueID]
	if len(cs) > 0 {
		cs[len(cs)-1]["quick_action_id"] = qaID
		b, _ = json.Marshal(cs[len(cs)-1])
	}
	qa["use_count"] = num(qa["use_count"]) + 1
	qa["last_used_at"] = r.stamp()
	return st, b, nil
}
