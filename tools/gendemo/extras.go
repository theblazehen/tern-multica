package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---- autopilots ----

type autopilot struct {
	row  obj
	runs []obj
}

// webhookToken is deliberately low-entropy: obviously fake, and secret scanners leave it alone.
const webhookToken = "awt_0000000000000000demo0000000000000000"

func writeAutopilots() map[string]autopilot {
	type run struct {
		status, src, reason string
		at                  time.Time
		dur                 time.Duration
		is                  *issue
	}
	type ap struct {
		key, title, desc, status, mode, project, assignee string // assignee: agent key or "squad:<key>"
		kinds                                             []string
		cron, tz                                          string
		next                                              time.Time
		paused                                            time.Duration
		runs                                              []run // newest first
	}
	// Triage: one webhook run per triage issue, plus a failed delivery.
	var triage []run
	for i := range triageTitles {
		is := iss(fmt.Sprintf("triage%d", i))
		triage = append(triage, run{status: "completed", src: "webhook", at: is.created.Add(-5 * time.Second), dur: is.runs[0].dur, is: is})
		if i == 4 {
			triage = append(triage, run{status: "failed", src: "webhook", reason: "GitHub API returned 502 while fetching the issue", at: is.created.Add(-7 * time.Hour), dur: 40 * time.Second})
		}
	}
	// Nightly dependency check: daily at 03:00 UTC, run only.
	var nightly []run
	last := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, time.UTC)
	for i := range 30 {
		st, reason := "completed", ""
		switch i {
		case 6:
			st, reason = "failed", "go: downloading modules: proxy.golang.org: i/o timeout"
		case 13:
			st, reason = "failed", "task timed out after 30m0s"
		case 20:
			st, reason = "skipped", "previous run is still active"
		}
		nightly = append(nightly, run{status: st, src: "schedule", reason: reason, at: last.AddDate(0, 0, -i), dur: time.Duration(6+(i*5)%9) * time.Minute})
	}
	// Weekly changelog: Mondays 09:00 Berlin; the three newest runs failed and paused it.
	var weekly []run
	mon := prevMonday(8)
	reasons := []string{"runtime went offline mid-run", "agent exited with status 1", "github API returned 401: Bad credentials"}
	for i := range 8 {
		r := run{status: "completed", src: "schedule", at: mon.AddDate(0, 0, -7*i), dur: 12 * time.Minute}
		if i < 3 {
			r.status, r.reason, r.dur = "failed", reasons[i], time.Duration(2+i)*time.Minute
		} else {
			r.is = iss(fmt.Sprintf("changelog%d", i))
		}
		if i == 2 {
			r.src = "api"
		}
		weekly = append(weekly, r)
	}
	defs := []ap{
		{key: "triage", title: "Triage new issues", status: "active", mode: "create_issue", assignee: "atlas", kinds: []string{"webhook"},
			desc: "A new GitHub issue arrived (payload below). Check for duplicates in Northwind, label it, set a priority and assign an owner. Close it as a duplicate when one exists, and say which.", runs: triage},
		{key: "deps", title: "Nightly dependency check", status: "active", mode: "run_only", project: "platform", assignee: "atlas", kinds: []string{"schedule"},
			cron: "0 3 * * *", tz: "UTC", next: last.AddDate(0, 0, 1),
			desc: "Check every repository for outdated or vulnerable dependencies. Open one PR per repository for patch updates; file an issue for anything major.", runs: nightly},
		{key: "changelog", title: "Weekly changelog draft", status: "paused", mode: "create_issue", project: "docs", assignee: "squad:release", kinds: []string{"schedule", "api"},
			cron: "0 9 * * 1", tz: "Europe/Berlin", paused: now.Sub(mon) - 30*time.Minute,
			desc: "Draft the changelog from last week's merged pull requests, grouped by area, and ask Maya to approve it.", runs: weekly},
	}
	out := map[string]autopilot{}
	var rows []obj
	for _, a := range defs {
		aid := id("autopilot:" + a.key)
		var trig []string
		for _, k := range a.kinds {
			trig = append(trig, id("trigger:"+a.key+":"+k))
		}
		var runs []obj
		for i, r := range a.runs {
			tid := trig[0]
			if r.src != a.kinds[0] {
				tid = trig[1]
			}
			o := obj{"id": id(fmt.Sprintf("aprun:%s:%d", a.key, i)), "autopilot_id": aid, "trigger_id": tid, "source": r.src, "status": r.status,
				"issue_id": nil, "task_id": nil, "triggered_at": ts(r.at), "completed_at": ts(r.at.Add(r.dur)), "failure_reason": nil,
				"trigger_payload": nil, "result": nil, "created_at": ts(r.at)}
			switch {
			case r.status == "skipped":
				o["reason_code"], o["failure_reason"], o["completed_at"] = "already_active", r.reason, ts(r.at)
			case r.is != nil:
				o["issue_id"], o["task_id"] = r.is.iid(), r.is.tasks[0]["id"]
			default:
				t := &taskRec{agent: "atlas", created: r.at, status: r.status, o: obj{"id": id(fmt.Sprintf("aptask:%s:%d", a.key, i)), "agent_id": uid("atlas"),
					"runtime_id": id("runtime:atlas"), "issue_id": "", "workspace_id": ws, "status": r.status, "priority": 0, "dispatched_at": ts(r.at),
					"started_at": ts(r.at), "completed_at": ts(r.at.Add(r.dur)), "result": nil, "error": nil, "attempt": 1, "max_attempts": 1,
					"created_at": ts(r.at), "kind": "autopilot", "trigger_summary": "Autopilot: " + a.title, "attribution": obj{"source": "autopilot", "precise": true},
					"usage": []any{obj{"provider": "claude", "model": model("atlas"), "input_tokens": 300, "output_tokens": 6000, "cache_read_tokens": 250000, "cache_write_tokens": 30000}}}}
				if r.status == "failed" {
					t.o["error"], t.o["failure_reason"] = r.reason, "agent_error"
				} else {
					t.o["result"] = obj{"output": "Opened 3 patch-update PRs; nothing major."}
				}
				allTasks = append(allTasks, t)
				o["task_id"] = t.o["id"]
			}
			if r.status == "failed" {
				o["failure_reason"] = r.reason
			}
			runs = append(runs, o)
		}
		sort.SliceStable(runs, func(i, j int) bool { return runs[i]["triggered_at"].(string) > runs[j]["triggered_at"].(string) })
		oldest, _ := time.Parse(time.RFC3339, runs[len(runs)-1]["triggered_at"].(string))
		created := ts(oldest.Add(-26 * time.Hour))
		var next any
		if a.status == "active" && !a.next.IsZero() {
			next = ts(a.next)
		}
		var triggers []any
		for i, k := range a.kinds {
			var fired any
			for _, r := range runs {
				if r["trigger_id"] == trig[i] {
					fired = r["triggered_at"]
					break
				}
			}
			tr := obj{"id": trig[i], "autopilot_id": aid, "kind": k, "enabled": true, "cron_expression": nil, "timezone": nil, "next_run_at": nil,
				"webhook_token": nil, "webhook_path": nil, "webhook_url": nil, "provider": nil, "has_signing_secret": false, "signing_secret_hint": nil,
				"label": nil, "last_fired_at": fired, "created_at": created, "updated_at": created}
			switch k {
			case "schedule":
				tr["cron_expression"], tr["timezone"], tr["next_run_at"] = a.cron, a.tz, next
			case "webhook":
				path := "/api/webhooks/autopilots/" + webhookToken
				tr["webhook_token"], tr["webhook_path"], tr["webhook_url"], tr["provider"] = webhookToken, path, "https://"+server+path, "github"
				tr["has_signing_secret"], tr["signing_secret_hint"], tr["label"] = true, "9f3c", "GitHub issues"
				tr["event_filters"] = []any{obj{"event": "issues", "actions": []any{"opened", "reopened"},
					"conditions": []any{obj{"path": "sender.login", "op": "not_equals", "value": "northwind-bot"}}}}
			case "api":
				tr["label"] = "Release script"
			}
			triggers = append(triggers, tr)
		}
		atype, assignee := "agent", ""
		if sq, ok := strings.CutPrefix(a.assignee, "squad:"); ok {
			atype, assignee = "squad", id("squad:"+sq)
		} else {
			assignee = uid(a.assignee)
		}
		var tmpl any
		if a.mode == "create_issue" {
			tmpl = a.title + " ({{date}})"
		}
		updated := runs[0]["triggered_at"]
		if a.status == "paused" {
			updated = ts(ago(a.paused))
		}
		subs := []any{obj{"user_type": "member", "user_id": uid("maya"), "created_at": created}}
		row := obj{"id": aid, "workspace_id": ws, "title": a.title, "description": a.desc, "project_id": projectID(a.project), "assignee_type": atype,
			"assignee_id": assignee, "status": a.status, "pause_reason": nil, "execution_mode": a.mode, "issue_title_template": tmpl,
			"created_by_type": "member", "created_by_id": uid("maya"), "last_run_at": runs[0]["triggered_at"], "created_at": created,
			"updated_at": updated, "trigger_kinds": a.kinds, "next_run_at": next, "last_run_status": runs[0]["status"], "subscribers": subs, "can_write": true}
		rows = append(rows, row)
		// The detail response carries no trigger_kinds, next_run_at or last_run_status (the list does).
		detail := obj{}
		for k, v := range row {
			if k != "trigger_kinds" && k != "next_run_at" && k != "last_run_status" {
				detail[k] = v
			}
		}
		detail["can_manage_access"] = true
		write("api/autopilots/"+aid+".json", obj{"autopilot": detail, "triggers": triggers, "collaborators": []any{}})
		write("api/autopilots/"+aid+"/runs.json", obj{"runs": runs, "total": len(runs)})
		out[a.key] = autopilot{row, runs}
	}
	write("api/autopilots.json", obj{"autopilots": rows, "total": len(rows)})
	return out
}

// ---- inbox ----

func writeInbox(aps map[string]autopilot) {
	type note struct {
		key, typ, sev, issue, actor, body string
		title                             string // issue-less items only
		age                               time.Duration
		read, archived                    bool
		snooze                            time.Duration
		details                           obj
	}
	cl := aps["changelog"]
	recent := cl.runs[:min(5, len(cl.runs))]
	failed := 0
	for _, r := range recent {
		if r["status"] == "failed" {
			failed++
		}
	}
	notes := []note{
		{key: "42-review", typ: "review_requested", sev: "action_required", issue: "onboarding", actor: "atlas", body: "Atlas moved this to In Review and opened #512.", age: 2 * time.Hour},
		{key: "42-done", typ: "task_completed", sev: "info", issue: "onboarding", actor: "atlas", body: "Run completed in 24 minutes.", age: 2*time.Hour + time.Minute},
		{key: "42-react", typ: "reaction_added", sev: "info", issue: "onboarding", actor: "priya", body: "Priya reacted to Atlas's comment.", age: 100 * time.Minute, read: true, details: obj{"emoji": "👀"}},
		{key: "export-run", typ: "task_failed", sev: "action_required", issue: "export", actor: "atlas", body: "Run failed: permission denied for schema finance.", age: 35 * time.Minute},
		{key: "export-comment", typ: "new_comment", sev: "info", issue: "export", actor: "atlas", body: "The run failed: the export role has no access to the finance schema.", age: 34 * time.Minute},
		{key: "export-priority", typ: "priority_changed", sev: "info", issue: "export", actor: "tomas", body: "Priority set to Urgent.", age: 45 * time.Minute, read: true, details: obj{"to": "urgent"}},
		{key: "checklist-mention", typ: "mentioned", sev: "attention", issue: "ob-checklist", actor: "atlas", body: "@Maya should finished steps collapse, or stay visible with a check mark?", age: 5 * time.Hour},
		{key: "checklist-review", typ: "review_requested", sev: "action_required", issue: "ob-checklist", actor: "atlas", body: "Atlas opened a PR and asked for review.", age: 5*time.Hour + time.Minute, read: true},
		{key: "copy-assign", typ: "issue_assigned", sev: "info", issue: "copydeck", actor: "priya", body: "Priya assigned this to you.", age: 20 * time.Hour},
		{key: "copy-due", typ: "due_date_changed", sev: "attention", issue: "copydeck", actor: "priya", body: "Due date set to today.", age: 19 * time.Hour, details: obj{"to": dayOff(0)}},
		{key: "tls-due", typ: "due_date_changed", sev: "attention", issue: "tls", actor: "tomas", body: "This was due yesterday.", age: 14 * time.Hour, details: obj{"to": dayOff(-1)}},
		{key: "deeplink-status", typ: "status_changed", sev: "info", issue: "deeplink", actor: "atlas", body: "Todo → In Progress", age: 32 * time.Minute, read: true, details: obj{"to": "in_progress"}},
		{key: "deeplink-assign", typ: "assignee_changed", sev: "info", issue: "deeplink", actor: "sam", body: "Sam assigned this to Atlas.", age: 33 * time.Minute, read: true,
			details: obj{"new_assignee_type": "agent", "new_assignee_id": uid("atlas")}},
		{key: "pricing-comment", typ: "new_comment", sev: "info", issue: "pricing", actor: "atlas", body: "The lint check fails on an unrelated file. Fix it here or separately?", age: 26 * time.Hour},
		{key: "ratelimit-review", typ: "review_requested", sev: "action_required", issue: "ratelimit", actor: "tomas", body: "Tomas asked for your review.", age: 3 * 24 * time.Hour, snooze: 2 * time.Hour},
		{key: "pg16-blocked", typ: "agent_blocked", sev: "attention", issue: "pg16", actor: "atlas", body: "Atlas is blocked: the replica load test has to finish first.", age: 6 * 24 * time.Hour, read: true, archived: true},
		{key: "pg16-run", typ: "task_failed", sev: "action_required", issue: "pg16", actor: "atlas", body: "Run failed: pg_upgrade pre-flight check.", age: 6*24*time.Hour + 5*time.Minute, read: true, archived: true},
		{key: "darkmode-review", typ: "review_requested", sev: "action_required", issue: "darkmode", actor: "pixel", body: "Waiting for review for 9 days.", age: 9 * 24 * time.Hour, read: true, archived: true},
		{key: "42-children", typ: "children_done", sev: "info", issue: "onboarding", actor: "system", body: "Every stage 1 sub-issue is done; stage 2 can start.", age: 47 * 24 * time.Hour, read: true, details: obj{"stage": 1}},
		{key: "interviews-comment", typ: "new_comment", sev: "info", issue: "interviews", actor: "tomas", body: "Can you add the proration question to the next call?", age: 6 * time.Hour},
		{key: "launch-done", typ: "status_changed", sev: "info", issue: "launchlist", actor: "maya", body: "In Progress → Done", age: 4 * 24 * time.Hour, read: true, archived: true, details: obj{"to": "done"}},
		{key: "applepay-snooze", typ: "new_comment", sev: "info", issue: "applepay", actor: "sam", body: "Blocked until card tokenisation moves to the new SDK.", age: 2 * 24 * time.Hour, snooze: 20 * time.Hour},
		{key: "roadmap-snooze", typ: "due_date_changed", sev: "attention", issue: "roadmap", actor: "maya", body: "Due date set.", age: 2 * 24 * time.Hour, snooze: 3 * 24 * time.Hour, details: obj{"to": dayOff(5)}},
		{key: "quick-done", typ: "quick_create_done", sev: "info", issue: "triage0", actor: "atlas", body: "Created " + iss("triage0").ident() + " from a GitHub issue.", age: 19 * time.Minute,
			details: obj{"identifier": iss("triage0").ident()}},
		{key: "quick-failed", typ: "quick_create_failed", sev: "attention", actor: "atlas", title: "Quick create failed", body: "Could not create an issue from \"follow up with Kestrel Labs about PO numbers\".",
			age: 4 * time.Hour, details: obj{"error": "agent exited before creating the issue: the model returned no tool call"}},
		{key: "ap-paused", typ: "autopilot_paused", sev: "attention", actor: "system", title: cl.row["title"].(string),
			body: fmt.Sprintf("Paused automatically: %d of the last %d runs failed.", failed, len(recent)), age: 3*24*time.Hour + 5*time.Hour,
			details: obj{"autopilot_id": cl.row["id"], "autopilot_title": cl.row["title"], "failed_runs": failed, "total_runs": len(recent),
				"fail_pct": 100 * failed / len(recent), "lookback_seconds": 604800 * 5, "threshold_min_runs": 3, "threshold_fail_ratio": 0.5, "reason": "auto_paused_high_failure_rate"}},
		{key: "project-joined", typ: "project_owner_joined", sev: "info", actor: "tomas", title: "Billing",
			body: "Tomas Berg is a workspace admin and added themselves to this project.", age: 26 * time.Hour, read: true,
			details: obj{"project_id": projectID("billing"), "project_title": "Billing", "joined_by": "Tomas Berg"}},
	}
	var items []obj
	for _, n := range notes {
		atype, aid := actor(n.actor)
		details := n.details
		if details == nil {
			details = obj{}
		}
		it := obj{"id": id("inbox:" + n.key), "workspace_id": ws, "recipient_type": "member", "recipient_id": uid("maya"), "type": n.typ,
			"severity": n.sev, "issue_id": nil, "issue_identifier": nil, "title": n.title, "body": mentions(n.body), "read": n.read, "archived": n.archived,
			"created_at": ts(ago(n.age)), "issue_status": nil, "issue_priority": nil, "issue_project_id": nil, "issue_assignee_type": nil,
			"issue_assignee_id": nil, "issue_due_date": nil, "issue_label_ids": []any{}, "actor_type": atype, "actor_id": aid, "details": details,
			"snoozed_until": nil, "snoozed_at": nil}
		if n.issue != "" {
			is := iss(n.issue)
			p := pageObj(is)
			lids := []any{}
			for _, l := range is.labels {
				lids = append(lids, id("label:"+l))
			}
			for k, v := range (obj{"issue_id": is.iid(), "issue_identifier": is.ident(), "title": is.title, "issue_status": is.status,
				"issue_priority": is.priority, "issue_project_id": projectID(is.project), "issue_assignee_type": p["assignee_type"],
				"issue_assignee_id": p["assignee_id"], "issue_due_date": p["due_date"], "issue_label_ids": lids}) {
				it[k] = v
			}
		}
		if n.snooze > 0 {
			it["snoozed_until"], it["snoozed_at"] = ts(now.Add(n.snooze)), ts(ago(n.age/2))
		}
		items = append(items, it)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i]["created_at"].(string) > items[j]["created_at"].(string) })
	write("api/inbox.json", items)
}

// ---- chat ----

func chatTranscript(tid string, from, to time.Time, reply, kind, fail, tool, toolOut string) []obj {
	step := func(n int) string { return tsn(from.Add(to.Sub(from) * time.Duration(n) / 6)) }
	msgs := []obj{
		{"task_id": tid, "seq": 1, "type": "thinking", "content": "Check the workspace before answering instead of guessing.", "created_at": step(1)},
		{"task_id": tid, "seq": 2, "type": "tool_use", "tool": "bash", "call_id": "call_1", "input": obj{"command": tool}, "created_at": step(2)},
		{"task_id": tid, "seq": 3, "type": "tool_result", "tool": "bash", "call_id": "call_1", "output": toolOut, "output_truncated": false, "created_at": step(3)},
	}
	switch {
	case fail != "":
		msgs = append(msgs, obj{"task_id": tid, "seq": 4, "type": "error", "content": reply, "created_at": step(5)})
	case kind == "no_response":
		msgs = append(msgs, obj{"task_id": tid, "seq": 4, "type": "thinking", "content": "Wakeup check: last night's run passed and nothing needs attention, so no reply.", "created_at": step(5)})
	default:
		msgs = append(msgs, obj{"task_id": tid, "seq": 4, "type": "text", "content": reply, "created_at": step(5)})
	}
	return msgs
}

// inflightTranscript is the partial trace of the chat turn that is still running; the replay
// reveals it one message at a time, like a live stream.
func inflightTranscript(tid string, from time.Time) []obj {
	step := func(n int) string { return tsn(from.Add(time.Duration(n) * 15 * time.Second)) }
	return []obj{
		{"task_id": tid, "seq": 1, "type": "thinking", "content": "Every item needs its issue link. List the merged PRs first, then map branches to issues.", "created_at": step(1)},
		{"task_id": tid, "seq": 2, "type": "tool_use", "tool": "bash", "call_id": "call_1",
			"input": obj{"command": "gh pr list --repo northwind-demo/web --state merged --search 'merged:>=2026-11-01' --json number,title,headRefName"}, "created_at": step(2)},
		{"task_id": tid, "seq": 3, "type": "tool_result", "tool": "bash", "call_id": "call_1",
			"output":           "[{\"number\":498,\"title\":\"Onboarding: seed a sample project\",\"headRefName\":\"nw-260-onboarding-seed\"},{\"number\":503,\"title\":\"Pricing table columns at 1024 px\",\"headRefName\":\"nw-188-pricing-columns\"}]",
			"output_truncated": false, "created_at": step(3)},
		{"task_id": tid, "seq": 4, "type": "text", "content": "Found 27 merged PRs across web, mobile and platform. Mapping each branch to its issue now.", "created_at": step(4)},
		{"task_id": tid, "seq": 5, "type": "tool_use", "tool": "read", "call_id": "call_2", "input": obj{"path": "content/changelog/2026-11.mdx"}, "created_at": step(5)},
		{"task_id": tid, "seq": 6, "type": "tool_result", "tool": "read", "call_id": "call_2",
			"output": "## November 2026\n\n### Onboarding\n- Sample project on first login\n\n### Billing\n- Invoices page with PDFs", "output_truncated": false, "created_at": step(6)},
		{"task_id": tid, "seq": 7, "type": "thinking", "content": "Two PRs have no linked issue; list them under \"Other\" instead of guessing.", "created_at": step(7)},
		{"task_id": tid, "seq": 8, "type": "tool_use", "tool": "write", "call_id": "call_3", "input": obj{"path": "content/changelog/2026-12.mdx"}, "created_at": step(8)},
	}
}

func writeChat() {
	type msg struct {
		role, content string
		age           time.Duration
		kind, fail    string
	}
	u := func(c string, age time.Duration) msg { return msg{role: "user", content: c, age: age} }
	a := func(c string, age time.Duration) msg { return msg{role: "assistant", content: c, age: age} }
	type session struct {
		key, title, agent string
		pinned, archived  bool
		unread            int
		inflight          bool
		tool, toolOut     string
		msgs              []msg
	}
	ident := func(k string) string { return iss(k).ident() }
	sessions := []session{
		{key: "launch", title: "Plan the v2 onboarding launch", agent: "atlas", pinned: true, unread: 1,
			tool: "multica issue list --parent " + ident("onboarding") + " --output table", toolOut: "6 sub-issues: 3 done, 1 in review, 1 in progress, 1 blocked", msgs: []msg{
				u("What is left before we can turn on onboarding v2 for everyone?", 50*time.Minute),
				a("Three things:\n\n1. **Checklist** ("+ident("ob-checklist")+") is in review, waiting on your call about collapsing finished steps.\n2. **Copy and illustrations** ("+ident("ob-copy")+") — Pixel is on it right now.\n3. **Analytics** ("+ident("ob-analytics")+") is blocked on the checklist.\n\nThe flag rollout itself is ready in "+ident("onboarding")+".", 49*time.Minute),
				u("Can analytics start before the checklist lands?", 20*time.Minute),
				a("Only the event schema. The events hang off the checklist's step ids, so wiring them now means renaming later. I'd write the schema today and wire it after the merge.", 19*time.Minute),
			}},
		{key: "latency", title: "Why is checkout latency up?", agent: "atlas",
			tool: "curl -s $METRICS/api/v1/query --data-urlencode 'query=histogram_quantile(0.95, rate(http_request_seconds_bucket{route=\"/checkout\"}[1h]))'", toolOut: "p95 /checkout: 1.84s (7d ago: 0.62s)", msgs: []msg{
				u("Checkout p95 doubled this week. Any idea why?", 5*time.Hour),
				a("It started with Tuesday's deploy. The new tax lookup calls the provider once per line item:\n\n| Cart size | p95 before | p95 now |\n|---|---|---|\n| 1 item | 0.48 s | 0.71 s |\n| 5 items | 0.62 s | 1.84 s |\n\nBatching the lookup should bring it back:\n\n```go\nrates, err := tax.LookupBatch(ctx, cart.Items)\n```\n\nWant me to open an issue under Billing?", 5*time.Hour-3*time.Minute),
				u("Yes please, high priority.", 5*time.Hour-10*time.Minute),
				a("Opened it and assigned it to myself. I'll post the before/after numbers there.", 5*time.Hour-11*time.Minute),
			}},
		{key: "changelog", title: "Draft the December changelog", agent: "atlas", inflight: true,
			tool: "gh pr list --state merged --limit 50", toolOut: "27 pull requests", msgs: []msg{
				u("Draft the December changelog from the merged PRs.", 26*time.Minute),
				a("First pass grouped by area: onboarding, billing, mobile and platform. Want a known-issues section too?", 24*time.Minute),
				u("Yes, and link every item to its issue.", 3*time.Minute),
			}},
		{key: "flaky", title: "Flaky iOS snapshot tests", agent: "atlas", unread: 1,
			tool: "gh run list --workflow ios.yml --limit 20 --json conclusion", toolOut: "20 runs: 14 success, 6 failure", msgs: []msg{
				u("The iOS snapshot tests failed again on main. Can you look?", 50*time.Minute),
				{role: "assistant", age: 49 * time.Minute, fail: "agent_error",
					content: "Error: xcrun simctl boot failed: Unable to boot the Simulator.\n    launchd failed to respond (code 405)\nagent exited with status 1"},
				u("The simulator host is back, retry please.", 40*time.Minute),
				a("Ran it 10 times: all green. The failures were the simulator host, not the tests. I'll check again after tonight's run.", 37*time.Minute),
				{role: "user", kind: "wakeup", age: 15 * time.Minute},
				{role: "assistant", kind: "no_response", age: 14 * time.Minute},
			}},
		{key: "contrast", title: "Contrast check for the pricing page", agent: "pixel",
			tool: "npx pa11y https://staging.example.com/pricing --reporter json", toolOut: "3 issues: color-contrast (2), link-name (1)", msgs: []msg{
				u("Can you check the new pricing page for contrast problems?", 2*24*time.Hour),
				a("Two failures, both in the plan cards:\n\n- Muted price note: 3.1:1 on white, needs 4.5:1. Use `--fg-muted-strong`.\n- \"Most popular\" badge text: 3.8:1. Darken the badge to `#1d4ed8`.\n\nThe icon-only link to the FAQ also needs an accessible name.", 2*24*time.Hour-4*time.Minute),
			}},
		{key: "pg16", title: "Postgres 16 upgrade plan", agent: "atlas", archived: true,
			tool: "psql -c 'SELECT extname, extversion FROM pg_extension'", toolOut: "plpgsql 1.0\npg_trgm 1.6\ntimescaledb 2.9.3", msgs: []msg{
				u("Plan the Postgres 16 upgrade.", 12*24*time.Hour),
				a("Upgrade the replicas first, fail over, then the old primary. Snapshot before each step. One blocker: the analytics database runs an extension version that 16 does not support, so that one upgrades first.", 12*24*time.Hour-2*time.Minute),
			}},
	}
	kindOf := func(m msg) string {
		if m.kind == "" {
			return "message"
		}
		return m.kind
	}
	failOf := func(m msg) any {
		if m.fail == "" {
			return nil
		}
		return m.fail
	}
	var list []obj
	for _, s := range sessions {
		sid := id("chat:" + s.key)
		taskOf := func(i int) string { return id(fmt.Sprintf("chattask:%s:%d", s.key, i)) }
		var ms []obj
		for i, mm := range s.msgs {
			cm := obj{"id": id(fmt.Sprintf("chatmsg:%s:%d", s.key, i)), "chat_session_id": sid, "role": mm.role, "content": mm.content, "task_id": nil,
				"created_at": ts(ago(mm.age)), "failure_reason": failOf(mm), "elapsed_ms": nil, "message_kind": kindOf(mm), "quick_actions": []any{}}
			switch {
			case mm.role == "user" && (i+1 < len(s.msgs) || s.inflight):
				cm["task_id"] = taskOf(i + 1)
			case mm.role == "assistant":
				tid, asked := taskOf(i), s.msgs[i-1].age
				cm["task_id"], cm["elapsed_ms"] = tid, (asked - mm.age).Milliseconds()
				write("api/tasks/"+tid+"/messages.json", chatTranscript(tid, ago(asked), ago(mm.age), mm.content, mm.kind, mm.fail, s.tool, s.toolOut))
				st := "completed"
				if mm.fail != "" {
					st = "failed"
				}
				allTasks = append(allTasks, &taskRec{agent: s.agent, created: ago(asked), status: st, o: obj{"id": tid, "agent_id": uid(s.agent),
					"runtime_id": id("runtime:" + s.agent), "issue_id": "", "workspace_id": ws, "status": st, "priority": 0, "dispatched_at": ts(ago(asked)),
					"started_at": ts(ago(asked)), "completed_at": ts(ago(mm.age)), "result": nil, "error": failOf(mm), "attempt": 1, "max_attempts": 1,
					"created_at": ts(ago(asked)), "kind": "chat", "chat_session_id": sid, "trigger_summary": s.msgs[i-1].content,
					"attribution": obj{"source": "direct_human", "precise": true, "initiator": obj{"id": uid("maya"), "name": name("maya")}}, "usage": []any{}}})
			}
			if mm.kind == "wakeup" {
				cm["wakeup_id"] = id("wakeup:" + s.key)
			}
			ms = append(ms, cm)
		}
		last := s.msgs[len(s.msgs)-1]
		status := "active"
		if s.archived {
			status = "archived"
		}
		list = append(list, obj{"id": sid, "workspace_id": ws, "agent_id": uid(s.agent), "creator_id": uid("maya"), "project_id": nil, "title": s.title,
			"status": status, "has_unread": s.unread > 0, "unread_count": s.unread,
			"last_message": obj{"content": last.content, "role": last.role, "created_at": ts(ago(last.age)), "failure_reason": failOf(last), "message_kind": kindOf(last)},
			"pinned":       s.pinned, "created_at": ts(ago(s.msgs[0].age)), "updated_at": ts(ago(last.age))})
		write("api/chat/sessions/"+sid+"/messages.json", ms)
		pending := obj{"supports_queue": true, "can_supplement": false}
		if s.inflight {
			tid := taskOf(len(s.msgs))
			pending = obj{"task_id": tid, "status": "running", "created_at": ts(ago(last.age)), "supports_queue": true, "can_supplement": true}
			allTasks = append(allTasks, &taskRec{agent: s.agent, created: ago(last.age), status: "running", o: obj{"id": tid, "agent_id": uid(s.agent),
				"runtime_id": id("runtime:" + s.agent), "issue_id": "", "workspace_id": ws, "status": "running", "priority": 0,
				"dispatched_at": ts(ago(last.age - time.Second)), "started_at": ts(ago(last.age - 2*time.Second)), "completed_at": nil, "result": nil,
				"error": nil, "attempt": 1, "max_attempts": 1, "created_at": ts(ago(last.age)), "kind": "chat", "chat_session_id": sid,
				"trigger_summary": last.content, "attribution": obj{"source": "direct_human", "precise": true, "initiator": obj{"id": uid("maya"), "name": name("maya")}},
				"usage": []any{}}})
			write("api/tasks/"+tid+"/messages.json", inflightTranscript(tid, ago(last.age)))
		}
		write("api/chat/sessions/"+sid+"/pending-task.json", pending)
	}
	write("api/chat/sessions@status=all.json", list)
}

// ---- views, pins, quick actions ----

func writeViewsAndPins() {
	mk := func(key, name, scope string, scopeID, variant any, vis string, query, display obj) obj {
		return obj{"id": id("view:" + key), "workspace_id": ws, "owner_id": uid("maya"), "name": name, "scope_type": scope, "scope_id": scopeID,
			"scope_variant": variant, "visibility": vis, "definition_version": 1, "query": query, "display": display, "revision": 1,
			"created_at": ts(ago(30 * day)), "updated_at": ts(ago(3 * day))}
	}
	review := mk("review", "Waiting on review", "workspace", nil, nil, "workspace",
		obj{"statusFilters": []any{"in_review", "blocked"}}, obj{"viewMode": "list", "grouping": "status", "sortBy": "updated_at", "sortDirection": "asc"})
	views := []obj{
		review,
		mk("agents", "Agent work in flight", "workspace", nil, "agents", "workspace",
			obj{"statusFilters": []any{"in_progress", "in_review", "blocked"}, "assigneeFilters": []any{obj{"type": "agent", "id": uid("atlas")}, obj{"type": "agent", "id": uid("pixel")}}},
			obj{"viewMode": "board", "grouping": "status", "sortBy": "priority", "sortDirection": "asc"}),
		mk("mine", "My open work", "my", nil, "assigned", "private",
			obj{"statusFilters": []any{"done", "cancelled"}, "negatedFilters": []any{"status"}}, obj{"viewMode": "list", "sortBy": "due_date", "sortDirection": "asc"}),
		mk("bugs", "Customer bugs", "workspace", nil, nil, "workspace",
			obj{"labelFilters": []any{id("label:customer-reported")}, "statusFilters": []any{"done", "cancelled"}, "negatedFilters": []any{"status"}},
			obj{"viewMode": "list", "grouping": "priority", "sortBy": "priority", "sortDirection": "asc"}),
		mk("web", "Website relaunch board", "project", projectID("web"), nil, "workspace",
			obj{"labelFilters": []any{}, "dueDateFilters": []any{}}, obj{"viewMode": "board", "grouping": "status", "sortBy": "position", "showSubIssues": true}),
	}
	write("api/issue-views@scope_type=all.json", views)
	pin := func(key, typ string, itemID any, pos float64) obj {
		return obj{"id": id("pin:" + key), "workspace_id": ws, "user_id": uid("maya"), "item_type": typ, "item_id": itemID, "position": pos,
			"created_at": ts(ago(time.Duration(pos) * day))}
	}
	write("api/pins@include=view.json", []obj{
		pin("onboarding", "issue", iss("onboarding").iid(), 1),
		pin("web", "project", projectID("web"), 2),
		pin("review", "view", review["id"], 3),
	})
}

func writeQuickActions() {
	qa := func(key, name, desc, at, aid, target, prompt, vis string, uses int) obj {
		return obj{"id": id("qa:" + key), "workspace_id": ws, "name": name, "description": desc, "assignee_type": at, "assignee_id": aid,
			"prompt": prompt, "visibility": vis, "status": "active", "last_used_at": ts(ago(time.Duration(uses) * time.Hour)), "use_count": uses,
			"created_by_id": uid("maya"), "created_at": ts(ago(40 * day)), "updated_at": ts(ago(40 * day)),
			"target_name": target, "target_public": vis == "public", "target_missing": false}
	}
	write("api/quick-actions.json", obj{"quick_actions": []obj{
		qa("review", "Review this", "Read the diff and leave review comments", "agent", uid("atlas"), "Atlas",
			"Review the linked PR against the issue. Leave concrete comments; do not merge.", "public", 14),
		qa("break", "Break into sub-issues", "Split the work into staged sub-issues", "agent", uid("atlas"), "Atlas",
			"Break this issue into 3-6 sub-issues with stages and blockers. Do not start them.", "public", 6),
		qa("qa", "QA pass", "Check the change on staging and attach screenshots", "agent", uid("pixel"), "Pixel",
			"Test the change on staging at mobile and desktop widths. Attach before/after screenshots and list anything off.", "public", 9),
		qa("summ", "Summarise thread", "Post a short status summary", "agent", uid("atlas"), "Atlas",
			"Summarise the discussion so far in five bullet points.", "private", 3),
		qa("squad", "Ask the release crew", "Hand the issue to the release squad", "squad", id("squad:release"), "Release crew",
			"Take this through review and release.", "public", 2),
	}})
}
