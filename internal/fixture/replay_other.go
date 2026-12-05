package fixture

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

// ---- comments ----

func (r *Replay) createComment(issueID string, body []byte) (int, []byte, error) {
	var req struct {
		Content  string  `json:"content"`
		Type     string  `json:"type"`
		ParentID *string `json:"parent_id"`
	}
	if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Content) == "" {
		return 0, nil, fail(http.StatusBadRequest, "content is required")
	}
	if req.Type == "" {
		req.Type = "comment"
	}
	if req.ParentID != nil {
		if _, c := r.findComment(*req.ParentID); c == nil || str(c, "issue_id") != issueID {
			return 0, nil, fail(http.StatusBadRequest, "parent comment not found on this issue")
		}
	}
	c := obj{"id": r.newID(), "issue_id": issueID, "author_type": "member", "author_id": r.meID(), "content": req.Content,
		"type": req.Type, "parent_id": req.ParentID, "created_at": r.stamp(), "updated_at": r.stamp(), "revision": 1,
		"resolved_at": nil, "resolved_by_type": nil, "resolved_by_id": nil, "reactions": []any{}, "attachments": []any{}}
	r.comments[issueID] = append(r.comments[issueID], c)
	r.timeline[issueID] = append(r.timeline[issueID], obj{"type": "comment", "id": str(c, "id"), "actor_type": "member", "actor_id": r.meID(),
		"actor_name": str(r.me, "name"), "created_at": str(c, "created_at"), "updated_at": str(c, "updated_at"), "content": req.Content,
		"parent_id": req.ParentID, "revision": 1, "comment_type": req.Type})
	if _, is := r.findIssue(issueID); is != nil {
		is["last_activity_at"] = r.stamp()
	}
	r.emit("comment:created", obj{"comment": c, "issue_revision": nil})
	return created(c)
}

func (r *Replay) findComment(id string) (int, obj) {
	for _, cs := range r.comments {
		for i, c := range cs {
			if str(c, "id") == id {
				return i, c
			}
		}
	}
	return -1, nil
}

func (r *Replay) serveComments(method string, s []string, body []byte) (int, []byte, error) {
	if len(s) == 0 {
		return 0, nil, fail(http.StatusNotFound, "comment id required")
	}
	_, c := r.findComment(s[0])
	if c == nil {
		return 0, nil, fail(http.StatusNotFound, "comment not found")
	}
	issueID := str(c, "issue_id")
	syncTimeline := func() {
		for _, e := range r.timeline[issueID] {
			if str(e, "id") == str(c, "id") {
				e["content"], e["updated_at"], e["resolved_at"], e["revision"] = c["content"], c["updated_at"], c["resolved_at"], c["revision"]
			}
		}
	}
	sub := ""
	if len(s) > 1 {
		sub = s[1]
	}
	switch {
	case sub == "" && method == http.MethodPut:
		var req struct {
			Content          string `json:"content"`
			ExpectedRevision *int64 `json:"expected_revision"`
		}
		if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Content) == "" {
			return 0, nil, fail(http.StatusBadRequest, "content is required")
		}
		if rev := num(c["revision"]); req.ExpectedRevision != nil && int64(rev) != *req.ExpectedRevision {
			return 0, nil, fail(http.StatusConflict, "resource changed since it was loaded")
		}
		c["content"], c["updated_at"] = req.Content, r.stamp()
		rev := num(c["revision"])
		c["revision"] = rev + 1
		syncTimeline()
		r.emit("comment:updated", obj{"comment": c})
		return ok(c)
	case (sub == "" || sub == "keep-replies") && method == http.MethodDelete:
		hasReplies := false
		for _, o := range r.comments[issueID] {
			if str(o, "parent_id") == str(c, "id") {
				hasReplies = true
			}
		}
		if hasReplies {
			c["content"], c["deleted_at"] = "", r.stamp()
			syncTimeline()
			r.emit("comment:updated", obj{"comment": c})
		} else {
			r.comments[issueID] = slices.DeleteFunc(r.comments[issueID], func(o obj) bool { return str(o, "id") == str(c, "id") })
			r.timeline[issueID] = slices.DeleteFunc(r.timeline[issueID], func(o obj) bool { return str(o, "id") == str(c, "id") })
			r.emit("comment:deleted", obj{"comment_id": str(c, "id"), "issue_id": issueID})
		}
		return noContent()
	case sub == "resolve" && (method == http.MethodPost || method == http.MethodDelete):
		if method == http.MethodPost {
			c["resolved_at"], c["resolved_by_type"], c["resolved_by_id"] = r.stamp(), "member", r.meID()
			r.emit("comment:resolved", obj{"comment": c})
		} else {
			c["resolved_at"], c["resolved_by_type"], c["resolved_by_id"] = nil, nil, nil
			r.emit("comment:unresolved", obj{"comment": c})
		}
		syncTimeline()
		return ok(c)
	case sub == "reactions" && (method == http.MethodPost || method == http.MethodDelete):
		var req struct {
			Emoji string `json:"emoji"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.Emoji == "" {
			return 0, nil, fail(http.StatusBadRequest, "emoji is required")
		}
		rs, _ := c["reactions"].([]any)
		rs = slices.DeleteFunc(rs, func(x any) bool {
			o, _ := x.(map[string]any)
			return str(o, "emoji") == req.Emoji && str(o, "actor_id") == r.meID()
		})
		if method == http.MethodDelete {
			c["reactions"] = rs
			r.emit("reaction:removed", obj{"comment_id": str(c, "id"), "issue_id": issueID, "emoji": req.Emoji, "actor_type": "member", "actor_id": r.meID()})
			return noContent()
		}
		re := obj{"id": r.newID(), "comment_id": str(c, "id"), "actor_type": "member", "actor_id": r.meID(), "emoji": req.Emoji, "created_at": r.stamp()}
		c["reactions"] = append(rs, re)
		r.emit("reaction:added", obj{"reaction": re, "issue_id": issueID, "comment_id": str(c, "id")})
		return created(re)
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

// ---- inbox ----

func (r *Replay) snoozed(it obj) bool {
	t, err := time.Parse(time.RFC3339Nano, str(it, "snoozed_until"))
	return err == nil && t.After(r.now())
}

func (r *Replay) serveInbox(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if method == http.MethodGet {
		if len(s) == 0 {
			if b, has := r.files[errorKey("api/inbox.json")]; has && r.inbox == nil {
				var env errorEnvelope
				_ = json.Unmarshal(b, &env)
				return env.Status, env.Body, nil
			}
			out := []obj{}
			for _, it := range r.inbox {
				if it["archived"] != true && !r.snoozed(it) {
					out = append(out, it)
				}
			}
			return ok(out)
		}
		switch strings.Join(s, "/") {
		case "unread-count":
			if r.inbox == nil {
				return r.file("/api/inbox/unread-count", nil)
			}
			n := 0
			for _, it := range r.inbox {
				if it["archived"] != true && it["read"] != true && !r.snoozed(it) {
					n++
				}
			}
			return ok(obj{"count": n})
		case "snoozed":
			out := []obj{}
			seen := map[string]bool{} // one row per issue, as the server lists snoozed issues
			for _, it := range r.inbox {
				if iid := str(it, "issue_id"); r.snoozed(it) && (iid == "" || !seen[iid]) {
					seen[iid] = iid != ""
					out = append(out, obj{"issue_id": it["issue_id"], "issue_identifier": it["issue_identifier"], "issue_title": it["title"],
						"issue_status": it["issue_status"], "item_id": it["id"], "snoozed_until": it["snoozed_until"], "snoozed_at": it["snoozed_at"], "updates": 0})
				}
			}
			return ok(out)
		case "archived/page", "archived":
			out := []obj{}
			for _, it := range r.inbox {
				if it["archived"] == true {
					out = append(out, it)
				}
			}
			if s[len(s)-1] == "archived" {
				return ok(out)
			}
			return ok(obj{"items": out, "next_cursor": nil, "has_more": false})
		}
		return r.file("/api/inbox/"+strings.Join(s, "/"), q)
	}
	if method != http.MethodPost {
		return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
	}
	if len(s) == 1 {
		n := 0
		for _, it := range r.inbox {
			switch s[0] {
			case "mark-all-read":
				if it["read"] != true {
					it["read"] = true
					n++
				}
			case "archive-all-read", "archive-all":
				if it["archived"] != true && (s[0] == "archive-all" || it["read"] == true) {
					it["archived"] = true
					n++
				}
			}
		}
		typ := "inbox:batch-read"
		if s[0] != "mark-all-read" {
			typ = "inbox:batch-archived"
		}
		r.emit(typ, obj{"recipient_id": r.meID(), "count": n})
		return ok(obj{"count": n})
	}
	if len(s) != 2 {
		return 0, nil, fail(http.StatusNotFound, "unknown inbox route")
	}
	var item obj
	for _, it := range r.inbox {
		if str(it, "id") == s[0] {
			item = it
		}
	}
	if item == nil {
		return 0, nil, fail(http.StatusNotFound, "inbox item not found")
	}
	// read/archive/snooze act on the whole issue group, as the server does.
	group := []obj{item}
	if iid := str(item, "issue_id"); iid != "" && (s[1] == "read" || s[1] == "archive" || s[1] == "snooze" || s[1] == "unsnooze") {
		group = nil
		for _, it := range r.inbox {
			if str(it, "issue_id") == iid {
				group = append(group, it)
			}
		}
	}
	base := obj{"item_id": str(item, "id"), "issue_id": item["issue_id"], "recipient_id": r.meID()}
	switch s[1] {
	case "read", "unread":
		for _, it := range group {
			it["read"] = s[1] == "read"
		}
		r.emit("inbox:"+s[1], base)
	case "archive", "unarchive":
		for _, it := range group {
			it["archived"] = s[1] == "archive"
		}
		r.emit("inbox:"+s[1]+"d", base)
	case "snooze":
		var req struct {
			Until string `json:"until"`
		}
		_ = json.Unmarshal(body, &req)
		until, err := time.Parse(time.RFC3339, req.Until)
		if err != nil || !until.After(r.now()) {
			return 0, nil, fail(http.StatusBadRequest, "until must be a future RFC3339 time")
		}
		for _, it := range group {
			it["snoozed_until"], it["snoozed_at"] = until.UTC().Format(time.RFC3339), r.stamp()
		}
		base["snoozed_until"] = item["snoozed_until"]
		r.emit("inbox:snoozed", base)
		return ok(obj{"issue_id": item["issue_id"], "snoozed_until": item["snoozed_until"], "count": len(group)})
	case "unsnooze":
		for _, it := range group {
			delete(it, "snoozed_until")
			delete(it, "snoozed_at")
		}
		r.emit("inbox:unsnoozed", base)
		return ok(obj{"issue_id": item["issue_id"], "count": len(group)})
	default:
		return 0, nil, fail(http.StatusNotFound, "unknown inbox action")
	}
	out := obj{}
	for k, v := range item {
		out[k] = v
	}
	out["count"] = len(group)
	return ok(out)
}

// ---- saved views ----

func (r *Replay) serveViews(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if len(s) == 0 {
		switch method {
		case http.MethodGet:
			scope := q.Get("scope_type")
			if scope == "" {
				return 0, nil, fail(http.StatusBadRequest, "invalid scope_type")
			}
			out := []obj{}
			for _, v := range r.views {
				if scope == "all" || (str(v, "scope_type") == scope && (q.Get("scope_id") == "" || str(v, "scope_id") == q.Get("scope_id"))) {
					out = append(out, v)
				}
			}
			return ok(out)
		case http.MethodPost:
			var v obj
			if err := json.Unmarshal(body, &v); err != nil || str(v, "name") == "" || str(v, "scope_type") == "" {
				return 0, nil, fail(http.StatusBadRequest, "name and scope_type are required")
			}
			if str(v, "visibility") == "" {
				v["visibility"] = "private"
			}
			if v["display"] == nil {
				v["display"] = obj{}
			}
			v["id"], v["workspace_id"], v["owner_id"], v["revision"] = r.newID(), str(r.workspace, "id"), r.meID(), 1
			v["created_at"], v["updated_at"] = r.stamp(), r.stamp()
			r.views = append(r.views, v)
			r.emit("issue_view:changed", obj{"view_id": v["id"], "action": "created"})
			return created(v)
		}
	}
	var view obj
	idx := -1
	for i, v := range r.views {
		if str(v, "id") == s[0] {
			view, idx = v, i
		}
	}
	if view == nil {
		return 0, nil, fail(http.StatusNotFound, "view not found")
	}
	if len(s) == 2 && s[1] == "issues" && method == http.MethodGet {
		return r.viewIssues(view, q)
	}
	switch method {
	case http.MethodGet:
		return ok(view)
	case http.MethodPatch:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid body")
		}
		var exp int
		_ = json.Unmarshal(m["expected_revision"], &exp)
		if rev := num(view["revision"]); exp <= 0 || int(rev) != exp {
			return 0, nil, fail(http.StatusConflict, "resource changed since it was loaded")
		}
		for _, k := range []string{"name", "visibility", "scope_variant", "query", "display"} {
			if raw, has := m[k]; has {
				var v any
				_ = json.Unmarshal(raw, &v)
				view[k] = v
			}
		}
		rev := num(view["revision"])
		view["revision"], view["updated_at"] = rev+1, r.stamp()
		r.emit("issue_view:changed", obj{"view_id": view["id"], "action": "updated"})
		return ok(view)
	case http.MethodDelete:
		r.views = slices.Delete(r.views, idx, idx+1)
		r.pins = slices.DeleteFunc(r.pins, func(p obj) bool { return str(p, "item_type") == "view" && str(p, "item_id") == s[0] })
		r.emit("issue_view:changed", obj{"view_id": s[0], "action": "deleted"})
		return noContent()
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

func (r *Replay) viewIssues(view obj, q url.Values) (int, []byte, error) {
	var v domain.IssueView
	if err := decodeInto(view, &v); err != nil {
		return 0, nil, err
	}
	vq, vd, err := v.Definition()
	if err != nil {
		return 0, nil, fail(http.StatusBadRequest, "%v", err)
	}
	scope := domain.TableScope{Kind: v.ScopeType}
	if v.ScopeType == "project" && v.ScopeID != nil {
		scope.ProjectID = *v.ScopeID
	}
	if v.ScopeType == "my" && v.ScopeVariant != nil {
		scope.Relation = *v.ScopeVariant
	}
	c := r.queryContext()
	tq := query.Compile(vq, vd, scope, "", c)
	all := r.domainIssues()
	res := query.Filter(all, &tq, c)
	query.Sort(res, tq.Sort, c)
	limit := 50
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	out := make([]domain.Issue, 0, limit)
	for i := 0; i < len(res) && i < limit; i++ {
		out = append(out, *res[i])
	}
	total := len(res)
	return ok(domain.IssueViewIssues{Issues: out, Total: &total, HasMore: len(res) > limit})
}

// ---- pins ----

func (r *Replay) servePins(method string, s []string, body []byte) (int, []byte, error) {
	switch {
	case len(s) == 0 && method == http.MethodGet:
		out := slices.Clone(r.pins)
		if out == nil {
			out = []obj{}
		}
		slices.SortStableFunc(out, func(a, b obj) int {
			pa := num(a["position"])
			pb := num(b["position"])
			switch {
			case pa < pb:
				return -1
			case pa > pb:
				return 1
			}
			return 0
		})
		return ok(out)
	case len(s) == 0 && method == http.MethodPost:
		var req struct {
			ItemType string `json:"item_type"`
			ItemID   string `json:"item_id"`
		}
		if err := json.Unmarshal(body, &req); err != nil || req.ItemID == "" || !slices.Contains([]string{"issue", "project", "view"}, req.ItemType) {
			return 0, nil, fail(http.StatusBadRequest, "item_type and item_id are required")
		}
		maxPos := 0.0
		for _, p := range r.pins {
			if str(p, "item_type") == req.ItemType && str(p, "item_id") == req.ItemID {
				return 0, nil, fail(http.StatusConflict, "item already pinned")
			}
			if v := num(p["position"]); v > maxPos {
				maxPos = v
			}
		}
		p := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "user_id": r.meID(), "item_type": req.ItemType,
			"item_id": req.ItemID, "position": maxPos + 1, "created_at": r.stamp()}
		r.pins = append(r.pins, p)
		r.emit("pin:created", obj{"pin": p})
		return created(p)
	case len(s) == 1 && s[0] == "reorder" && method == http.MethodPut:
		var req struct {
			Items []struct {
				ID       string  `json:"id"`
				Position float64 `json:"position"`
			} `json:"items"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid body")
		}
		for _, it := range req.Items {
			for _, p := range r.pins {
				if str(p, "id") == it.ID {
					p["position"] = it.Position
				}
			}
		}
		r.emit("pin:reordered", obj{"items": req.Items})
		return noContent()
	case len(s) == 2 && method == http.MethodDelete:
		n := len(r.pins)
		r.pins = slices.DeleteFunc(r.pins, func(p obj) bool { return str(p, "item_type") == s[0] && str(p, "item_id") == s[1] })
		if len(r.pins) == n {
			return 0, nil, fail(http.StatusNotFound, "pin not found")
		}
		r.emit("pin:deleted", obj{"item_type": s[0], "item_id": s[1]})
		return noContent()
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

// ---- chat ----

func (r *Replay) serveChat(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if r.sessions == nil {
		if b, has := r.files[errorKey(Key("/api/chat/sessions", url.Values{"status": {"all"}}))]; has {
			var env errorEnvelope
			_ = json.Unmarshal(b, &env)
			return env.Status, env.Body, nil
		}
	}
	if len(s) == 0 {
		switch method {
		case http.MethodGet:
			out := []obj{}
			for _, ses := range r.sessions {
				if q.Get("status") == "all" || str(ses, "status") != "archived" {
					out = append(out, ses)
				}
			}
			return ok(out)
		case http.MethodPost:
			var req struct {
				AgentID   string  `json:"agent_id"`
				Title     string  `json:"title"`
				ProjectID *string `json:"project_id"`
			}
			if err := json.Unmarshal(body, &req); err != nil || req.AgentID == "" {
				return 0, nil, fail(http.StatusBadRequest, "agent_id is required")
			}
			ses := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "agent_id": req.AgentID, "creator_id": r.meID(),
				"project_id": req.ProjectID, "title": req.Title, "status": "active", "has_unread": false, "unread_count": 0,
				"last_message": nil, "pinned": false, "created_at": r.stamp(), "updated_at": r.stamp()}
			r.sessions = append([]obj{ses}, r.sessions...)
			r.messages[str(ses, "id")] = []obj{}
			r.emit("chat:session_created", obj{"workspace_id": ses["workspace_id"], "chat_session_id": ses["id"], "agent_id": req.AgentID,
				"creator_id": r.meID(), "title": req.Title})
			return created(ses)
		}
	}
	var ses obj
	for _, x := range r.sessions {
		if str(x, "id") == s[0] {
			ses = x
		}
	}
	if ses == nil {
		return 0, nil, fail(http.StatusNotFound, "chat session not found")
	}
	id := str(ses, "id")
	sub := ""
	if len(s) > 1 {
		sub = s[1]
	}
	switch {
	case sub == "" && method == http.MethodGet:
		return ok(ses)
	case sub == "messages" && len(s) == 2 && method == http.MethodGet:
		ms := r.messages[id]
		if ms == nil {
			ms = []obj{}
		}
		return ok(ms)
	case sub == "messages" && len(s) == 3 && s[2] == "page" && method == http.MethodGet:
		ms := r.messages[id]
		if ms == nil {
			ms = []obj{}
		}
		return ok(obj{"messages": ms, "limit": 50, "has_more": false})
	case sub == "messages" && method == http.MethodPost:
		var req struct {
			Content string `json:"content"`
		}
		if err := json.Unmarshal(body, &req); err != nil || strings.TrimSpace(req.Content) == "" {
			return 0, nil, fail(http.StatusBadRequest, "content is required")
		}
		if str(ses, "status") == "archived" {
			return 0, nil, fail(http.StatusBadRequest, "chat session is archived")
		}
		taskID := r.newID()
		user := obj{"id": r.newID(), "chat_session_id": id, "role": "user", "content": req.Content, "task_id": taskID,
			"created_at": r.stamp(), "failure_reason": nil, "elapsed_ms": nil, "message_kind": "message", "quick_actions": []any{}}
		reply := "Fixture replay: no agent runs here, so this is a canned reply. Your message was recorded in memory only."
		asst := obj{"id": r.newID(), "chat_session_id": id, "role": "assistant", "content": reply, "task_id": taskID,
			"created_at": r.stamp(), "failure_reason": nil, "elapsed_ms": 0, "message_kind": "message", "quick_actions": []any{}, "synthetic": true}
		r.messages[id] = append(r.messages[id], user, asst)
		ses["last_message"] = obj{"content": reply, "role": "assistant", "created_at": r.stamp(), "failure_reason": nil, "message_kind": "message"}
		ses["updated_at"] = r.stamp()
		if str(ses, "title") == "" { // the server titles an untitled chat from its first message
			t := []rune(strings.Join(strings.Fields(req.Content), " "))
			if len(t) > 60 {
				t = append(t[:59], '…')
			}
			ses["title"] = string(t)
			r.emit("chat:session_updated", obj{"chat_session_id": id, "title": ses["title"], "updated_at": ses["updated_at"], "project_id": ses["project_id"]})
		}
		r.emit("chat:message", obj{"chat_session_id": id, "message_id": user["id"], "role": "user", "content": req.Content, "task_id": taskID, "created_at": user["created_at"]})
		r.emit("chat:done", obj{"chat_session_id": id, "task_id": taskID, "message_id": asst["id"], "content": reply, "elapsed_ms": 0, "created_at": asst["created_at"], "message_kind": "message"})
		return created(obj{"message_id": user["id"], "task_id": taskID, "supports_queue": false, "queued": false,
			"message_created_at": user["created_at"], "created_at": user["created_at"]})
	case sub == "read" && method == http.MethodPost:
		ses["has_unread"], ses["unread_count"] = false, 0
		r.emit("chat:session_read", obj{"chat_session_id": id})
		return noContent()
	case (sub == "pin" || sub == "archive") && method == http.MethodPatch:
		var req map[string]bool
		_ = json.Unmarshal(body, &req)
		if sub == "pin" {
			ses["pinned"] = req["pinned"]
		} else if req["archived"] {
			ses["status"] = "archived"
		} else {
			ses["status"] = "active"
		}
		ses["updated_at"] = r.stamp()
		r.emit("chat:session_updated", obj{"chat_session_id": id, "title": ses["title"], "updated_at": ses["updated_at"], "pinned": ses["pinned"], "status": ses["status"]})
		return noContent()
	}
	return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
}

// ---- autopilots ----

func (r *Replay) serveAutopilots(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if len(s) == 0 && method == http.MethodGet {
		out := []obj{}
		for _, a := range r.autopilots {
			if st := q.Get("status"); st == "" || str(a, "status") == st {
				out = append(out, a)
			}
		}
		return ok(obj{"autopilots": out, "total": len(out)})
	}
	if len(s) == 0 {
		return 0, nil, fail(http.StatusMethodNotAllowed, "fixture: creating autopilots is not supported in replay")
	}
	var ap obj
	for _, a := range r.autopilots {
		if str(a, "id") == s[0] {
			ap = a
		}
	}
	if ap == nil {
		return r.file("/api/autopilots/"+strings.Join(s, "/"), q)
	}
	id := str(ap, "id")
	sub := ""
	if len(s) > 1 {
		sub = s[1]
	}
	switch {
	case sub == "" && method == http.MethodGet:
		d := r.apDetail[id]
		if d == nil {
			d = obj{"triggers": []any{}, "collaborators": []any{}}
		}
		out := obj{}
		for k, v := range d {
			out[k] = v
		}
		out["autopilot"] = ap
		return ok(out)
	case sub == "" && method == http.MethodPatch:
		var m map[string]json.RawMessage
		if err := json.Unmarshal(body, &m); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid body")
		}
		for _, k := range []string{"title", "description", "status", "execution_mode", "issue_title_template", "assignee_type", "assignee_id", "project_id"} {
			if raw, has := m[k]; has {
				var v any
				_ = json.Unmarshal(raw, &v)
				if k == "status" && !slices.Contains([]string{"active", "paused", "archived"}, str(obj{"s": v}, "s")) {
					return 0, nil, fail(http.StatusBadRequest, "invalid status")
				}
				ap[k] = v
			}
		}
		ap["updated_at"] = r.stamp()
		r.emit("autopilot:updated", obj{"autopilot": ap})
		return ok(ap)
	case sub == "runs" && len(s) == 2 && method == http.MethodGet:
		runs := r.apRuns[id]
		if runs == nil {
			runs = []obj{}
		}
		return ok(obj{"runs": runs, "total": len(runs)})
	case sub == "trigger" && method == http.MethodPost:
		if str(ap, "status") != "active" {
			return 0, nil, fail(http.StatusBadRequest, "autopilot is not active")
		}
		run := obj{"id": r.newID(), "autopilot_id": id, "trigger_id": nil, "source": "manual", "status": "running",
			"issue_id": nil, "task_id": nil, "triggered_at": r.stamp(), "completed_at": nil, "failure_reason": nil,
			"created_at": r.stamp(), "synthetic": true}
		r.apRuns[id] = append([]obj{run}, r.apRuns[id]...)
		ap["last_run_at"], ap["last_run_status"] = r.stamp(), "running"
		r.emit("autopilot:run_start", obj{"run_id": run["id"], "autopilot_id": id, "source": "manual", "status": "running"})
		return ok(run)
	}
	if method != http.MethodGet {
		return 0, nil, fail(http.StatusMethodNotAllowed, "fixture: %s /api/autopilots/%s is not supported in replay", method, strings.Join(s, "/"))
	}
	return r.file("/api/autopilots/"+strings.Join(s, "/"), q)
}
