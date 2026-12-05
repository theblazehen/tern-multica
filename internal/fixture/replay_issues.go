package fixture

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/store/query"
)

func splitCSV(v string) []string {
	if v == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func first(q url.Values, keys ...string) string {
	for _, k := range keys {
		if v := q.Get(k); v != "" {
			return v
		}
	}
	return ""
}

func actorList(v string) []domain.ActorRef {
	var out []domain.ActorRef
	for _, p := range splitCSV(v) {
		if t, id, ok := strings.Cut(p, ":"); ok {
			out = append(out, domain.ActorRef{Type: t, ID: id})
		}
	}
	return out
}

// listIssues emulates GET /api/issues with the query engine plus the legacy-only params.
func (r *Replay) listIssues(q url.Values) ([]domain.Issue, int, error) {
	c := r.queryContext()
	tq := domain.TableQuery{Search: q.Get("q"), Sort: domain.TableSort{Field: q.Get("sort"), Direction: q.Get("direction")}}
	f := &tq.Filters
	f.Statuses = splitCSV(first(q, "statuses", "status"))
	f.Priorities = splitCSV(first(q, "priorities", "priority"))
	f.Assignees = actorList(q.Get("assignee_filters"))
	f.IncludeNoAssignee = q.Get("include_no_assignee") == "true"
	f.Creators = actorList(q.Get("creator_filters"))
	f.ProjectIDs = splitCSV(q.Get("project_ids"))
	f.IncludeNoProject = q.Get("include_no_project") == "true"
	f.LabelIDs = splitCSV(q.Get("label_ids"))
	if p := q.Get("properties"); p != "" {
		if err := json.Unmarshal([]byte(p), &f.Properties); err != nil {
			return nil, 0, fail(http.StatusBadRequest, "invalid properties filter")
		}
	}
	if df := q.Get("date_field"); df != "" {
		f.Date = &domain.TableDateFilter{Field: df, Start: q.Get("date_start"), End: q.Get("date_end")}
	}
	cats := splitCSV(first(q, "status_categories", "status_category"))
	types := splitCSV(q.Get("assignee_types"))
	assigneeIDs := splitCSV(q.Get("assignee_ids"))
	_, idsPresent := q["ids"]
	ids := splitCSV(q.Get("ids"))
	all := r.domainIssues()
	var out []*domain.Issue
	for i := range all {
		is := &all[i]
		if !query.Match(is, &tq, c) {
			continue
		}
		typ, aid := is.Assignee()
		cat := c.Category(is)
		switch {
		case q.Get("assignee_id") != "" && aid != q.Get("assignee_id"),
			len(assigneeIDs) > 0 && !slices.Contains(assigneeIDs, aid),
			len(types) > 0 && !slices.Contains(types, typ),
			q.Get("creator_id") != "" && is.CreatorID != q.Get("creator_id"),
			q.Get("project_id") != "" && is.Project() != q.Get("project_id"),
			idsPresent && !slices.Contains(ids, is.ID),
			q.Get("top_level_only") == "true" && is.Parent() != "",
			q.Get("open_only") == "true" && (cat == "done" || cat == "closed"),
			q.Get("blocked") == "true" && !(is.BlockedCount > 0 && cat != "done" && cat != "closed"),
			q.Get("scheduled") == "true" && is.StartDate.IsZero() && is.DueDate.IsZero(),
			len(cats) > 0 && !slices.ContainsFunc(cats, func(x string) bool { return catMatches(x, cat) }),
			q.Get("created_by_user_id") != "" && !(is.CreatorType == domain.ActorMember && is.CreatorID == q.Get("created_by_user_id")) && (is.RequesterID == nil || *is.RequesterID != q.Get("created_by_user_id")):
			continue
		}
		out = append(out, is)
	}
	query.Sort(out, tq.Sort, c)
	total := len(out)
	if q.Get("open_only") != "true" {
		limit, off := 100, 0
		if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 100 {
			limit = n
		}
		if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
			off = n
		}
		if off > len(out) {
			off = len(out)
		}
		out = out[off:min(off+limit, len(out))]
	}
	res := make([]domain.Issue, len(out))
	for i, is := range out {
		res[i] = *is
	}
	return res, total, nil
}

func catMatches(param, cat string) bool {
	switch param {
	case "completed":
		param = "done"
	case "canceled", "cancelled":
		param = "closed"
	case "backlog", "todo":
		param = "unstarted"
	case "in_progress", "in_review", "blocked":
		param = "started"
	}
	return param == cat
}

func (r *Replay) serveIssues(method string, s []string, q url.Values, body []byte) (int, []byte, error) {
	if len(s) == 0 {
		switch method {
		case http.MethodGet:
			issues, total, err := r.listIssues(q)
			if err != nil {
				return 0, nil, err
			}
			return ok(obj{"issues": issues, "total": total, "created_by_user_id": q.Get("created_by_user_id")})
		case http.MethodPost:
			return r.createIssue(body)
		}
		return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
	}
	switch s[0] {
	case "search":
		return r.searchIssues(q)
	case "child-progress":
		return ok(obj{"progress": r.childProgress()})
	case "subscribed":
		ids := make([]string, 0, len(r.subscribed))
		for id := range r.subscribed {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ok(obj{"issue_ids": ids})
	case "unread":
		items := []obj{}
		for _, is := range r.issues {
			if r.unread[str(is, "id")] {
				items = append(items, obj{"issue_id": str(is, "id"), "outcome": "updated", "created_at": str(is, "updated_at")})
			}
		}
		return ok(obj{"items": items, "next_cursor": nil})
	case "table":
		if len(s) == 2 && method == http.MethodPost {
			return r.table(s[1], body)
		}
	case "batch-update":
		if method == http.MethodPost {
			return r.batchUpdate(body)
		}
	case "pull-requests":
		return r.file("/api/issues/pull-requests", q)
	}
	if len(s) == 1 && s[0] != "" && method != http.MethodGet && method != http.MethodPut && method != http.MethodDelete {
		return 0, nil, fail(http.StatusMethodNotAllowed, "method not allowed")
	}
	idx, is := r.findIssue(s[0])
	if is == nil {
		return 0, nil, fail(http.StatusNotFound, "issue not found")
	}
	id := str(is, "id")
	if len(s) == 1 {
		switch method {
		case http.MethodGet:
			return ok(r.withDetail(is))
		case http.MethodPut:
			var m map[string]json.RawMessage
			if err := json.Unmarshal(body, &m); err != nil {
				return 0, nil, fail(http.StatusBadRequest, "invalid body")
			}
			out, err := r.applyUpdate(idx, m)
			if err != nil {
				return 0, nil, err
			}
			return ok(out)
		case http.MethodDelete:
			r.issues = slices.Delete(r.issues, idx, idx+1)
			r.emit("issue:deleted", obj{"issue_id": id, "project_id": is["project_id"]})
			return noContent()
		}
	}
	sub := s[1]
	switch {
	case sub == "children" && method == http.MethodGet:
		var kids []obj
		for _, o := range r.issues {
			if str(o, "parent_issue_id") == id {
				kids = append(kids, o)
			}
		}
		if kids == nil {
			kids = []obj{}
		}
		return ok(obj{"issues": kids})
	case sub == "comments" && method == http.MethodGet:
		cs := r.comments[id]
		if cs == nil {
			cs = []obj{}
		}
		return ok(cs)
	case sub == "comments" && method == http.MethodPost:
		return r.createComment(id, body)
	case sub == "timeline" && method == http.MethodGet:
		ts := r.timeline[id]
		if ts == nil {
			ts = []obj{}
		}
		return ok(ts)
	case sub == "labels" && len(s) == 2 && method == http.MethodGet:
		return ok(obj{"labels": orEmpty(is["labels"]), "issue_revision": is["revision"]})
	case sub == "labels" && len(s) == 2 && method == http.MethodPost:
		var b struct {
			LabelID string `json:"label_id"`
		}
		_ = json.Unmarshal(body, &b)
		return r.setLabel(idx, b.LabelID, true)
	case sub == "labels" && len(s) == 3 && method == http.MethodDelete:
		return r.setLabel(idx, s[2], false)
	case sub == "properties" && len(s) == 3 && (method == http.MethodPut || method == http.MethodDelete):
		return r.setProperty(idx, s[2], method, body)
	case sub == "move" && method == http.MethodPost:
		return r.move(idx, body)
	case (sub == "read" || sub == "unread") && method == http.MethodPost:
		r.unread[id] = sub == "unread"
		r.emit("issue_unread:changed", obj{"workspace_id": str(is, "workspace_id"), "recipient_id": r.meID(), "issue_id": id, "unread": sub == "unread"})
		return noContent()
	case (sub == "subscribe" || sub == "unsubscribe") && method == http.MethodPost:
		r.subscribed[id] = sub == "subscribe"
		typ := "subscriber:added"
		if sub == "unsubscribe" {
			typ = "subscriber:removed"
		}
		r.emit(typ, obj{"issue_id": id, "user_type": "member", "user_id": r.meID()})
		return noContent()
	}
	if method != http.MethodGet {
		return 0, nil, fail(http.StatusMethodNotAllowed, "fixture: %s /api/issues/%s is not supported in replay", method, strings.Join(s, "/"))
	}
	// Detail side panels (task-runs, attachments, pull-requests, usage, active-task, ...).
	path := "/api/issues/" + id + "/" + strings.Join(s[1:], "/")
	st, b, err := r.file(path, q)
	if he, isHTTP := err.(*httpErr); isHTTP && he.status == http.StatusNotFound {
		// Not recorded for this (existing) issue: answer as the server does for an issue with
		// nothing in that panel.
		if empty, known := emptyIssuePanel(sub, is); known {
			return ok(empty)
		}
	}
	return st, b, err
}

// emptyIssuePanel is the server's response for an issue with no data in a detail panel.
func emptyIssuePanel(sub string, is obj) (any, bool) {
	switch sub {
	case "task-runs", "attachments", "subscribers", "wakeups", "system-wakeups", "environments":
		return []any{}, true
	case "active-task":
		return obj{"tasks": []any{}}, true
	case "usage":
		return obj{"total_input_tokens": 0, "total_output_tokens": 0, "total_cache_read_tokens": 0, "total_cache_write_tokens": 0,
			"cost_usd_ticks": 0, "task_count": 0, "terminal_task_count": 0, "metered_task_count": 0, "unreported_task_count": 0}, true
	case "pull-requests":
		return obj{"pull_requests": []any{}, "auto_complete": obj{"state": "none", "pull_request_ids": []any{}, "issue_disabled": false,
			"workspace_enabled": true, "target_status": "done"}}, true
	case "metadata":
		return obj{"metadata": orEmptyMap(is["metadata"])}, true
	case "duplicates":
		return obj{"duplicate_of": is["duplicate_of"], "duplicates": []any{}}, true
	}
	return nil, false
}

func orEmptyMap(v any) any {
	if v == nil {
		return obj{}
	}
	return v
}

// withDetail adds the detail-only fields of GET /api/issues/{id}: `blocking` (issues this one
// blocks, computed from every issue's blocked_by), and reactions/attachments when absent.
func (r *Replay) withDetail(is obj) obj {
	out := obj{}
	for k, v := range is {
		out[k] = v
	}
	id := str(is, "id")
	blocking := []any{}
	for _, o := range r.issues {
		bb, _ := o["blocked_by"].([]any)
		for _, b := range bb {
			if bo, _ := b.(map[string]any); str(bo, "id") == id {
				cat := r.wireCategory(str(o, "status"))
				blocking = append(blocking, obj{"id": str(o, "id"), "identifier": str(o, "identifier"), "title": str(o, "title"),
					"status": str(o, "status"), "via": orDefault(str(bo, "via"), "manual"), "closed": cat == "done" || cat == "cancelled"})
			}
		}
	}
	out["blocking"] = blocking
	if out["reactions"] == nil {
		out["reactions"] = []any{}
	}
	if out["attachments"] == nil {
		out["attachments"] = []any{}
	}
	return out
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func orEmpty(v any) any {
	if v == nil {
		return []any{}
	}
	return v
}

func (r *Replay) searchIssues(q url.Values) (int, []byte, error) {
	term := strings.TrimSpace(q.Get("q"))
	if term == "" {
		return 0, nil, fail(http.StatusBadRequest, "q is required")
	}
	c := r.queryContext()
	limit := 20
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 50 {
		limit = n
	}
	out := []obj{}
	for _, is := range r.domainIssues() {
		cat := c.Category(&is)
		if q.Get("include_closed") != "true" && (cat == "done" || cat == "closed") {
			continue
		}
		if pid := q.Get("project_id"); pid != "" && is.Project() != pid {
			continue
		}
		src := ""
		switch {
		case query.MatchSearch(&is, term):
			src = "title"
		case strings.Contains(strings.ToLower(is.Desc()), strings.ToLower(term)):
			src = "description"
		default:
			continue
		}
		o := toObj(is)
		o["match_source"] = src
		out = append(out, o)
		if len(out) >= limit {
			break
		}
	}
	return ok(obj{"issues": out})
}

func (r *Replay) childProgress() []obj {
	c := r.queryContext()
	total, done := map[string]int{}, map[string]int{}
	var order []string
	for _, is := range r.domainIssues() {
		p := is.Parent()
		if p == "" {
			continue
		}
		if total[p] == 0 {
			order = append(order, p)
		}
		total[p]++
		if cat := c.Category(&is); cat == "done" || cat == "closed" {
			done[p]++
		}
	}
	out := []obj{}
	for _, p := range order {
		out = append(out, obj{"parent_issue_id": p, "total": total[p], "done": done[p]})
	}
	return out
}

func (r *Replay) table(kind string, body []byte) (int, []byte, error) {
	all := r.domainIssues()
	c := r.queryContext()
	switch kind {
	case "rows":
		var req domain.TableRowsRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid table rows request")
		}
		return ok(query.Rows(all, req, c))
	case "groups":
		var req domain.TableGroupsRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid table groups request")
		}
		return ok(query.Groups(all, req, c))
	case "facets":
		var req domain.TableFacetsRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return 0, nil, fail(http.StatusBadRequest, "invalid table facets request")
		}
		return ok(query.Facets(all, req, c))
	}
	return 0, nil, fail(http.StatusNotFound, "unknown table endpoint")
}

// ---- issue mutations ----

func (r *Replay) bump(is obj) {
	rev := num(is["revision"])
	is["revision"] = rev + 1
	is["updated_at"] = r.stamp()
	is["last_activity_at"] = r.stamp()
}

func (r *Replay) activity(issueID, action string, details obj) {
	e := obj{"type": "activity", "id": r.newID(), "actor_type": "member", "actor_id": r.meID(), "actor_name": str(r.me, "name"),
		"created_at": r.stamp(), "action": action, "details": details}
	r.timeline[issueID] = append(r.timeline[issueID], e)
	r.emit("activity:created", obj{"issue_id": issueID, "entry": e})
}

// applyUpdate applies a PUT /api/issues/{id} body with key-presence semantics.
func (r *Replay) applyUpdate(idx int, m map[string]json.RawMessage) (obj, error) {
	is := r.issues[idx]
	id := str(is, "id")
	var exp *int64
	if raw, has := m["expected_revision"]; has {
		_ = json.Unmarshal(raw, &exp)
		if rev := num(is["revision"]); exp != nil && int64(rev) != *exp {
			return nil, fail(http.StatusConflict, "resource changed since it was loaded")
		}
	}
	change := obj{}
	prevStatus, prevAssignee, prevAssigneeType := str(is, "status"), is["assignee_id"], is["assignee_type"]
	for _, k := range []string{"title", "description", "status", "priority", "assignee_type", "assignee_id", "position", "start_date", "due_date", "parent_issue_id", "project_id", "stage"} {
		raw, has := m[k]
		if !has {
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fail(http.StatusBadRequest, "invalid %s", k)
		}
		if (k == "start_date" || k == "due_date") && v == "" {
			v = nil
		}
		if k == "title" && v == "" {
			return nil, fail(http.StatusBadRequest, "title is required")
		}
		if k == "priority" && !slices.Contains([]string{"urgent", "high", "medium", "low", "none"}, fmt.Sprint(v)) {
			return nil, fail(http.StatusBadRequest, "invalid priority")
		}
		if is[k] != v {
			is[k] = v
			change[k+"_changed"] = true
		}
	}
	if s, ok := m["status"]; ok {
		var st string
		_ = json.Unmarshal(s, &st)
		is["status_category"] = r.wireCategory(st)
		is["status_name"] = ""
	}
	var add, remove []string
	_ = json.Unmarshal(m["blocked_by"], &add)
	_ = json.Unmarshal(m["remove_blocked_by"], &remove)
	if len(add) > 0 || len(remove) > 0 {
		r.editBlockers(is, add, remove)
		change["blockers_changed"] = true
	}
	r.bump(is)
	if str(is, "status") != prevStatus {
		r.activity(id, "status_changed", obj{"from": prevStatus, "to": str(is, "status")})
	}
	if is["assignee_id"] != prevAssignee {
		// Same keys as the server's activity listener: from_type/from_id/to_type/to_id, omitted when null.
		d := obj{}
		for k, v := range map[string]any{"from_type": prevAssigneeType, "from_id": prevAssignee, "to_type": is["assignee_type"], "to_id": is["assignee_id"]} {
			if v != nil && v != "" {
				d[k] = v
			}
		}
		r.activity(id, "assignee_changed", d)
	}
	payload := obj{"issue": is, "status_changed": change["status_changed"] == true, "assignee_changed": change["assignee_id_changed"] == true,
		"priority_changed": change["priority_changed"] == true, "project_changed": change["project_id_changed"] == true,
		"parent_changed": change["parent_issue_id_changed"] == true, "title_changed": change["title_changed"] == true,
		"blockers_changed": change["blockers_changed"] == true, "prev_status": prevStatus}
	r.emit("issue:updated", payload)
	return is, nil
}

// wireCategory maps a status key to the 7-value status_category via the catalog.
func (r *Replay) wireCategory(status string) string {
	var st domain.IssueStatusList
	r.decode("api/issue-statuses.json", &st)
	for _, s := range st.Statuses {
		if s.Key == status {
			switch s.Category {
			case "unstarted":
				return "todo"
			case "started":
				return "in_progress"
			case "closed":
				return "cancelled"
			case "done":
				return "done"
			}
			return s.Category
		}
	}
	return status
}

func (r *Replay) editBlockers(is obj, add, remove []string) {
	var cur []any
	if b, ok := is["blocked_by"].([]any); ok {
		cur = b
	}
	var next []any
	for _, b := range cur {
		bo, _ := b.(map[string]any)
		if !slices.Contains(remove, str(bo, "id")) {
			next = append(next, b)
		}
	}
	for _, id := range add {
		_, bi := r.findIssue(id)
		if bi == nil {
			continue
		}
		cat := r.wireCategory(str(bi, "status"))
		next = append(next, obj{"id": str(bi, "id"), "identifier": str(bi, "identifier"), "title": str(bi, "title"), "status": str(bi, "status"),
			"via": "manual", "closed": cat == "done" || cat == "cancelled"})
	}
	if next == nil {
		next = []any{}
	}
	is["blocked_by"] = next
	open := 0
	for _, b := range next {
		if bo, _ := b.(map[string]any); bo != nil && bo["closed"] != true {
			open++
		}
	}
	is["blocked_count"] = open
}

func (r *Replay) createIssue(body []byte) (int, []byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return 0, nil, fail(http.StatusBadRequest, "invalid body")
	}
	var title string
	_ = json.Unmarshal(m["title"], &title)
	if strings.TrimSpace(title) == "" {
		return 0, nil, fail(http.StatusBadRequest, "title is required")
	}
	maxNum, minPos := 0.0, 0.0
	for _, is := range r.issues {
		if n := num(is["number"]); n > maxNum {
			maxNum = n
		}
		if p := num(is["position"]); p < minPos {
			minPos = p
		}
	}
	prefix := str(r.workspace, "issue_prefix")
	if prefix == "" {
		prefix = "FIX"
	}
	num := int(maxNum) + 1
	is := obj{"id": r.newID(), "workspace_id": str(r.workspace, "id"), "number": num, "identifier": fmt.Sprintf("%s-%d", prefix, num),
		"title": title, "description": nil, "status": "todo", "status_name": "", "priority": "none",
		"assignee_type": nil, "assignee_id": nil, "creator_type": "member", "creator_id": r.meID(), "requester_id": nil,
		"parent_issue_id": nil, "blocked_by": []any{}, "blocked_count": 0, "duplicate_of": nil, "project_id": nil,
		"position": minPos - 1, "stage": nil, "start_date": nil, "due_date": nil, "created_at": r.stamp(), "updated_at": r.stamp(),
		"revision": 1, "last_activity_at": r.stamp(), "metadata": obj{}, "properties": obj{}, "labels": []any{}}
	for _, k := range []string{"description", "status", "priority", "assignee_type", "assignee_id", "parent_issue_id", "project_id", "stage", "start_date", "due_date", "properties"} {
		if raw, has := m[k]; has {
			var v any
			_ = json.Unmarshal(raw, &v)
			if v != nil && v != "" {
				is[k] = v
			}
		}
	}
	is["status_category"] = r.wireCategory(str(is, "status"))
	var labelIDs, blockers []string
	_ = json.Unmarshal(m["label_ids"], &labelIDs)
	_ = json.Unmarshal(m["blocked_by"], &blockers)
	var labels []any
	for _, l := range r.labels {
		if slices.Contains(labelIDs, str(l, "id")) {
			labels = append(labels, l)
		}
	}
	if labels != nil {
		is["labels"] = labels
	}
	if len(blockers) > 0 {
		r.editBlockers(is, blockers, nil)
	}
	r.issues = append(r.issues, is)
	r.timeline[str(is, "id")] = nil
	r.activity(str(is, "id"), "created", obj{})
	r.emit("issue:created", obj{"issue": is})
	return created(is)
}

func (r *Replay) setLabel(idx int, labelID string, attach bool) (int, []byte, error) {
	is := r.issues[idx]
	var label obj
	for _, l := range r.labels {
		if str(l, "id") == labelID {
			label = l
		}
	}
	if label == nil {
		return 0, nil, fail(http.StatusNotFound, "label not found")
	}
	cur, _ := is["labels"].([]any)
	var next []any
	for _, l := range cur {
		if lo, _ := l.(map[string]any); str(lo, "id") != labelID {
			next = append(next, l)
		}
	}
	if attach {
		next = append(next, label)
	}
	if next == nil {
		next = []any{}
	}
	is["labels"] = next
	r.bump(is)
	r.emit("issue_labels:changed", obj{"issue_id": str(is, "id"), "labels": next, "issue_revision": is["revision"]})
	return ok(obj{"labels": next, "issue_revision": is["revision"]})
}

func (r *Replay) setProperty(idx int, propID, method string, body []byte) (int, []byte, error) {
	is := r.issues[idx]
	props, _ := is["properties"].(map[string]any)
	if props == nil {
		props = obj{}
	}
	if method == http.MethodDelete {
		delete(props, propID)
	} else {
		var b struct {
			Value any `json:"value"`
		}
		if err := json.Unmarshal(body, &b); err != nil || b.Value == nil {
			return 0, nil, fail(http.StatusBadRequest, "value is required")
		}
		props[propID] = b.Value
	}
	is["properties"] = props
	r.bump(is)
	r.emit("issue_properties:changed", obj{"issue_id": str(is, "id"), "properties": props, "issue_revision": is["revision"]})
	return ok(obj{"properties": props, "issue_revision": is["revision"]})
}

// move applies a board drop: optional status/assignee/project change and a position between the
// before/after neighbours.
func (r *Replay) move(idx int, body []byte) (int, []byte, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return 0, nil, fail(http.StatusBadRequest, "invalid body")
	}
	_, hasB := m["before_id"]
	_, hasA := m["after_id"]
	if !hasB || !hasA {
		return 0, nil, fail(http.StatusBadRequest, "before_id and after_id are required")
	}
	var before, after *string
	_ = json.Unmarshal(m["before_id"], &before)
	_ = json.Unmarshal(m["after_id"], &after)
	pos := func(id *string) (float64, bool) {
		if id == nil {
			return 0, false
		}
		_, o := r.findIssue(*id)
		if o == nil {
			return 0, false
		}
		p := num(o["position"])
		return p, true
	}
	bp, bok := pos(before)
	ap, aok := pos(after)
	var p float64
	switch { // server issueMovePosition: before is the issue displayed above
	case bok && aok:
		if !(bp < ap) {
			return 0, nil, fail(http.StatusConflict, "move anchors are stale or out of order")
		}
		p = bp + (ap-bp)/2
	case bok:
		p = bp + 1
	case aok:
		p = ap - 1
	default:
		p = num(r.issues[idx]["position"])
	}
	upd := map[string]json.RawMessage{"position": json.RawMessage(strconv.FormatFloat(p, 'f', -1, 64))}
	for _, k := range []string{"status", "assignee_type", "assignee_id", "parent_issue_id", "project_id", "expected_revision"} {
		if v, has := m[k]; has {
			upd[k] = v
		}
	}
	out, err := r.applyUpdate(idx, upd)
	if err != nil {
		return 0, nil, err
	}
	return ok(out)
}

func (r *Replay) batchUpdate(body []byte) (int, []byte, error) {
	var req struct {
		IssueIDs []string                   `json:"issue_ids"`
		Updates  map[string]json.RawMessage `json:"updates"`
		Labels   *struct {
			Add    []string `json:"add"`
			Remove []string `json:"remove"`
			Clear  bool     `json:"clear"`
		} `json:"labels"`
		Properties *struct {
			Set   map[string]json.RawMessage `json:"set"`
			Unset []string                   `json:"unset"`
		} `json:"properties"`
		DryRun bool `json:"dry_run"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.IssueIDs) == 0 {
		return 0, nil, fail(http.StatusBadRequest, "issue_ids is required")
	}
	results := []obj{}
	updated := 0
	for _, id := range req.IssueIDs {
		idx, is := r.findIssue(id)
		if is == nil {
			results = append(results, obj{"issue_id": id, "outcome": "skipped", "code": "not_found"})
			continue
		}
		if req.DryRun {
			results = append(results, obj{"issue_id": id, "identifier": str(is, "identifier"), "outcome": "would_update"})
			continue
		}
		if len(req.Updates) > 0 {
			if _, err := r.applyUpdate(idx, req.Updates); err != nil {
				results = append(results, obj{"issue_id": id, "identifier": str(is, "identifier"), "outcome": "skipped", "message": err.Error()})
				continue
			}
		}
		if req.Labels != nil {
			if req.Labels.Clear {
				is["labels"] = []any{}
			}
			for _, l := range req.Labels.Add {
				r.setLabel(idx, l, true)
			}
			for _, l := range req.Labels.Remove {
				r.setLabel(idx, l, false)
			}
		}
		if req.Properties != nil {
			for pid, raw := range req.Properties.Set {
				b, _ := json.Marshal(obj{"value": json.RawMessage(raw)})
				r.setProperty(idx, pid, http.MethodPut, b)
			}
			for _, pid := range req.Properties.Unset {
				r.setProperty(idx, pid, http.MethodDelete, nil)
			}
		}
		updated++
		results = append(results, obj{"issue_id": id, "identifier": str(is, "identifier"), "outcome": "updated"})
	}
	out := obj{"updated": updated, "results": results}
	if req.DryRun {
		out["dry_run"] = true
	}
	return ok(out)
}
