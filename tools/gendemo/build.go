package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

// taskRec is one generated agent task (issue run, autopilot run or chat turn).
type taskRec struct {
	o       obj
	agent   string
	created time.Time
	status  string
}

var allTasks []*taskRec

var prNext = map[string]int{"web": 470, "mobile": 210, "platform": 860, "billing": 140, "docs": 90, "": 30}

func repoOf(is *issue) string { return stacks[is.project].repo }

var mentionRe = regexp.MustCompile(`@(Atlas|Pixel|Maya|Tomas|Priya|Sam)\b`)

// mentions turns "@Atlas" into the server's mention markdown.
func mentions(s string) string {
	return mentionRe.ReplaceAllStringFunc(s, func(m string) string {
		n := m[1:]
		for _, p := range people {
			if strings.HasPrefix(p.name, n) {
				typ := "member"
				if p.agent {
					typ = "agent"
				}
				return fmt.Sprintf("[@%s](mention://%s/%s)", p.name, typ, uid(p.key))
			}
		}
		return m
	})
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
		if b.Len() > 36 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

// build fills the derived parts of an issue: tasks, PR, comments and timeline.
func build(is *issue) {
	if is.creator == "" {
		is.creator = "maya"
	}
	if is.desc == "" {
		is.desc = genericDesc(is)
	}
	is.last = is.statusAt
	// Pull request.
	if is.pr != nil {
		n := prNext[is.project]
		prNext[is.project]++
		if is.key == "onboarding" {
			n = 512
		} else if n == 512 {
			n = prNext[is.project]
			prNext[is.project]++
		}
		repo := repoOf(is)
		owner, rname, _ := strings.Cut(repo, "/")
		opened := is.statusAt.Add(-3 * time.Minute)
		if len(is.runs) > 0 {
			r := is.runs[len(is.runs)-1]
			opened = ago(r.start).Add(r.dur - time.Minute)
		}
		if is.status == "done" {
			opened = is.statusAt.Add(-between(20*time.Minute, 6*time.Hour))
		}
		if opened.Before(is.created) {
			opened = is.created.Add(time.Minute)
		}
		author := "northwind-bot"
		if a := is.assignee; a != "" && !who(a).agent {
			author = strings.ToLower(strings.Fields(who(a).name)[0])
		}
		pr := obj{"id": id("pr:" + is.key), "provider": "github", "workspace_id": ws, "repo_owner": owner, "repo_name": rname,
			"number": n, "title": is.title, "state": is.pr.state, "html_url": fmt.Sprintf("https://github.com/%s/pull/%d", repo, n),
			"branch": strings.ToLower(is.ident()) + "-" + slug(is.title), "author_login": author, "merged_at": nil, "closed_at": nil,
			"pr_created_at": ts(opened), "pr_updated_at": ts(opened), "link_source": "branch", "checks_conclusion": is.pr.checks,
			"checks_total": 5, "checks_passed": 5, "checks_failed": 0, "checks_running": 0, "checks_pending": 0, "failed_check_names": []any{},
			"additions": 20 + rng.IntN(400), "deletions": 3 + rng.IntN(120), "changed_files": 1 + rng.IntN(14)}
		switch {
		case is.pr.state == "merged":
			pr["merged_at"], pr["closed_at"], pr["pr_updated_at"] = ts(is.statusAt), ts(is.statusAt), ts(is.statusAt)
		case is.pr.checks == "failed":
			pr["checks_passed"], pr["checks_failed"], pr["failed_check_names"] = 4, 1, []any{"lint"}
		}
		is.prObj = pr
	}
	// Runs.
	for i, r := range is.runs {
		t := runTask(is, r, i)
		is.tasks = append(is.tasks, t.o)
		if r.transcript {
			write("api/tasks/"+t.o["id"].(string)+"/messages.json", issueTranscript(is, r, t.o))
		}
	}
	// Comments and the timeline.
	at, aid := actor(is.creator)
	act := func(key, whoKey, action string, details obj, when time.Time) {
		if when.Before(is.created) {
			when = is.created
		}
		t, a := actor(whoKey)
		is.tl = append(is.tl, obj{"type": "activity", "id": id("act:" + is.key + ":" + key), "actor_type": t, "actor_id": a, "actor_name": name(whoKey),
			"created_at": ts(when), "action": action, "details": details})
	}
	is.tl = append(is.tl, obj{"type": "activity", "id": id("act:" + is.key + ":created"), "actor_type": at, "actor_id": aid, "actor_name": name(is.creator),
		"created_at": ts(is.created), "action": "created", "details": obj{}})
	if a := is.assignee; a != "" && a != is.creator {
		t, x := actor(a)
		act("assign", is.creator, "assignee_changed", obj{"to_type": t, "to_id": x}, is.created.Add(time.Minute))
	}
	mover := is.assignee
	if mover == "" {
		mover = is.creator
	}
	span := is.statusAt.Sub(is.created)
	step := func(k, from, to string, frac float64) {
		act("st-"+k, mover, "status_changed", obj{"from": from, "to": to}, is.created.Add(time.Duration(float64(span)*frac)))
	}
	switch is.status {
	case "todo":
		if span > time.Hour {
			step("todo", "backlog", "todo", 1)
		}
	case "in_progress":
		step("ip", "todo", "in_progress", 1)
	case "in_review":
		step("ip", "todo", "in_progress", 0.5)
		step("rv", "in_progress", "in_review", 1)
	case "blocked":
		step("ip", "todo", "in_progress", 0.5)
		step("bl", "in_progress", "blocked", 1)
	case "done":
		step("ip", "todo", "in_progress", 0.4)
		if is.pr != nil {
			step("rv", "in_progress", "in_review", 0.8)
			step("dn", "in_review", "done", 1)
		} else {
			step("dn", "in_progress", "done", 1)
		}
	case "cancelled":
		step("cx", "backlog", "cancelled", 1)
	}
	if is.due != nil && is.special && is.age > 2*day {
		act("due", is.creator, "due_date_changed", obj{"to": dayOff(*is.due)}, is.created.Add(30*time.Minute))
	}
	for i, t := range is.tasks {
		if t["status"] == "running" {
			continue
		}
		end, _ := time.Parse(time.RFC3339, t["completed_at"].(string))
		action := "task_completed"
		if t["status"] == "failed" {
			action = "task_failed"
		}
		act(fmt.Sprintf("task%d", i), is.assignee, action, obj{}, end)
		if end.After(is.last) {
			is.last = end
		}
	}
	// Agent run comments for generic issues.
	if !is.special {
		for i, r := range is.runs {
			end := ago(r.start).Add(r.dur)
			if r.status == "completed" && is.prObj != nil {
				is.comments = append(is.comments, commentSpec{key: fmt.Sprintf("run%d", i), who: is.assignee, age: now.Sub(end) - time.Minute,
					text: fmt.Sprintf("Opened [#%d](%s).\n\n**Changes**\n- %s\n- Added a regression test\n\n**Checks**\n```\n%s\n```",
						is.prObj["number"], is.prObj["html_url"], is.title, firstLine(stacks[is.project].testOut))})
				if is.status == "done" {
					is.comments = append(is.comments, commentSpec{key: fmt.Sprintf("rev%d", i), who: pick(humans), age: now.Sub(is.statusAt) + 2*time.Minute, text: pick(humanReviewComments)})
				}
			}
			if r.status == "failed" {
				is.comments = append(is.comments, commentSpec{key: fmt.Sprintf("fail%d", i), who: is.assignee, age: now.Sub(end) - time.Minute,
					text: "The run failed: " + r.err + ". Retrying with a narrower change."})
			}
		}
	}
	for _, c := range is.comments {
		when := ago(c.age)
		if when.Before(is.created) {
			when = is.created.Add(2 * time.Minute)
		}
		t, a := actor(c.who)
		cm := obj{"id": id("comment:" + is.key + ":" + c.key), "issue_id": is.iid(), "author_type": t, "author_id": a, "content": mentions(c.text),
			"type": "comment", "parent_id": nil, "created_at": ts(when), "updated_at": ts(when), "revision": 1, "resolved_at": nil,
			"resolved_by_type": nil, "resolved_by_id": nil, "reactions": []any{}, "attachments": []any{}}
		if c.parent != "" {
			cm["parent_id"] = id("comment:" + is.key + ":" + c.parent)
		}
		if c.resolved {
			cm["resolved_at"], cm["resolved_by_type"], cm["resolved_by_id"] = ts(when.Add(time.Minute)), "member", uid(is.creator)
		}
		if t == "agent" {
			for _, task := range is.tasks {
				if s, _ := task["started_at"].(string); s <= ts(when) {
					cm["source_task_id"] = task["id"]
				}
			}
		}
		var rs []any
		for i, r := range c.reactions {
			k, emoji, _ := strings.Cut(r, ":")
			rt, ra := actor(k)
			rs = append(rs, obj{"id": id(fmt.Sprintf("reaction:%s:%s:%d", is.key, c.key, i)), "comment_id": cm["id"], "actor_type": rt, "actor_id": ra,
				"emoji": emoji, "created_at": ts(when.Add(time.Duration(i+3) * time.Minute))})
		}
		if rs != nil {
			cm["reactions"] = rs
		}
		is.cs = append(is.cs, cm)
		is.tl = append(is.tl, obj{"type": "comment", "id": cm["id"], "actor_type": t, "actor_id": a, "actor_name": name(c.who),
			"created_at": cm["created_at"], "updated_at": cm["updated_at"], "content": cm["content"], "parent_id": cm["parent_id"],
			"revision": 1, "comment_type": "comment", "resolved_at": cm["resolved_at"]})
		if when.After(is.last) {
			is.last = when
		}
	}
	sort.SliceStable(is.cs, func(i, j int) bool { return is.cs[i]["created_at"].(string) < is.cs[j]["created_at"].(string) })
	sort.SliceStable(is.tl, func(i, j int) bool { return is.tl[i]["created_at"].(string) < is.tl[j]["created_at"].(string) })
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return strings.TrimSpace(l) }

func runTask(is *issue, r runSpec, i int) *taskRec {
	agent := is.assignee
	start := ago(r.start)
	tid := id(fmt.Sprintf("task:%s:%d", is.key, i))
	initiator := is.creator
	if who(initiator).agent {
		initiator = "maya"
	}
	kind, summary := "assignment", "Assigned: "+is.title
	if r.trigger != "" {
		kind, summary = "comment", r.trigger
	}
	if strings.HasPrefix(is.key, "triage") || strings.HasPrefix(is.key, "changelog") {
		kind, summary = "autopilot", "Autopilot run: "+is.title
	}
	scale := max(1, int(r.dur/time.Minute))
	if r.status == "running" {
		scale = max(1, int(r.start/time.Minute))
	}
	t := obj{"id": tid, "agent_id": uid(agent), "runtime_id": id("runtime:" + agent), "issue_id": is.iid(), "workspace_id": ws,
		"status": r.status, "priority": 0, "dispatched_at": ts(start), "started_at": ts(start), "completed_at": nil, "result": nil, "error": nil,
		"attempt": 1, "max_attempts": 2, "created_at": ts(start), "kind": kind, "delivered_comment_ids": []any{}, "trigger_summary": mentions(summary),
		"issue_identifier": is.ident(), "issue_title": is.title,
		"attribution": obj{"source": "direct_human", "precise": true, "initiator": obj{"id": uid(initiator), "name": name(initiator)}},
		"usage": []any{obj{"provider": provider(agent), "model": model(agent), "input_tokens": 40 * scale, "output_tokens": 900 * scale,
			"cache_read_tokens": 42000 * scale, "cache_write_tokens": 5100 * scale}}}
	if kind == "autopilot" {
		t["attribution"] = obj{"source": "autopilot", "precise": true}
	}
	switch r.status {
	case "completed":
		out := r.output
		if out == "" {
			out = "Done; see the comment on the issue."
			if is.prObj != nil {
				out = fmt.Sprintf("Opened #%d and moved %s to In Review.", is.prObj["number"], is.ident())
			}
		}
		t["completed_at"], t["result"] = ts(start.Add(r.dur)), obj{"output": out}
	case "failed":
		t["completed_at"], t["error"], t["failure_reason"] = ts(start.Add(r.dur)), r.err, "agent_error"
		if i > 0 {
			t["attempt"] = 2
		}
	}
	rec := &taskRec{o: t, agent: agent, created: start, status: r.status}
	allTasks = append(allTasks, rec)
	return rec
}

func provider(agent string) string {
	return map[string]string{"atlas": "claude", "pixel": "codex"}[agent]
}
func model(agent string) string {
	return map[string]string{"atlas": "anthropic/claude-sonnet-4-5", "pixel": "openai/gpt-5-codex"}[agent]
}

// issueTranscript is an agent's tool trace for one run. Running runs stop where the agent is now;
// failed ones end in the error.
func issueTranscript(is *issue, r runSpec, t obj) []obj {
	st := stacks[is.project]
	tid := t["id"].(string)
	start := ago(r.start)
	branch := strings.ToLower(is.ident()) + "-" + slug(is.title)
	kw := keyword(is.title)
	type msg struct {
		typ, tool, content, output string
		input                      obj
	}
	msgs := []msg{
		{typ: "thinking", content: fmt.Sprintf("Reading %s and the thread first. The ask: %s. Check how the current code handles it before changing anything.", is.ident(), strings.ToLower(is.title))},
		{typ: "tool_use", tool: "bash", input: obj{"command": "git fetch origin && git switch -c " + branch + " origin/main"}},
		{typ: "tool_result", tool: "bash", output: "Switched to a new branch '" + branch + "'"},
		{typ: "tool_use", tool: "grep", input: obj{"pattern": kw, "path": "."}},
		{typ: "tool_result", tool: "grep", output: fmt.Sprintf("%s:12:  // %s\n%s:48:  %s(ctx)", st.file, kw, st.file, kw)},
		{typ: "tool_use", tool: "read", input: obj{"path": st.file}},
		{typ: "tool_result", tool: "read", output: st.snippet},
		{typ: "thinking", content: "The change belongs in " + st.file + ". Keep the public surface the same and cover the new path with a test."},
		{typ: "tool_use", tool: "edit", input: obj{"path": st.file}},
		{typ: "tool_result", tool: "edit", output: "Applied 2 edits to " + st.file},
		{typ: "tool_use", tool: "bash", input: obj{"command": st.test}},
	}
	switch {
	case is.key == "ob-copy":
		msgs = []msg{
			{typ: "thinking", content: "Copy pass first, then the illustrations. Keep every string under 60 characters and drop the exclamation marks."},
			{typ: "tool_use", tool: "read", input: obj{"path": "src/onboarding/copy.en.json"}},
			{typ: "tool_result", tool: "read", output: "{\n  \"welcome.title\": \"Welcome to Northwind!\",\n  \"invite.body\": \"Work is better together! Invite your team now!\",\n  \"checklist.title\": \"Getting started\"\n}"},
			{typ: "text", content: "Proposed copy:\n\n| Key | Before | After |\n|---|---|---|\n| welcome.title | Welcome to Northwind! | Welcome to Northwind |\n| invite.body | Work is better together! Invite your team now! | Invite the people you work with. You can do this later. |\n| checklist.title | Getting started | Your first five steps |"},
			{typ: "tool_use", tool: "edit", input: obj{"path": "src/onboarding/copy.en.json"}},
			{typ: "tool_result", tool: "edit", output: "Applied 2 edits to src/onboarding/copy.en.json"},
			{typ: "thinking", content: "Now the empty states: board, inbox and the project list. Same line weight as the existing icon set."},
		}
	case r.status == "running":
		n := min(len(msgs), 5+int(r.start/(10*time.Minute)))
		msgs = msgs[:n]
	case r.status == "failed":
		msgs = append(msgs, msg{typ: "tool_result", tool: "bash", output: r.err}, msg{typ: "error", content: r.err + "\nagent exited with status 1"})
	default:
		pr := ""
		if is.prObj != nil {
			pr = is.prObj["html_url"].(string)
		}
		msgs = append(msgs,
			msg{typ: "tool_result", tool: "bash", output: st.testOut},
			msg{typ: "tool_use", tool: "bash", input: obj{"command": "git push -u origin " + branch + " && gh pr create --fill"}},
			msg{typ: "tool_result", tool: "bash", output: pr},
			msg{typ: "text", content: fmt.Sprintf("Opened %s. Tests pass; moved %s to In Review.", pr, is.ident())})
	}
	if is.key == "export" {
		msgs = []msg{
			{typ: "thinking", content: "The export job runs as warehouse_export. Dry-run the query before writing anything."},
			{typ: "tool_use", tool: "bash", input: obj{"command": "psql \"$WAREHOUSE_URL\" -c 'SELECT count(*) FROM finance.invoices WHERE issued_at >= now() - interval '\\''1 day'\\'''"}},
			{typ: "tool_result", tool: "bash", output: r.err},
			{typ: "thinking", content: "This is a grant problem, not a code problem. Stop here and ask for the grant instead of working around it."},
			{typ: "error", content: r.err + "\nagent exited with status 1"},
		}
	}
	dur := r.dur
	if r.status == "running" {
		dur = r.start
	}
	var outMsgs []obj
	for i, mm := range msgs {
		at := start.Add(dur * time.Duration(i+1) / time.Duration(len(msgs)+1))
		o := obj{"task_id": tid, "issue_id": is.iid(), "seq": i + 1, "type": mm.typ, "created_at": tsn(at)}
		if mm.tool != "" {
			o["tool"] = mm.tool
			o["call_id"] = fmt.Sprintf("call_%d", (i+1)/2)
		}
		if mm.content != "" {
			o["content"] = mm.content
		}
		if mm.input != nil {
			o["input"] = mm.input
		}
		if mm.typ == "tool_result" {
			o["output"], o["output_truncated"] = mm.output, false
		}
		outMsgs = append(outMsgs, o)
	}
	return outMsgs
}

func keyword(title string) string {
	best := ""
	for _, w := range strings.Fields(strings.ToLower(title)) {
		w = strings.Trim(w, ":,.()")
		if len(w) > len(best) {
			best = w
		}
	}
	return best
}
