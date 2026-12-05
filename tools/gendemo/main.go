// Command gendemo writes fixtures/demo: "Northwind", a fictional software team's Multica workspace
// in the recorded-API layout that --source fixture:<dir> replays (one JSON file per GET, named
// after the request path). Everything in it is made up: four people, two agents (Atlas codes,
// Pixel does design and QA), five projects and a few hundred issues with comments, activity,
// sub-issues, blockers, pull requests, agent runs with transcripts (some running, some failed),
// an inbox, chats with Atlas, autopilots with run history, saved views and pins.
//
//	go run ./tools/gendemo            # writes fixtures/demo (replaced)
//	go run ./tools/gendemo -out DIR
//
// The output is deterministic: a fixed seed, ids derived from names, and every time relative to a
// fixed "now" that meta.json also freezes for the replay clock, so screenshots are stable.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type obj = map[string]any

const (
	day    = 24 * time.Hour
	server = "multica.example.com"
	prefix = "NW"
	span   = 90 * day // age of the oldest issue
)

var (
	out string
	now = time.Date(2026, 12, 3, 14, 0, 0, 0, time.UTC)
	rng = rand.New(rand.NewPCG(2026, 42))
	ws  = id("workspace")
)

func id(name string) string {
	h := sha256.Sum256([]byte("northwind:" + name))
	x := hex.EncodeToString(h[:16])
	return x[0:8] + "-" + x[8:12] + "-4" + x[13:16] + "-8" + x[17:20] + "-" + x[20:32]
}

func ts(t time.Time) string         { return t.UTC().Format(time.RFC3339) }
func tsn(t time.Time) string        { return t.UTC().Format(time.RFC3339Nano) }
func ago(d time.Duration) time.Time { return now.Add(-d) }
func date(t time.Time) string       { return t.Format("2006-01-02") }
func dayOff(n int) string           { return date(now.AddDate(0, 0, n)) }
func pick[T any](xs []T) T          { return xs[rng.IntN(len(xs))] }
func chance(p float64) bool         { return rng.Float64() < p }
func between(a, b time.Duration) time.Duration {
	if b <= a {
		return a
	}
	return a + time.Duration(rng.Int64N(int64(b-a)))
}

func write(key string, v any) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(v); err != nil {
		log.Fatalf("%s: %v", key, err)
	}
	p := filepath.Join(out, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

// ---- people ----

type person struct {
	key, name, role string
	agent           bool
	joined          time.Duration
}

var people = []*person{
	{key: "maya", name: "Maya Chen", role: "owner", joined: 120 * day},
	{key: "tomas", name: "Tomas Berg", role: "admin", joined: 119 * day},
	{key: "priya", name: "Priya Nair", role: "member", joined: 112 * day},
	{key: "sam", name: "Sam Okafor", role: "member", joined: 96 * day},
	{key: "atlas", name: "Atlas", agent: true, joined: 100 * day},
	{key: "pixel", name: "Pixel", agent: true, joined: 64 * day},
}

var humans = []string{"maya", "tomas", "priya", "sam"}

func who(key string) *person {
	for _, p := range people {
		if p.key == key {
			return p
		}
	}
	log.Fatalf("unknown person %q", key)
	return nil
}

func uid(key string) string {
	if who(key).agent {
		return id("agent:" + key)
	}
	return id("user:" + key)
}

// actor maps a person key (or "", "system") onto (type, id).
func actor(key string) (any, any) {
	switch key {
	case "":
		return nil, nil
	case "system":
		return "system", nil
	}
	if who(key).agent {
		return "agent", uid(key)
	}
	return "member", uid(key)
}

func name(key string) string {
	if key == "system" {
		return "Multica"
	}
	return who(key).name
}

// ---- projects and labels ----

type project struct {
	key, title, icon, desc, status, priority, lead string
	start, due                                     *int
	created                                        time.Duration
}

var projects = []*project{
	{key: "web", title: "Website relaunch", icon: "🌐", status: "in_progress", priority: "high", lead: "priya", start: new(-45), due: new(24), created: 88 * day,
		desc: "New marketing site, pricing and the v2 onboarding flow. Launch target is the end of the month."},
	{key: "mobile", title: "Mobile app", icon: "📱", status: "in_progress", priority: "medium", lead: "sam", start: new(-70), due: new(40), created: 86 * day,
		desc: "iOS and Android app: the 2.0 release with offline mode and the new navigation."},
	{key: "platform", title: "Platform", icon: "🧱", status: "in_progress", priority: "high", lead: "tomas", created: 90 * day,
		desc: "API, workers, data stores and everything that keeps them up."},
	{key: "billing", title: "Billing", icon: "💳", status: "in_progress", priority: "medium", lead: "tomas", due: new(55), created: 80 * day,
		desc: "Plans, invoices, payments and the annual billing launch."},
	{key: "docs", title: "Docs", icon: "📚", status: "planned", priority: "low", lead: "maya", created: 70 * day,
		desc: "Product guides, API reference and the changelog."},
}

func proj(key string) *project {
	for _, p := range projects {
		if p.key == key {
			return p
		}
	}
	return nil
}

func projectID(key string) any {
	if key == "" {
		return nil
	}
	return id("project:" + key)
}

var labelDefs = []struct{ name, color, desc string }{
	{"bug", "#ef4444", "Something is broken"},
	{"feature", "#22c55e", "New capability"},
	{"improvement", "#3b82f6", "Better version of something that works"},
	{"design", "#a855f7", "Needs design work or review"},
	{"frontend", "#06b6d4", ""},
	{"backend", "#f59e0b", ""},
	{"mobile", "#ec4899", ""},
	{"infra", "#64748b", ""},
	{"security", "#dc2626", ""},
	{"performance", "#eab308", ""},
	{"docs", "#14b8a6", ""},
	{"customer-reported", "#8b5cf6", "Came in through support"},
}

func labelObj(n string) obj {
	for _, l := range labelDefs {
		if l.name == n {
			return obj{"id": id("label:" + n), "workspace_id": ws, "resource_type": "issue", "name": n, "description": l.desc,
				"color": l.color, "usage_count": 0, "created_at": ts(ago(118 * day)), "updated_at": ts(ago(118 * day))}
		}
	}
	log.Fatalf("unknown label %q", n)
	return nil
}

// ---- issues ----

type runSpec struct {
	status     string        // completed | failed | running
	start, dur time.Duration // start: age; dur: length (running: ignored)
	err        string
	transcript bool
	output     string
	trigger    string
}

type commentSpec struct {
	key, who, text string
	age            time.Duration
	parent         string
	resolved       bool
	reactions      []string // "who:emoji"
}

type prSpec struct {
	state, checks string // open|merged ; passed|failed|running
}

type issue struct {
	key, title, desc, kind     string
	status, priority           string
	assignee, creator, project string
	labels                     []string
	age, statusAge             time.Duration // created; time in the current status
	start, due                 *int
	parent                     string
	stage                      int
	blockers                   []string
	runs                       []runSpec
	pr                         *prSpec
	comments                   []commentSpec
	special                    bool

	num      int
	created  time.Time
	statusAt time.Time
	tasks    []obj
	prObj    obj
	cs, tl   []obj
	last     time.Time
}

func (is *issue) ident() string { return fmt.Sprintf("%s-%d", prefix, is.num) }
func (is *issue) iid() string   { return id("issue:" + is.key) }

var (
	issues []*issue
	byKey  = map[string]*issue{}
)

func iss(key string) *issue {
	is := byKey[key]
	if is == nil {
		log.Fatalf("unknown issue %q", key)
	}
	return is
}

func add(is *issue) *issue {
	if byKey[is.key] != nil {
		log.Fatalf("duplicate issue %q", is.key)
	}
	byKey[is.key] = is
	issues = append(issues, is)
	return is
}

func main() {
	flag.StringVar(&out, "out", "fixtures/demo", "fixture directory to write (replaced)")
	flag.Parse()
	if err := os.RemoveAll(out); err != nil {
		log.Fatal(err)
	}
	addSpecials()
	addAutopilotIssues()
	addGeneric()
	number()
	for _, is := range issues {
		build(is)
	}
	writeWorkspace()
	writeIssues()
	writeProjects()
	aps := writeAutopilots()
	writeInbox(aps)
	writeChat()
	writeTasks() // after autopilots and chat: both add tasks
	writeAgents()
	writeViewsAndPins()
	writeQuickActions()
	write("meta.json", obj{"name": "demo", "recorded_at": ts(now), "now": ts(now), "server": server, "workspace_id": ws,
		"token_kind": "mul", "synthetic": true, "banner": "Demo data: Northwind is a fictional workspace; nothing here is real",
		"notes": []any{"generated by tools/gendemo (go run ./tools/gendemo); do not edit by hand"}})
	log.Printf("wrote %s: %d issues, %d tasks", out, len(issues), len(allTasks))
}

// number orders issues by creation and numbers them NW-1..; NW-42 is the onboarding epic.
func number() {
	for _, is := range issues {
		is.created = ago(is.age)
	}
	sort.SliceStable(issues, func(i, j int) bool { return issues[i].created.Before(issues[j].created) })
	epic := iss("onboarding")
	i := slices.Index(issues, epic)
	issues = slices.Delete(issues, i, i+1)
	issues = slices.Insert(issues, 41, epic)
	epic.created = issues[40].created.Add(issues[42].created.Sub(issues[40].created) / 2)
	epic.age = now.Sub(epic.created)
	for i, is := range issues {
		is.num = i + 1
	}
	for _, is := range issues {
		if is.statusAge > is.age {
			is.statusAge = is.age
		}
		is.statusAt = ago(is.statusAge)
	}
}

// ---- generic issues ----

func addGeneric() {
	n := 0
	for _, pk := range []string{"web", "mobile", "platform", "billing", "docs", ""} {
		for _, t := range titles[pk] {
			kind, title, _ := strings.Cut(t, "|")
			age := between(6*time.Hour, span)
			if p := proj(pk); p != nil {
				age = between(6*time.Hour, p.created)
			}
			is := &issue{key: fmt.Sprintf("g%d", n), title: title, kind: kind, project: pk, age: age}
			n++
			genericFields(is)
			add(is)
		}
	}
	// Sub-issues under the project epics.
	epics := map[string]string{"web": "content", "mobile": "mobile2", "billing": "annual", "platform": "search"}
	for _, is := range issues {
		if is.special || is.parent != "" {
			continue
		}
		if ek, ok := epics[is.project]; ok && is.age < iss(ek).age && chance(0.14) {
			is.parent = ek
		}
	}
}

func weighted[T any](items []T, weights []int) T {
	total := 0
	for _, w := range weights {
		total += w
	}
	n := rng.IntN(total)
	for i, w := range weights {
		if n < w {
			return items[i]
		}
		n -= w
	}
	return items[len(items)-1]
}

func genericFields(is *issue) {
	statuses := []string{"backlog", "todo", "in_progress", "in_review", "blocked", "done", "cancelled"}
	switch {
	case is.age > 45*day:
		is.status = weighted(statuses, []int{12, 6, 0, 2, 2, 70, 8})
	case is.age > 14*day:
		is.status = weighted(statuses, []int{20, 15, 7, 5, 3, 45, 5})
	default:
		is.status = weighted(statuses, []int{25, 30, 15, 10, 5, 15, 0})
	}
	is.priority = weighted([]string{"urgent", "high", "medium", "low", "none"}, []int{3, 18, 38, 26, 15})
	is.assignee = weighted([]string{"atlas", "pixel", "maya", "tomas", "priya", "sam", ""}, []int{28, 7, 7, 14, 14, 14, 16})
	if is.assignee == "pixel" && is.project != "web" && is.project != "mobile" {
		is.assignee = "atlas"
	}
	if is.project == "" && who0(is.assignee).agent {
		is.assignee = pick(humans)
	}
	if is.status == "backlog" && chance(0.5) {
		is.assignee = ""
	}
	if a := is.assignee; a != "" && who(a).agent && (is.status == "in_progress" || is.status == "blocked") {
		is.assignee = pick(humans[1:])
	}
	is.creator = weighted([]string{"maya", "tomas", "priya", "sam", "atlas"}, []int{30, 25, 22, 18, 5})
	switch is.status {
	case "done", "cancelled":
		is.statusAge = is.age - between(is.age/5, is.age*4/5)
	default:
		is.statusAge = is.age - between(0, is.age/2)
	}
	is.labels = genericLabels(is)
	open := is.status != "done" && is.status != "cancelled"
	p := 0.1
	if is.project == "web" { // the gantt's default project: most dated open issues
		p = 0.3
		if open {
			p = 0.75
		}
	}
	if chance(p) {
		due := rng.IntN(36) - 6
		if !open {
			due = -int(is.statusAge/day) - rng.IntN(3)
		}
		start := due - 3 - rng.IntN(12)
		is.due = new(due)
		if chance(0.7) {
			is.start = new(start)
		}
	}
	is.desc = genericDesc(is)
	if a := is.assignee; a != "" && who(a).agent && (is.status == "done" || is.status == "in_review") {
		end := is.statusAge + between(5*time.Minute, 50*time.Minute)
		dur := between(4*time.Minute, 38*time.Minute)
		if chance(0.2) {
			fs := end + between(2*time.Hour, 20*time.Hour)
			if fs < is.age {
				is.runs = append(is.runs, runSpec{status: "failed", start: fs, dur: between(2*time.Minute, 9*time.Minute),
					err: pick([]string{"tests failed: 2 failing in the affected package", "agent exited with status 1", "task timed out after 45m0s"})})
			}
		}
		if end+dur < is.age {
			is.runs = append(is.runs, runSpec{status: "completed", start: end + dur, dur: dur})
			is.pr = &prSpec{state: map[bool]string{true: "merged", false: "open"}[is.status == "done"], checks: "passed"}
		}
	}
	if is.pr == nil && is.status == "done" && is.assignee != "" && !who(is.assignee).agent && is.kind != "d" && chance(0.5) {
		is.pr = &prSpec{state: "merged", checks: "passed"}
	}
	genericComments(is)
}

// who0 is who for possibly-empty keys.
func who0(key string) *person {
	if key == "" {
		return &person{}
	}
	return who(key)
}

func has(s string, words ...string) bool {
	l := strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

func genericLabels(is *issue) []string {
	var ls []string
	switch is.kind {
	case "b":
		ls = append(ls, "bug")
		if chance(0.3) {
			ls = append(ls, "customer-reported")
		}
	case "f":
		ls = append(ls, "feature")
	case "c":
		if chance(0.5) {
			ls = append(ls, "improvement")
		}
	case "d":
		ls = append(ls, "docs")
	}
	switch is.project {
	case "web":
		if chance(0.7) {
			ls = append(ls, "frontend")
		}
	case "mobile":
		ls = append(ls, "mobile")
	case "platform":
		ls = append(ls, pick([]string{"backend", "infra"}))
	case "billing":
		if chance(0.6) {
			ls = append(ls, "backend")
		}
	}
	if is.kind != "d" && (is.project == "web" || is.project == "mobile") && chance(0.25) {
		ls = append(ls, "design")
	}
	if has(is.title, "slow", "launch time", "lighthouse", "bundle", "compress", "preload", "pool", "cache", "lazy", "cold start", "memory") {
		ls = append(ls, "performance")
	}
	if has(is.title, "secret", "sso", "scim", "credential", "signature", "token", "scan", "access review", "saml", "biometric", "security") {
		ls = append(ls, "security")
	}
	return ls
}

func bullets(xs []string, check bool) string {
	var b strings.Builder
	for _, x := range xs {
		if check {
			b.WriteString("- [ ] " + x + "\n")
		} else {
			b.WriteString("- " + x + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func numbered(xs []string) string {
	var b strings.Builder
	for i, x := range xs {
		fmt.Fprintf(&b, "%d. %s\n", i+1, x)
	}
	return strings.TrimRight(b.String(), "\n")
}

func genericDesc(is *issue) string {
	switch is.kind {
	case "b":
		d := pick(bugContext) + "\n\n## Steps to reproduce\n" + numbered(pick(reproSteps)) + "\n\n## Expected\nIt works the same way as on the previous release."
		if chance(0.5) {
			d += "\n\n## Log\n" + bugLogs[is.project]
		}
		return d
	case "f":
		return "## Why\n" + pick(featureWhy) + "\n\n## Scope\n" + bullets(pick(featureScope), true) + "\n\n## Out of scope\nAnything that needs a new plan or a pricing change."
	case "d":
		return "## Audience\n" + pick([]string{"New workspace admins.", "Developers integrating with the API.", "Teams moving over from another tracker."}) +
			"\n\n## Outline\n" + bullets([]string{"What it is and when to use it", "A worked example", "Common mistakes"}, false) + "\n\nKeep pages short and link to the reference instead of repeating it."
	}
	return pick(choreNotes) + "\n\n" + bullets([]string{"Agree on the approach in this issue first", "Land it in small PRs", "Note anything surprising in a comment"}, true)
}

func genericComments(is *issue) {
	n := 0
	cm := func(whoKey, text string, age time.Duration) {
		if age >= is.age || age < 0 {
			return
		}
		is.comments = append(is.comments, commentSpec{key: fmt.Sprint(n), who: whoKey, text: text, age: age})
		n++
	}
	if is.kind == "b" && is.status != "backlog" && chance(0.45) {
		cm(pick(humans), pick(humanBugComments), is.age-between(time.Hour, max(2*time.Hour, is.age/3)))
	}
	if chance(0.15) {
		q := is.age - between(30*time.Minute, max(time.Hour, is.age/2))
		asker := pick(humans)
		cm(asker, pick(humanQuestionComments), q)
		if a := is.assignee; a != "" && a != asker && !who(a).agent {
			cm(a, pick([]string{"Not for the first version. I'll note it as a follow-up.", "Yes, I'll add it to this PR.", "Good question. Let's decide in standup."}), q-between(10*time.Minute, 3*time.Hour))
		}
	}
	if is.status == "done" && is.assignee != "" && !who(is.assignee).agent && chance(0.3) {
		cm(is.assignee, pick(agentDoneComments), is.statusAge+between(time.Minute, 20*time.Minute))
	}
}
