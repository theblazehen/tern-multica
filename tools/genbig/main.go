// Command genbig derives a large fixture (default ~5000 issues) from the demo (or any recorded)
// fixture, for performance work: the source tree is copied, the issue pages are rewritten to hold
// the source issues plus invented ones (varied statuses, priorities, assignees, projects, labels,
// parents, long titles), and comments, timelines and inbox items grow proportionally. One issue
// (title "Perf: comment storm") carries several hundred comments for detail rendering.
// meta.json marks the result as demo data (synthetic/banner).
//
//	go run ./tools/genbig -in fixtures/demo -out out/big -n 5000
//
// Deterministic: a fixed seed, ids derive from names, times from the source's now/recorded_at.
// The output is large: write it under out/ (not fixtures/).
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type obj = map[string]any

var (
	in, out string
	now     time.Time
)

func id(name string) string {
	h := sha256.Sum256([]byte("big:" + name))
	x := hex.EncodeToString(h[:16])
	return x[0:8] + "-" + x[8:12] + "-4" + x[13:16] + "-8" + x[17:20] + "-" + x[20:32]
}

func at(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func read(key string, v any) bool {
	b, err := os.ReadFile(filepath.Join(out, key))
	if err != nil {
		return false
	}
	if err := json.Unmarshal(b, v); err != nil {
		log.Fatalf("%s: %v", key, err)
	}
	return true
}

func write(key string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		log.Fatal(err)
	}
	p := filepath.Join(out, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		log.Fatal(err)
	}
}

func copyTree() {
	if err := os.RemoveAll(out); err != nil {
		log.Fatal(err)
	}
	err := filepath.WalkDir(in, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(in, p)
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
	if err != nil {
		log.Fatal(err)
	}
}

func clone(v obj) obj {
	b, _ := json.Marshal(v)
	var o obj
	_ = json.Unmarshal(b, &o)
	return o
}

// sourceIssues reads every recorded page, then detail files override (as the replay does), and
// removes the page files (rewritten later).
func sourceIssues() []obj {
	var all []obj
	seen := map[string]int{}
	pages, _ := filepath.Glob(filepath.Join(out, "api", "issues@*.json"))
	if p := filepath.Join(out, "api", "issues.json"); fileExists(p) {
		pages = append(pages, p)
	}
	sort.Strings(pages)
	for _, p := range pages {
		rel, _ := filepath.Rel(out, p)
		var page struct {
			Issues []obj `json:"issues"`
		}
		read(rel, &page)
		for _, is := range page.Issues {
			id, _ := is["id"].(string)
			if _, dup := seen[id]; dup || id == "" {
				continue
			}
			seen[id] = len(all)
			all = append(all, is)
		}
		_ = os.Remove(p)
	}
	details, _ := filepath.Glob(filepath.Join(out, "api", "issues", "*.json"))
	for _, p := range details {
		rel, _ := filepath.Rel(out, p)
		var is obj
		if !read(rel, &is) || is["id"] == nil {
			continue
		}
		id := is["id"].(string)
		if i, ok := seen[id]; ok {
			all[i] = is
		} else {
			seen[id] = len(all)
			all = append(all, is)
		}
	}
	return all
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

var (
	verbs   = []string{"Fix", "Refactor", "Investigate", "Add", "Remove", "Document", "Benchmark", "Migrate", "Harden", "Polish", "Design", "Prototype"}
	objects = []string{"the realtime reconnect loop", "issue list grouping by assignee", "the gantt timeline header", "comment composer mentions", "inbox archive-all", "autopilot cron preview", "board drag between columns", "project progress rollups", "the saved-view filter compiler", "agent runtime heartbeat", "attachment uploads over 10 MB", "label color contrast in dark mode", "keyboard focus after closing a picker"}
	tails   = []string{"", " when the workspace has thousands of issues", " for members without an avatar and a very long display name that keeps going", " (follow-up from the last review, see the linked thread)", " on narrow panes beside the agent", " after the websocket drops and polling takes over"}
	statusW = []struct {
		s string
		w int
	}{{"backlog", 25}, {"todo", 20}, {"in_progress", 10}, {"in_review", 6}, {"blocked", 4}, {"done", 30}, {"cancelled", 5}}
	prios = []string{"urgent", "high", "medium", "low", "none", "none"}
)

func pickStatus(r *rand.Rand) string {
	n := r.IntN(100)
	for _, s := range statusW {
		if n < s.w {
			return s.s
		}
		n -= s.w
	}
	return "backlog"
}

func category(s string) string {
	switch s {
	case "backlog", "todo":
		return "unstarted"
	case "in_progress", "in_review", "blocked":
		return "started"
	case "done":
		return "done"
	}
	return "closed"
}

func main() {
	flag.StringVar(&in, "in", "fixtures/demo", "fixture to start from")
	flag.StringVar(&out, "out", "out/big", "fixture to write (replaced)")
	n := flag.Int("n", 5000, "total issues")
	flag.Parse()
	copyTree()
	var meta obj
	read("meta.json", &meta)
	stamp, _ := meta["now"].(string)
	if stamp == "" {
		stamp, _ = meta["recorded_at"].(string)
	}
	var err error
	if now, err = time.Parse(time.RFC3339, stamp); err != nil {
		log.Fatalf("meta now: %v", err)
	}
	ws, _ := meta["workspace_id"].(string)

	src := sourceIssues()
	if len(src) == 0 {
		log.Fatal("no source issues")
	}
	var members []obj
	read("api/workspaces/"+ws+"/members.json", &members)
	var agents []obj
	read("api/agents.json", &agents)
	var projects struct {
		Projects []obj `json:"projects"`
	}
	read("api/projects.json", &projects)
	var labels struct {
		Labels []obj `json:"labels"`
	}
	read("api/labels@resource_type=issue.json", &labels)

	type actor struct{ typ, id string }
	var people []actor
	for _, m := range members {
		people = append(people, actor{"member", m["user_id"].(string)})
	}
	for _, a := range agents {
		people = append(people, actor{"agent", a["id"].(string)})
	}
	prefix, maxNum := "NW", 0
	for _, is := range src {
		if v, ok := is["number"].(float64); ok && int(v) > maxNum {
			maxNum = int(v)
		}
		if ident, _ := is["identifier"].(string); ident != "" {
			prefix, _, _ = strings.Cut(ident, "-")
		}
	}

	// Comment and timeline templates from the source.
	var commentPool, timelinePool []obj
	cfiles, _ := filepath.Glob(filepath.Join(out, "api", "issues", "*", "comments.json"))
	sort.Strings(cfiles)
	for _, p := range cfiles {
		rel, _ := filepath.Rel(out, p)
		var cs []obj
		read(rel, &cs)
		commentPool = append(commentPool, cs...)
		var ts []obj
		read(strings.Replace(rel, "comments.json", "timeline.json", 1), &ts)
		timelinePool = append(timelinePool, ts...)
	}

	r := rand.New(rand.NewPCG(5000, 5000))
	var made []obj
	total := max(*n, len(src))
	for i := range total - len(src) {
		num := maxNum + 1 + i
		tmpl := src[r.IntN(len(src))]
		is := clone(tmpl)
		iid := id(fmt.Sprintf("issue:%d", num))
		status := pickStatus(r)
		created := now.Add(-time.Duration(r.IntN(180*24*60)) * time.Minute)
		updated := created.Add(time.Duration(r.Int64N(int64(now.Sub(created)) + 1)))
		title := verbs[r.IntN(len(verbs))] + " " + objects[r.IntN(len(objects))] + tails[r.IntN(len(tails))]
		is["id"], is["number"], is["identifier"] = iid, num, fmt.Sprintf("%s-%d", prefix, num)
		is["title"] = title
		is["description"] = "Generated by genbig for performance testing.\n\n" + strings.Repeat("Steps to reproduce and context paragraph. ", 1+r.IntN(12))
		is["status"], is["status_category"], is["status_name"] = status, category(status), ""
		is["priority"] = prios[r.IntN(len(prios))]
		if r.IntN(4) == 0 {
			is["assignee_type"], is["assignee_id"] = nil, nil
		} else {
			a := people[r.IntN(len(people))]
			is["assignee_type"], is["assignee_id"] = a.typ, a.id
		}
		c := people[r.IntN(len(people))]
		is["creator_type"], is["creator_id"] = c.typ, c.id
		if len(projects.Projects) > 0 && r.IntN(5) != 0 {
			is["project_id"] = projects.Projects[r.IntN(len(projects.Projects))]["id"]
		} else {
			is["project_id"] = nil
		}
		is["parent_issue_id"] = nil
		if len(made) > 20 && r.IntN(5) == 0 {
			is["parent_issue_id"] = made[r.IntN(len(made))]["id"]
		}
		var ls []any
		for _, l := range labels.Labels {
			if r.IntN(len(labels.Labels)+2) < 2 {
				ls = append(ls, l)
			}
		}
		if ls == nil {
			ls = []any{}
		}
		is["labels"] = ls
		is["blocked_by"], is["blocked_count"], is["duplicate_of"] = []any{}, 0, nil
		is["start_date"], is["due_date"] = nil, nil
		if r.IntN(6) == 0 {
			s := now.AddDate(0, 0, r.IntN(60)-30)
			is["start_date"] = s.Format("2006-01-02")
			is["due_date"] = s.AddDate(0, 0, 1+r.IntN(20)).Format("2006-01-02")
		}
		is["position"] = float64(-num)
		is["created_at"], is["updated_at"], is["last_activity_at"] = at(created), at(updated), at(updated)
		is["revision"] = 1 + r.IntN(9)
		is["metadata"], is["properties"] = obj{}, obj{}
		made = append(made, is)

		// Comments: about a quarter of the issues, one issue gets a storm.
		nc := 0
		switch {
		case i == 0:
			nc = 400
			is["title"] = "Perf: comment storm (400 comments) for detail rendering"
		case r.IntN(4) == 0 && len(commentPool) > 0:
			nc = 1 + r.IntN(12)
		}
		if nc > 0 {
			cs := make([]obj, 0, nc)
			var ts []obj
			for k := range nc {
				cm := clone(commentPool[r.IntN(len(commentPool))])
				t := created.Add(time.Duration(k+1) * time.Duration(1+r.IntN(90)) * time.Minute)
				a := people[r.IntN(len(people))]
				cm["id"], cm["issue_id"] = id(fmt.Sprintf("comment:%d:%d", num, k)), iid
				cm["author_type"], cm["author_id"] = a.typ, a.id
				cm["parent_id"], cm["source_task_id"] = nil, nil
				cm["created_at"], cm["updated_at"] = at(t), at(t)
				cs = append(cs, cm)
				if len(timelinePool) > 0 && k%3 == 0 {
					te := clone(timelinePool[r.IntN(len(timelinePool))])
					te["id"], te["created_at"] = id(fmt.Sprintf("tl:%d:%d", num, k)), at(t)
					ts = append(ts, te)
				}
			}
			if ts == nil {
				ts = []obj{}
			}
			write("api/issues/"+iid+"/comments.json", cs)
			write("api/issues/"+iid+"/timeline.json", ts)
		}
	}

	all := append(append([]obj{}, made...), src...)
	sort.SliceStable(all, func(i, j int) bool {
		a, _ := all[i]["created_at"].(string)
		b, _ := all[j]["created_at"].(string)
		return a > b
	})
	for off := 0; off < len(all); off += 100 {
		key := fmt.Sprintf("api/issues@limit=100&offset=%d.json", off)
		if off == 0 {
			key = "api/issues@limit=100.json"
		}
		write(key, obj{"issues": all[off:min(off+100, len(all))], "total": len(all), "created_by_user_id": ""})
	}

	// Inbox grows proportionally (source items as templates, pointing at invented issues).
	var inbox []obj
	read("api/inbox.json", &inbox)
	if len(inbox) > 0 {
		extra := len(inbox) * len(made) / len(src)
		for k := range min(extra, len(made)) {
			is := made[r.IntN(len(made))]
			it := clone(inbox[r.IntN(len(inbox))])
			it["id"] = id(fmt.Sprintf("inbox:%d", k))
			it["issue_id"], it["issue_identifier"] = is["id"], is["identifier"]
			it["issue_status"], it["issue_priority"], it["issue_project_id"] = is["status"], is["priority"], is["project_id"]
			it["issue_assignee_type"], it["issue_assignee_id"] = is["assignee_type"], is["assignee_id"]
			if title, ok := it["title"]; ok && title != nil {
				it["title"] = is["title"]
			}
			it["created_at"] = is["updated_at"]
			it["read"] = r.IntN(3) == 0
			inbox = append(inbox, it)
		}
		sort.SliceStable(inbox, func(i, j int) bool {
			a, _ := inbox[i]["created_at"].(string)
			b, _ := inbox[j]["created_at"].(string)
			return a > b
		})
		write("api/inbox.json", inbox)
	}

	meta["name"] = "big"
	meta["synthetic"] = true
	meta["banner"] = fmt.Sprintf("Perf data: %d generated issues (genbig from %s)", len(all), filepath.Base(in))
	meta["notes"] = []any{"generated by tools/genbig from " + in}
	write("meta.json", meta)
	log.Printf("genbig: %d issues (%d invented), %d inbox items -> %s", len(all), len(made), len(inbox), out)
}
