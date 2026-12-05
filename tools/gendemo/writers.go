package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func ownerTime() string { return ts(ago(120 * day)) }

func writeWorkspace() {
	w := obj{"id": ws, "name": "Northwind", "slug": "northwind", "description": "Northwind's product team: website, mobile app, platform, billing and docs.",
		"context": nil, "settings": obj{}, "repos": []any{}, "issue_prefix": prefix, "avatar_url": nil, "created_at": ownerTime(), "updated_at": ownerTime()}
	write("api/workspaces.json", []obj{w})
	write("api/workspaces/"+ws+".json", w)
	var members []obj
	for _, p := range people {
		if p.agent {
			continue
		}
		members = append(members, obj{"id": id("member:" + p.key), "workspace_id": ws, "user_id": uid(p.key), "role": p.role,
			"created_at": ts(ago(p.joined)), "name": p.name, "email": "", "avatar_url": nil})
	}
	write("api/workspaces/"+ws+"/members.json", members)
	write("api/me.json", obj{"id": uid("maya"), "name": "Maya Chen", "email": "", "avatar_url": nil,
		"created_at": ownerTime(), "updated_at": ownerTime(), "onboarded_at": ownerTime()})
	statuses := []struct{ key, name, desc, color string }{
		{"backlog", "Backlog", "Parked. Assigning an issue here never starts an agent run.", "#6b7280"},
		{"todo", "Todo", "Queued for work. Moving an issue here starts the assigned agent.", "#6b7280"},
		{"in_progress", "In Progress", "Actively being worked on.", "#f59e0b"},
		{"in_review", "In Review", "Work delivered, waiting on human review.", "#22c55e"},
		{"blocked", "Blocked", "Stalled on a dependency.", "#ef4444"},
		{"done", "Done", "Completed.", "#3b82f6"},
		{"cancelled", "Cancelled", "Decided not to do.", "#6b7280"},
	}
	var sts, steps []obj
	var cats []any
	for _, s := range statuses {
		sts = append(sts, obj{"id": id("status:" + s.key), "workspace_id": ws, "key": s.key, "name": s.name, "description": s.desc,
			"category": s.key, "color": s.color, "icon": "", "is_system": true, "position": 0, "archived_at": nil,
			"created_at": ownerTime(), "updated_at": ownerTime()})
		steps = append(steps, obj{"status_key": s.key, "handler": obj{"type": "none"}, "instructions": ""})
		cats = append(cats, s.key)
	}
	write("api/issue-statuses.json", obj{"categories": cats, "statuses": sts, "total": len(sts)})
	var pids []any
	for _, p := range projects {
		pids = append(pids, projectID(p.key))
	}
	write("api/issue-workflows.json", obj{"total": 1, "workflows": []obj{{"id": id("workflow:default"), "workspace_id": ws, "name": "Default",
		"description": "", "is_default": true, "owner_id": nil, "steps": steps, "project_ids": pids, "created_at": ownerTime(), "updated_at": ownerTime()}}})
	write("api/properties.json", obj{"properties": []any{}, "total": 0})
	write("api/issue-view-preferences@scope_type=sidebar.json", obj{"scope_type": "sidebar", "scope_id": uid("maya"), "prefs": obj{}, "updated_at": ""})
}

func pageObj(is *issue) obj {
	at, aid := actor(is.assignee)
	ct, cid := actor(is.creator)
	labels := []any{}
	for _, l := range is.labels {
		labels = append(labels, labelObj(l))
	}
	blocked, open := []any{}, 0
	for _, k := range is.blockers {
		b := iss(k)
		closed := b.status == "done" || b.status == "cancelled"
		if !closed {
			open++
		}
		blocked = append(blocked, obj{"id": b.iid(), "identifier": b.ident(), "title": b.title, "status": b.status, "via": "manual", "closed": closed})
	}
	var parent, stage, start, due any
	if is.parent != "" {
		parent = iss(is.parent).iid()
	}
	if is.stage > 0 {
		stage = is.stage
	}
	if is.start != nil {
		start = dayOff(*is.start)
	}
	if is.due != nil {
		due = dayOff(*is.due)
	}
	updated := is.last
	if is.statusAt.After(updated) {
		updated = is.statusAt
	}
	return obj{"id": is.iid(), "workspace_id": ws, "number": is.num, "identifier": is.ident(), "title": is.title, "description": is.desc,
		"status": is.status, "status_category": is.status, "status_name": "", "priority": is.priority,
		"assignee_type": at, "assignee_id": aid, "creator_type": ct, "creator_id": cid, "requester_id": nil,
		"parent_issue_id": parent, "blocked_by": blocked, "blocked_count": open, "duplicate_of": nil, "project_id": projectID(is.project),
		"position": float64(-is.num), "stage": stage, "start_date": start, "due_date": due,
		"created_at": ts(is.created), "updated_at": ts(updated), "revision": 2 + len(is.tl)/2, "last_activity_at": ts(updated),
		"metadata": obj{}, "properties": obj{}, "labels": labels}
}

func writeIssues() {
	sorted := append([]*issue{}, issues...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].num > sorted[j].num })
	for off := 0; off < len(sorted); off += 100 {
		var page []obj
		for _, is := range sorted[off:min(off+100, len(sorted))] {
			page = append(page, pageObj(is))
		}
		key := fmt.Sprintf("api/issues@limit=100&offset=%d.json", off)
		if off == 0 {
			key = "api/issues@limit=100.json"
		}
		write(key, obj{"issues": page, "total": len(sorted), "created_by_user_id": ""})
	}
	var prs []obj
	usage := map[string]int{}
	for _, is := range issues {
		base := "api/issues/" + is.iid()
		if len(is.cs) > 0 {
			write(base+"/comments.json", is.cs)
		}
		write(base+"/timeline.json", is.tl)
		for _, l := range is.labels {
			usage[l]++
		}
		if len(is.tasks) > 0 {
			runs := make([]obj, len(is.tasks))
			for i, t := range is.tasks {
				runs[len(runs)-1-i] = t
			}
			write(base+"/task-runs.json", runs)
			var active []obj
			in, outT, cr, cw := 0, 0, 0, 0
			for _, t := range is.tasks {
				if t["status"] == "running" {
					active = append(active, t)
				}
				u := t["usage"].([]any)[0].(obj)
				in += u["input_tokens"].(int)
				outT += u["output_tokens"].(int)
				cr += u["cache_read_tokens"].(int)
				cw += u["cache_write_tokens"].(int)
			}
			if active != nil {
				write(base+"/active-task.json", obj{"tasks": active})
			}
			if is.special { // the generic issues answer "no usage recorded" (keeps the fixture small)
				write(base+"/usage.json", obj{"total_input_tokens": in, "total_output_tokens": outT, "total_cache_read_tokens": cr,
					"total_cache_write_tokens": cw, "cost_usd_ticks": 0, "task_count": len(is.tasks), "terminal_task_count": len(is.tasks) - len(active),
					"metered_task_count": len(is.tasks), "unreported_task_count": 0})
			}
		}
		if is.prObj != nil {
			write(base+"/pull-requests.json", obj{"pull_requests": []obj{is.prObj}, "auto_complete": obj{"state": "none", "pull_request_ids": []any{},
				"issue_disabled": false, "workspace_enabled": true, "target_status": "done"}})
			p := is.prObj
			prs = append(prs, obj{"issue_id": is.iid(), "id": p["id"], "provider": "github", "repo_owner": p["repo_owner"], "repo_name": p["repo_name"],
				"number": p["number"], "title": p["title"], "state": p["state"], "html_url": p["html_url"]})
		}
		if is.key == "onboarding" || is.parent == "onboarding" {
			var subs []obj
			for _, k := range uniq(is.creator, is.assignee, "maya") {
				if k == "" || who(k).agent {
					continue
				}
				reason := "subscribed"
				switch k {
				case is.creator:
					reason = "creator"
				case is.assignee:
					reason = "assignee"
				}
				subs = append(subs, obj{"issue_id": is.iid(), "user_type": "member", "user_id": uid(k), "reason": reason,
					"created_at": ts(is.created), "delivery": "all"})
			}
			write(base+"/subscribers.json", subs)
		}
	}
	write("api/issues/pull-requests.json", obj{"pull_requests": prs})
	var labels []obj
	for _, l := range labelDefs {
		o := labelObj(l.name)
		o["usage_count"] = usage[l.name]
		labels = append(labels, o)
	}
	write("api/labels@resource_type=issue.json", obj{"labels": labels, "total": len(labels)})
	write("api/issues/unread.json", obj{"items": []obj{
		{"issue_id": iss("onboarding").iid(), "outcome": "completed", "created_at": ts(ago(2 * time.Hour))},
		{"issue_id": iss("export").iid(), "outcome": "failed", "created_at": ts(ago(35 * time.Minute))},
		{"issue_id": iss("deeplink").iid(), "outcome": "running", "created_at": ts(ago(32 * time.Minute))},
		{"issue_id": iss("ob-checklist").iid(), "outcome": "completed", "created_at": ts(ago(5 * time.Hour))},
	}, "next_cursor": nil})
	var sub []any
	for _, k := range []string{"onboarding", "ob-checklist", "export", "pg16", "tls", "pricing", "interviews"} {
		sub = append(sub, iss(k).iid())
	}
	write("api/issues/subscribed.json", obj{"issue_ids": sub})
}

func uniq(xs ...string) []string {
	var out []string
	for _, x := range xs {
		dup := false
		for _, o := range out {
			dup = dup || o == x
		}
		if !dup {
			out = append(out, x)
		}
	}
	return out
}

func writeProjects() {
	var list []obj
	for _, p := range projects {
		lt, lid := actor(p.lead)
		var start, due any
		if p.start != nil {
			start = dayOff(*p.start)
		}
		if p.due != nil {
			due = dayOff(*p.due)
		}
		var mine []*issue
		for _, is := range issues {
			if is.project == p.key {
				mine = append(mine, is)
			}
		}
		last := ago(p.created)
		for _, is := range mine {
			if is.last.After(last) {
				last = is.last
			}
		}
		o := obj{"id": projectID(p.key), "workspace_id": ws, "title": p.title, "description": p.desc, "icon": p.icon, "status": p.status,
			"priority": p.priority, "lead_type": lt, "lead_id": lid, "creator_type": "member", "creator_id": uid("maya"), "start_date": start,
			"due_date": due, "created_at": ts(ago(p.created)), "updated_at": ts(ago(p.created - day)), "last_activity_at": ts(last),
			"resource_count": 1, "workflow_id": nil, "visibility": "workspace", "archived_at": nil, "archived_by_type": nil, "archived_by_id": nil}
		list = append(list, o)
		base := "api/projects/" + projectID(p.key).(string)
		write(base+".json", o)
		// Burn-up history for the last 30 days.
		var hist []obj
		for d := 29; d >= 0; d-- {
			end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC).AddDate(0, 0, -d)
			scope, started, completed := 0, 0, 0
			for _, is := range mine {
				if is.created.After(end) || (is.status == "cancelled" && !is.statusAt.After(end)) {
					continue
				}
				scope++
				switch {
				case is.status == "done" && !is.statusAt.After(end):
					completed++
				case (is.status == "in_progress" || is.status == "in_review" || is.status == "blocked") && !is.statusAt.After(end):
					started++
				}
			}
			hist = append(hist, obj{"date": date(end), "scope": scope, "started": started, "completed": completed})
		}
		write(base+"/progress.json", obj{"history": hist, "forecast": nil})
		var entries []obj
		for _, is := range mine {
			for _, e := range is.tl {
				if e["type"] != "activity" {
					continue
				}
				entries = append(entries, obj{"id": e["id"], "issue_id": is.iid(), "issue_identifier": is.ident(), "issue_title": is.title,
					"issue_status": is.status, "actor_type": e["actor_type"], "actor_id": e["actor_id"], "action": e["action"],
					"details": e["details"], "created_at": e["created_at"]})
			}
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i]["created_at"].(string) > entries[j]["created_at"].(string) })
		write(base+"/activity.json", obj{"entries": entries[:min(40, len(entries))], "next_cursor": nil})
		write(base+"/resources.json", obj{"resources": []obj{{"id": id("resource:" + p.key), "project_id": projectID(p.key), "resource_type": "github_repo",
			"resource_ref": obj{"url": "https://github.com/" + stacks[p.key].repo, "ref": "main"}, "label": nil, "position": 0, "created_at": ts(ago(p.created))}}, "total": 1})
		var members []obj
		for _, k := range humans {
			if k != p.lead && !(k == "maya") && !strings.Contains(map[string]string{"web": "priya sam", "mobile": "sam", "platform": "tomas", "billing": "tomas", "docs": ""}[p.key], k) {
				continue
			}
			members = append(members, obj{"project_id": projectID(p.key), "user_id": uid(k), "name": name(k), "email": "", "avatar_url": nil,
				"added_by": uid("maya"), "created_at": ts(ago(p.created)), "workspace_role": who(k).role})
		}
		write(base+"/members.json", obj{"members": members, "total": len(members), "manager_id": lid})
	}
	write("api/projects.json", obj{"projects": list, "total": len(list), "has_more": false})
	write("api/projects@include_archived=true.json", obj{"projects": list, "total": len(list), "has_more": false})
}

// ---- agents, runtimes, squads ----

func writeAgents() {
	type ag struct {
		key, desc, avatar, owner, instructions, rtName, launch, host, version string
		conc                                                                  int
	}
	defs := []ag{
		{key: "atlas", desc: "Coding agent: features, fixes and reviews across all repos", avatar: "emoji:🧭", owner: "maya", conc: 4,
			instructions: "You are Atlas, Northwind's coding agent.\n\n- Read the issue and its thread before you change anything.\n- Work on a branch named after the issue and open a pull request.\n- Run the tests; say what you could not verify.\n- Move the issue to In Review when the PR is up, and ask in a comment when a decision is needed.",
			rtName:       "Claude Code (build-01)", launch: "claude -p --output-format stream-json", host: "build-01", version: "claude/2.3.0"},
		{key: "pixel", desc: "Design and QA agent: copy, illustrations, accessibility checks", avatar: "emoji:🎨", owner: "priya", conc: 2,
			instructions: "You are Pixel, Northwind's design and QA agent. Keep copy short and friendly, follow the design system, and attach before/after screenshots.",
			rtName:       "Codex (design-mac)", launch: "codex exec --json", host: "design-mac", version: "codex/0.58.0"},
	}
	working := map[string]bool{}
	for _, t := range allTasks {
		if t.status == "running" {
			working[t.agent] = true
		}
	}
	var agents, runtimes []obj
	for _, d := range defs {
		p := who(d.key)
		status := "idle"
		if working[d.key] {
			status = "working"
		}
		agents = append(agents, obj{"id": uid(d.key), "workspace_id": ws, "runtime_id": id("runtime:" + d.key), "runtime_bound": true, "runtime_mode": "local",
			"runtime_config": obj{}, "name": p.name, "description": d.desc, "instructions": d.instructions, "conversation_starters": []any{"What is in review right now?", "Summarise yesterday's merged PRs"},
			"avatar_url": d.avatar, "visibility": "workspace", "permission_mode": "public_to", "invocation_targets": []any{obj{"target_type": "workspace", "target_id": ws}},
			"status": status, "max_concurrent_tasks": d.conc, "model": model(d.key), "thinking_level": "", "service_tier": "", "owner_id": uid(d.owner),
			"skills": []any{}, "disabled_runtime_skills": []any{}, "custom_args": []any{}, "custom_env_key_count": 0, "has_custom_env": false,
			"mcp_config": nil, "mcp_config_redacted": false, "created_at": ts(ago(p.joined)), "updated_at": ts(ago(time.Hour)), "archived_at": nil, "archived_by": nil})
		runtimes = append(runtimes, obj{"id": id("runtime:" + d.key), "workspace_id": ws, "daemon_id": id("daemon:" + d.host), "name": d.rtName, "custom_name": nil,
			"runtime_mode": "local", "provider": provider(d.key), "launch_header": d.launch, "status": "online", "device_info": d.host + " · " + d.version,
			"metadata": obj{"version": d.version, "cli_version": "0.13.0", "launched_by": "", "capabilities": []any{"skill-bundles-v1", "local-worktree-v1", "rpc-v1"}},
			"owner_id": uid(d.owner), "profile_id": nil, "visibility": "public", "shared_with": []any{}, "max_concurrent_tasks": nil,
			"last_seen_at": ts(ago(20 * time.Second)), "created_at": ts(ago(p.joined)), "updated_at": ts(ago(20 * time.Second))})
	}
	write("api/agents.json", agents)
	write("api/runtimes.json", runtimes)

	type member struct{ typ, key, role string }
	squads := []struct {
		key, name, desc, handoff, leader, creator string
		created                                   time.Duration
		members                                   []member
	}{
		{"release", "Release crew", "Ships releases: Atlas builds, Pixel checks, Maya signs off.", "leader", "atlas", "maya", 50 * day,
			[]member{{"agent", "atlas", "leader"}, {"agent", "pixel", "qa"}, {"member", "maya", "reviewer"}}},
		{"oncall", "Platform on-call", "Keeps the API and workers healthy; first responder for alerts.", "direct", "atlas", "tomas", 40 * day,
			[]member{{"agent", "atlas", "leader"}, {"member", "tomas", "on-call"}, {"member", "sam", "backup"}}},
	}
	var list []obj
	for _, s := range squads {
		sid := id("squad:" + s.key)
		var preview, rows []any
		for j, mb := range s.members {
			preview = append(preview, obj{"member_type": mb.typ, "member_id": uid(mb.key), "role": mb.role})
			rows = append(rows, obj{"id": id(fmt.Sprintf("squadmember:%s:%d", s.key, j)), "squad_id": sid, "member_type": mb.typ, "member_id": uid(mb.key),
				"role": mb.role, "created_at": ts(ago(s.created - time.Duration(j)*time.Minute))})
		}
		list = append(list, obj{"id": sid, "workspace_id": ws, "name": s.name, "description": s.desc, "instructions": "", "handoff_mode": s.handoff,
			"avatar_url": nil, "leader_id": uid(s.leader), "creator_id": uid(s.creator), "created_at": ts(ago(s.created)), "updated_at": ts(ago(s.created - time.Hour)),
			"archived_at": nil, "archived_by": nil, "member_count": len(s.members), "member_preview": preview})
		write("api/squads/"+sid+"/members.json", rows)
	}
	write("api/squads.json", list)
}

// writeTasks writes the workspace-wide task views: the snapshot (running plus recent tasks), who is
// working on what, run counts and the 30-day activity buckets.
func writeTasks() {
	sorted := append([]*taskRec{}, allTasks...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].created.After(sorted[j].created) })
	var snap []obj
	recent := 0
	running := map[string][]any{}
	for _, t := range sorted {
		if t.status == "running" {
			snap = append(snap, t.o)
			if iid, _ := t.o["issue_id"].(string); iid != "" {
				running[t.agent] = append(running[t.agent], iid)
			}
			continue
		}
		if recent < 30 {
			snap = append(snap, t.o)
			recent++
		}
	}
	write("api/agent-task-snapshot.json", snap)
	var wa []obj
	for _, k := range []string{"atlas", "pixel"} {
		if ids := running[k]; len(ids) > 0 {
			wa = append(wa, obj{"id": uid(k), "name": name(k), "avatar_url": map[string]string{"atlas": "emoji:🧭", "pixel": "emoji:🎨"}[k],
				"running_task_count": len(ids), "issue_ids": ids})
		}
	}
	write("api/working-agents@type=issue.json", wa)
	var counts, buckets []obj
	for _, k := range []string{"atlas", "pixel"} {
		n := 0
		type b struct{ total, failed, completed int }
		days := map[string]*b{}
		for _, t := range allTasks {
			if t.agent != k {
				continue
			}
			n++
			if now.Sub(t.created) > 30*day {
				continue
			}
			d := date(t.created)
			if days[d] == nil {
				days[d] = &b{}
			}
			days[d].total++
			switch t.status {
			case "failed":
				days[d].failed++
			case "completed":
				days[d].completed++
			}
		}
		counts = append(counts, obj{"agent_id": uid(k), "run_count": n})
		for d := 29; d >= 0; d-- {
			key := dayOff(-d)
			x := days[key]
			if x == nil {
				continue
			}
			buckets = append(buckets, obj{"agent_id": uid(k), "bucket_at": key + "T00:00:00Z", "task_count": x.total, "failed_count": x.failed,
				"completed_count": x.completed, "cancelled_count": 0, "duration_ms": float64(x.total) * 14.5 * 60000, "duration_count": x.total})
		}
	}
	write("api/agent-run-counts.json", counts)
	write("api/agent-activity-30d.json", buckets)
}
