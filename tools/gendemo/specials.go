package main

import (
	"fmt"
	"time"
)

const m = time.Minute
const h = time.Hour

// addSpecials adds the scripted issues the screenshots and tests lean on: the v2 onboarding epic
// (NW-42) with staged sub-issues, live and failed agent runs, aged reviews and blockers, the
// viewer's own work, dated issues for the gantt and an epic with both sub-issues and blockers.
func addSpecials() {
	sp := func(is *issue) *issue { is.special = true; return add(is) }

	// The v2 onboarding epic and its stages.
	sp(&issue{key: "onboarding", title: "Ship the v2 onboarding flow", kind: "f", status: "in_review", priority: "high", assignee: "atlas", creator: "maya",
		project: "web", labels: []string{"feature", "frontend"}, age: 78 * day, statusAge: 2 * h, start: new(-21), due: new(4),
		desc: "New workspaces land in an empty list today and a third of them never create a second issue. v2 walks people through the first ten minutes.\n\n" +
			"## Goals\n- Name the workspace and invite teammates in the first minute\n- Seed a sample project so the board is never empty\n- A checklist in the sidebar that tracks the first five actions\n\n" +
			"## Stages\n1. Welcome screen and invites (done)\n2. Sample project, checklist, copy and illustrations\n3. Analytics for every step\n\n" +
			"## Rollout\nBehind the `onboarding_v2` flag. 10% of new workspaces on day one, everyone after a week if activation does not drop.\n\n" +
			"```ts\nif (flags.onboarding_v2 && workspace.createdAt > LAUNCH) {\n  return <OnboardingV2 workspace={workspace} />\n}\n```",
		runs: []runSpec{
			{status: "completed", start: 30 * day, dur: 22 * m, output: "Stage 1 is merged; opened the stage 2 sub-issues."},
			{status: "failed", start: 9 * day, dur: 6 * m, err: "tests failed: Checklist.test.tsx expected 5 steps, got 4"},
			{status: "completed", start: 9*day - 40*m, dur: 31 * m, output: "Fixed the checklist step count and rebased on main."},
			{status: "completed", start: 2*h + 26*m, dur: 24 * m, transcript: true, trigger: "@Atlas all stage 2 PRs are merged, can you wrap this up for review?",
				output: "Opened #512 with the flag wiring and the rollout config; moved NW-42 to In Review."},
		},
		pr: &prSpec{state: "open", checks: "passed"},
		comments: []commentSpec{
			{key: "kick", who: "maya", age: 77 * day, text: "Kicking this off. @Atlas please break it into stages; Pixel owns the copy and illustrations."},
			{key: "plan", who: "atlas", age: 77*day - 20*m, text: "Split into six sub-issues over three stages. Stage 1 can start now; stage 2 waits for the welcome screen.", reactions: []string{"maya:👍"}},
			{key: "q", who: "priya", age: 20 * day, text: "Should the checklist be dismissible? Some admins will not want it."},
			{key: "a", who: "maya", age: 20*day - 2*h, parent: "q", resolved: true, text: "Yes, with a \"Hide checklist\" item in the menu. It comes back from the help menu."},
			{key: "wrap", who: "maya", age: 2*h + 27*m, text: "@Atlas all stage 2 PRs are merged, can you wrap this up for review?"},
			{key: "done", who: "atlas", age: 2 * h, reactions: []string{"maya:🎉", "priya:👀"}, text: "Ready for review: [#512](https://github.com/northwind-demo/web/pull/512) wires the flow behind `onboarding_v2`.\n\n" +
				"**What changed**\n- `OnboardingV2` replaces the empty state for workspaces created after the launch date\n- The checklist reads its steps from `onboarding/steps.ts`, so analytics (stage 3) can hook in later\n- Rollout config: 10% on day one, then 100% after 7 days\n\n" +
				"**Checks**\n```\n ✓ src/onboarding/steps.test.tsx (14 tests)\n ✓ src/onboarding/Checklist.test.tsx (6 tests)\n Tests  20 passed (20)\n```\n\n" +
				"Stage 3 (analytics events) is still blocked on the checklist sub-issue; I left it out of this PR."},
		}})
	sp(&issue{key: "ob-welcome", title: "Onboarding: welcome screen with workspace name prompt", kind: "f", status: "done", priority: "high", assignee: "atlas", creator: "atlas",
		project: "web", labels: []string{"feature", "frontend"}, age: 76 * day, statusAge: 52 * day, parent: "onboarding", stage: 1,
		runs: []runSpec{{status: "completed", start: 52*day + 40*m, dur: 34 * m}}, pr: &prSpec{state: "merged", checks: "passed"}})
	sp(&issue{key: "ob-invite", title: "Onboarding: invite teammates step", kind: "f", status: "done", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "web", labels: []string{"feature", "frontend"}, age: 76*day - h, statusAge: 47 * day, parent: "onboarding", stage: 1,
		runs: []runSpec{{status: "completed", start: 47*day + 30*m, dur: 26 * m}}, pr: &prSpec{state: "merged", checks: "passed"}})
	sp(&issue{key: "ob-sample", title: "Onboarding: seed a sample project on first login", kind: "f", status: "done", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "web", labels: []string{"feature", "backend"}, age: 22 * day, statusAge: 11 * day, parent: "onboarding", stage: 2, start: new(-18), due: new(-10),
		runs: []runSpec{{status: "completed", start: 11*day + 50*m, dur: 41 * m}}, pr: &prSpec{state: "merged", checks: "passed"}})
	sp(&issue{key: "ob-checklist", title: "Onboarding: progress checklist in the sidebar", kind: "f", status: "in_review", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "web", labels: []string{"feature", "frontend", "design"}, age: 22*day - h, statusAge: 5 * h, parent: "onboarding", stage: 2, start: new(-9), due: new(1),
		runs: []runSpec{{status: "completed", start: 5*h + 30*m, dur: 27 * m, transcript: true}}, pr: &prSpec{state: "open", checks: "passed"},
		comments: []commentSpec{{key: "q", who: "atlas", age: 5 * h, text: "PR is up. One open question: should finished steps collapse, or stay visible with a check mark?"}}})
	sp(&issue{key: "ob-copy", title: "Onboarding: copy review and empty-state illustrations", kind: "f", status: "in_progress", priority: "medium", assignee: "pixel", creator: "maya",
		project: "web", labels: []string{"design", "frontend"}, age: 21 * day, statusAge: 6 * m, parent: "onboarding", stage: 2, start: new(-5), due: new(3),
		runs:     []runSpec{{status: "running", start: 6 * m, transcript: true, trigger: "@Pixel please do a copy pass and the three empty-state illustrations."}},
		comments: []commentSpec{{key: "ask", who: "maya", age: 7 * m, text: "@Pixel please do a copy pass and the three empty-state illustrations. Tone: friendly, short, no exclamation marks."}}})
	sp(&issue{key: "ob-analytics", title: "Onboarding: analytics events for each step", kind: "f", status: "blocked", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "web", labels: []string{"feature", "backend"}, age: 21*day - h, statusAge: 2 * h, parent: "onboarding", stage: 3, blockers: []string{"ob-checklist"},
		comments: []commentSpec{{key: "blk", who: "atlas", age: 2 * h, text: "Blocked until the checklist lands: the events hang off its step ids."}}})

	// Live runs.
	sp(&issue{key: "retry", title: "Checkout: retry failed card payments with exponential backoff", kind: "f", status: "in_progress", priority: "high", assignee: "atlas", creator: "tomas",
		project: "billing", labels: []string{"feature", "backend"}, age: 3 * day, statusAge: 14 * m,
		desc:     "Failed charges are retried once after 24 h today. Move to a schedule with backoff and stop after four attempts.\n\n```go\nvar Schedule = []time.Duration{1 * time.Hour, 6 * time.Hour, 24 * time.Hour, 72 * time.Hour}\n```\n\n- [ ] Retry worker reads the schedule\n- [ ] Customer email after the last attempt\n- [ ] Metrics: retries, recoveries, give-ups",
		runs:     []runSpec{{status: "running", start: 14 * m, transcript: true, trigger: "@Atlas go ahead, the schedule in the description is agreed."}},
		comments: []commentSpec{{key: "go", who: "tomas", age: 15 * m, text: "@Atlas go ahead, the schedule in the description is agreed."}}})
	sp(&issue{key: "deeplink", title: "Fix crash when opening a deep link while logged out", kind: "b", status: "in_progress", priority: "urgent", assignee: "atlas", creator: "sam",
		project: "mobile", labels: []string{"bug", "mobile", "customer-reported"}, age: 5 * h, statusAge: 32 * m,
		desc: "Opening `northwind://issue/NW-12` from an email while logged out crashes the app on launch.\n\n" + bugLogs["mobile"] + "\n\n## Expected\nShow the login screen, then continue to the issue.",
		runs: []runSpec{{status: "running", start: 32 * m, transcript: true}}})
	sp(&issue{key: "queue", title: "Migrate background jobs to the new queue workers", kind: "c", status: "in_progress", priority: "high", assignee: "atlas", creator: "tomas",
		project: "platform", labels: []string{"infra", "backend"}, age: 26 * h, statusAge: 70 * m,
		runs: []runSpec{{status: "running", start: 70 * m, transcript: true}}})

	// Failures.
	sp(&issue{key: "export", title: "Nightly export of invoices to the data warehouse", kind: "c", status: "in_progress", priority: "urgent", assignee: "atlas", creator: "tomas",
		project: "billing", labels: []string{"backend", "infra"}, age: 20 * h, statusAge: 50 * m,
		runs:     []runSpec{{status: "failed", start: 39 * m, dur: 4 * m, transcript: true, err: "ERROR: permission denied for schema finance (SQLSTATE 42501)"}},
		comments: []commentSpec{{key: "fail", who: "atlas", age: 34 * m, text: "The run failed: the export role has no access to the `finance` schema. I stopped before writing anything.\n\n```sql\nGRANT USAGE ON SCHEMA finance TO warehouse_export;\nGRANT SELECT ON ALL TABLES IN SCHEMA finance TO warehouse_export;\n```\n\nCan someone with admin rights run this? I'll retry afterwards."}}})
	sp(&issue{key: "sdk35", title: "Bump the Android target SDK to 35", kind: "c", status: "todo", priority: "medium", assignee: "atlas", creator: "sam",
		project: "mobile", labels: []string{"mobile"}, age: 3 * day, statusAge: 7 * h,
		runs: []runSpec{{status: "failed", start: 7*h + 9*m, dur: 9 * m, transcript: true, err: "Execution failed for task ':app:compileReleaseKotlin': unresolved reference: FLAG_IMMUTABLE"}}})

	// Reviews of different ages.
	sp(&issue{key: "pricing", title: "Pricing page: annual and monthly toggle", kind: "f", status: "in_review", priority: "high", assignee: "atlas", creator: "priya",
		project: "web", labels: []string{"feature", "frontend"}, age: 4 * day, statusAge: 26 * h, start: new(-3), due: new(2),
		runs: []runSpec{{status: "completed", start: 26*h + 30*m, dur: 25 * m}}, pr: &prSpec{state: "open", checks: "failed"},
		comments: []commentSpec{{key: "lint", who: "atlas", age: 26 * h, text: "PR is up, but the lint check fails on an unrelated file (`legacy/carousel.js`). Fix it here or separately?"}}})
	sp(&issue{key: "ratelimit", title: "Rate-limit the public API per token", kind: "f", status: "in_review", priority: "high", assignee: "tomas", creator: "tomas",
		project: "platform", labels: []string{"feature", "backend", "security"}, age: 6 * day, statusAge: 3 * day, pr: &prSpec{state: "open", checks: "passed"}})
	sp(&issue{key: "darkmode", title: "Dark mode for the settings screens", kind: "f", status: "in_review", priority: "low", assignee: "pixel", creator: "sam",
		project: "mobile", labels: []string{"design", "mobile"}, age: 14 * day, statusAge: 9 * day,
		runs: []runSpec{{status: "completed", start: 9*day + 40*m, dur: 36 * m}}, pr: &prSpec{state: "open", checks: "passed"}})
	sp(&issue{key: "quickstart", title: "Docs: quickstart for the REST API", kind: "d", status: "in_review", priority: "medium", assignee: "maya", creator: "maya",
		project: "docs", labels: []string{"docs"}, age: 5 * day, statusAge: 2 * day})

	// Blockers.
	sp(&issue{key: "tokenise", title: "Tokenise cards with the new payment provider SDK", kind: "c", status: "in_progress", priority: "high", assignee: "tomas", creator: "tomas",
		project: "billing", labels: []string{"backend", "security"}, age: 9 * day, statusAge: 4 * day, start: new(-4), due: new(6)})
	sp(&issue{key: "applepay", title: "Apple Pay in the iOS checkout", kind: "f", status: "blocked", priority: "medium", assignee: "sam", creator: "sam",
		project: "mobile", labels: []string{"feature", "mobile"}, age: 8 * day, statusAge: 2 * day, blockers: []string{"tokenise"},
		comments: []commentSpec{{key: "blk", who: "sam", age: 2 * day, text: "Blocked until card tokenisation moves to the new SDK."}}})
	sp(&issue{key: "replicas", title: "Load test the read replicas", kind: "c", status: "in_progress", priority: "medium", assignee: "tomas", creator: "tomas",
		project: "platform", labels: []string{"infra", "performance"}, age: 10 * day, statusAge: 3 * day})
	sp(&issue{key: "pg16", title: "Upgrade Postgres to 16 in production", kind: "c", status: "blocked", priority: "high", assignee: "atlas", creator: "tomas",
		project: "platform", labels: []string{"infra"}, age: 12 * day, statusAge: 6 * day, blockers: []string{"replicas"},
		runs:     []runSpec{{status: "failed", start: 6*day + 12*m, dur: 8 * m, transcript: true, err: "pg_upgrade --check: database \"analytics\" uses the extension \"timescaledb\" 2.9, which is not available for 16"}},
		comments: []commentSpec{{key: "fail", who: "atlas", age: 6 * day, text: "The pre-flight check failed on the `analytics` database (extension version). Parking this until the replica load test shows we can fail over safely."}}})

	// The viewer's own work.
	sp(&issue{key: "tls", title: "Renew the TLS certificate for the status page", kind: "c", status: "todo", priority: "urgent", assignee: "maya", creator: "tomas",
		project: "platform", labels: []string{"infra", "security"}, age: 14 * day, statusAge: 14 * day, due: new(-1)})
	sp(&issue{key: "copydeck", title: "Review the onboarding copy deck", kind: "c", status: "todo", priority: "high", assignee: "maya", creator: "priya",
		project: "web", labels: []string{"design"}, age: 1 * day, statusAge: 20 * h, due: new(0)})
	sp(&issue{key: "roadmap", title: "Draft the Q1 roadmap", kind: "c", status: "backlog", priority: "medium", assignee: "maya", creator: "maya",
		age: 2 * day, statusAge: 2 * day, due: new(5)})
	sp(&issue{key: "interviews", title: "Customer interviews: billing settings", kind: "c", status: "in_progress", priority: "medium", assignee: "maya", creator: "maya",
		project: "billing", labels: []string{"customer-reported"}, age: 6 * day, statusAge: 3 * day, start: new(-3), due: new(8),
		desc: "Five calls with admins on the Business plan.\n\n| Customer | Date | Notes |\n|---|---|---|\n| Acme Robotics | Mon | wants invoices per team |\n| Blue Harbor | Tue | confused by proration |\n| Kestrel Labs | Wed | asked for PO numbers |"})

	// Gantt: the website relaunch content work, with spans around today.
	sp(&issue{key: "content", title: "Website relaunch: content migration", kind: "c", status: "in_progress", priority: "high", assignee: "priya", creator: "priya",
		project: "web", labels: []string{"frontend"}, age: 40 * day, statusAge: 18 * day, start: new(-18), due: new(14)})
	sp(&issue{key: "hero", title: "Homepage hero and navigation redesign", kind: "f", status: "in_progress", priority: "high", assignee: "priya", creator: "priya",
		project: "web", labels: []string{"design", "frontend"}, age: 12 * day, statusAge: 9 * day, start: new(-10), due: new(6), parent: "content"})
	sp(&issue{key: "blog", title: "Move the blog to the new CMS", kind: "c", status: "todo", priority: "medium", assignee: "sam", creator: "priya",
		project: "web", labels: []string{"frontend"}, age: 10 * day, statusAge: 10 * day, start: new(3), due: new(17), parent: "content"})
	sp(&issue{key: "launchlist", title: "Launch checklist for the new site", kind: "c", status: "done", priority: "medium", assignee: "maya", creator: "maya",
		project: "web", age: 24 * day, statusAge: 4 * day, start: new(-20), due: new(-4)})
	sp(&issue{key: "a11y", title: "Accessibility audit of the key pages", kind: "c", status: "todo", priority: "medium", assignee: "pixel", creator: "priya",
		project: "web", labels: []string{"design", "frontend"}, age: 6 * day, statusAge: 6 * day, start: new(7), due: new(2)}) // inverted: due before start
	sp(&issue{key: "redirects", title: "Redirects from the old URLs", kind: "c", status: "backlog", priority: "low", creator: "priya",
		project: "web", labels: []string{"frontend"}, age: 5 * day, statusAge: 5 * day, start: new(12), due: new(24), parent: "content"})
	sp(&issue{key: "images", title: "Responsive images and lazy loading", kind: "c", status: "in_progress", priority: "medium", assignee: "priya", creator: "priya",
		project: "web", labels: []string{"frontend", "performance"}, age: 4 * day, statusAge: 3 * day, start: new(-3), due: new(11)})
	// Agent-owned backlog issue: moving it out of backlog starts a run.
	sp(&issue{key: "sharesheet", title: "Port the share sheet to the new design system", kind: "c", status: "backlog", priority: "low", assignee: "atlas", creator: "sam",
		project: "mobile", labels: []string{"mobile", "design"}, age: 4 * day, statusAge: 4 * day})

	// Epics for generic sub-issues.
	sp(&issue{key: "mobile2", title: "Mobile 2.0 release", kind: "f", status: "in_progress", priority: "high", assignee: "sam", creator: "sam",
		project: "mobile", labels: []string{"mobile"}, age: 70 * day, statusAge: 40 * day, start: new(-40), due: new(30)})
	sp(&issue{key: "annual", title: "Annual billing launch", kind: "f", status: "in_progress", priority: "high", assignee: "tomas", creator: "maya",
		project: "billing", labels: []string{"feature"}, age: 60 * day, statusAge: 30 * day, start: new(-30), due: new(45)})

	// An epic with both sub-issues and blockers (window and frontier views).
	sp(&issue{key: "search", title: "Move search to the new indexing service", kind: "c", status: "todo", priority: "high", assignee: "atlas", creator: "tomas",
		project: "platform", labels: []string{"backend", "performance"}, age: 30 * day, statusAge: 20 * h, blockers: []string{"queue", "replicas"},
		desc: "The current indexer runs inside the API process and stalls under load. Move indexing to the new service in three steps; each step ships on its own."})
	sp(&issue{key: "search1", title: "Search: dual-write documents to the new index", kind: "c", status: "in_progress", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "platform", labels: []string{"backend"}, age: 29 * day, statusAge: 6 * h, parent: "search", stage: 1,
		runs: []runSpec{{status: "completed", start: 6*h + 20*m, dur: 19 * m, output: "Dual-write is behind a flag; waiting for the queue migration before turning it on."}}})
	sp(&issue{key: "search2", title: "Search: backfill historical documents", kind: "c", status: "todo", priority: "medium", assignee: "atlas", creator: "atlas",
		project: "platform", labels: []string{"backend"}, age: 29*day - m, statusAge: 29 * day, parent: "search", stage: 2, blockers: []string{"search1"}})
	sp(&issue{key: "search3", title: "Search: remove the legacy indexer", kind: "c", status: "backlog", priority: "low", assignee: "tomas", creator: "atlas",
		project: "platform", labels: []string{"backend"}, age: 29*day - 2*m, statusAge: 29 * day, parent: "search", stage: 2})
}

// Issues opened by the triage and changelog autopilots (their runs link to them).
var triageTitles = []string{
	"Login button does nothing on Firefox 133",
	"CSV export misses custom fields",
	"Feature request: Slack notifications for mentions",
	"Mentions autocomplete is slow in large workspaces",
	"Issue links in emails point to the old domain",
	"Feature request: bulk edit due dates",
	"Board columns reset their width after reload",
	"Attachment previews fail for HEIC images",
	"API returns 500 for an empty label name",
	"Question: can agents run on our own hardware?",
}

// changelogWeeks are the completed weekly changelog runs, in weeks before the latest Monday run
// (the three newest runs failed and paused the autopilot).
var changelogWeeks = []int{3, 4, 5, 6, 7}

func addAutopilotIssues() {
	for i, t := range triageTitles {
		age := 20*m + time.Duration(i)*(9*h+time.Duration(i*37)*m)
		status := "done"
		if i == 0 {
			status = "todo"
		}
		add(&issue{key: fmt.Sprintf("triage%d", i), title: "Triage: " + t, kind: "c", status: status, priority: "none", assignee: "atlas", creator: "atlas",
			age: age, statusAge: max(age-8*m, 0), special: true,
			desc: fmt.Sprintf("Opened by the **Triage new issues** autopilot from a GitHub issue.\n\n> %s\n\nCheck for duplicates, label it, set a priority and assign an owner.", t),
			runs: []runSpec{{status: "completed", start: age - 30*time.Second, dur: 3*m + time.Duration(i*17)*time.Second,
				output: "Labelled, prioritised and assigned. No duplicate found."}}})
	}
	for _, w := range changelogWeeks {
		mon := prevMonday(8).AddDate(0, 0, -7*w)
		age := now.Sub(mon)
		add(&issue{key: fmt.Sprintf("changelog%d", w), title: "Weekly changelog draft (" + date(mon) + ")", kind: "d", status: "done", priority: "low", assignee: "atlas", creator: "atlas",
			project: "docs", labels: []string{"docs"}, age: age, statusAge: age - 2*h, special: true,
			desc: "Opened by the **Weekly changelog draft** autopilot. Draft the changelog from last week's merged pull requests, grouped by area.",
			runs: []runSpec{{status: "completed", start: age - 10*time.Second, dur: 12 * m, output: "Drafted the changelog; Maya approved it."}}})
	}
}

// prevMonday is the latest Monday hour:00 UTC at or before now.
func prevMonday(hour int) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC)
	for t.After(now) || t.Weekday() != time.Monday {
		t = t.AddDate(0, 0, -1)
	}
	return t
}
