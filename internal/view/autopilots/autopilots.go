// Package autopilots is the Autopilots view: the list with scopes, filters and sorts, the
// detail with properties, prompt, triggers and run history, and the actions the web offers: enable/disable,
// run now (confirmed: it starts an agent), create, edit, delete, add/edit/delete triggers, show/copy and
// rotate webhook URLs. Runs stay read-only history; a run's issue opens in the shared IssuePanel.
package autopilots

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
	"github.com/theblazehen/tern-multica/internal/store"
	"github.com/theblazehen/tern-multica/internal/view/search"
)

//go:embed autopilots.css
var css string

func init() {
	app.RegisterView("autopilots", func() app.View { return newView() })
	app.RegisterStyle("50-autopilots", css)
}

type focus int

const (
	onList focus = iota
	onDetail
	onIssue
)

type view struct {
	mu        sync.Mutex
	lastWrite chan struct{} // closed when the latest write started by serial finishes

	focus focus
	scope string
	filt  filters
	by    sortField
	desc  bool
	sel   string // selected autopilot id
	row   string // detail cursor: "t:<trigger id>", "r:<run id>" or "skipped"

	skippedOpen bool
	reveal      map[string]bool // trigger id → URL shown

	pick   *kit.Pick
	pickDo func(c *app.Ctx, ids []string)

	fm       *form
	fmSubmit func(c *app.Ctx)
	preview  cronPreview

	conf  *confirm
	sheet *sheet

	panel app.IssuePanel
	srch  *search.Overlay
}

func newView() *view {
	return &view{scope: "all", filt: filters{}, by: sortLast, desc: true, reveal: map[string]bool{}, srch: search.New()}
}

func (*view) ID() string    { return "autopilots" }
func (*view) Title() string { return "Autopilots" }

func (v *view) Badge(c *app.Ctx) string {
	as, st := c.Store.Autopilots()
	if !st.Loaded {
		return ""
	}
	n := 0
	for i := range as {
		if as[i].Status == "active" {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func (v *view) Capturing() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.capturing()
}

func (v *view) capturing() bool {
	return v.fm != nil || v.conf != nil || v.sheet != nil || v.pick.Open() || v.srch.Capturing() ||
		(v.focus == onIssue && v.panel != nil && v.panel.Capturing())
}

// Open shows an issue (a run's issue) in the embedded panel.
func (v *view) Open(c *app.Ctx, ident string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.openIssue(c, ident)
}

func (v *view) openIssue(c *app.Ctx, ident string) bool {
	if ident == "" || app.NewIssuePanel == nil {
		return false
	}
	if v.panel == nil {
		v.panel = app.NewIssuePanel()
	}
	v.panel.Open(c, ident)
	v.focus = onIssue
	return true
}

// Selected implements app.Selector: the issue open in the panel while it has focus, else the issue of
// the run under the detail cursor (its identifier, the uuid until the issue loads); "" otherwise.
func (v *view) Selected(c *app.Ctx) string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.focus == onIssue && v.panelIdent() != "" {
		return v.panelIdent()
	}
	if v.focus != onDetail || !strings.HasPrefix(v.row, "r:") {
		return ""
	}
	list, _ := v.rows(c)
	a := v.selected(c, list)
	if a == nil {
		return ""
	}
	return v.runIssue(c, a.ID)
}

// runIssue is the issue of the run under the detail cursor: its identifier, the uuid until the issue
// loads; "" when the cursor is not on a run or the run has no issue.
func (v *view) runIssue(c *app.Ctx, apID string) string {
	if !strings.HasPrefix(v.row, "r:") {
		return ""
	}
	r := v.run(c, apID, strings.TrimPrefix(v.row, "r:"))
	if r == nil || r.IssueID == nil || *r.IssueID == "" {
		return ""
	}
	if ident, _ := issueRef(c, *r.IssueID); ident != "" {
		return ident
	}
	return *r.IssueID
}

// ---- data helpers ----

func (v *view) rows(c *app.Ctx) ([]domain.Autopilot, store.State) {
	as, st := c.Store.Autopilots()
	return visible(as, v.scope, v.filt, v.by, v.desc), st
}

func (v *view) selected(c *app.Ctx, list []domain.Autopilot) *domain.Autopilot {
	for i := range list {
		if list[i].ID == v.sel {
			return &list[i]
		}
	}
	if len(list) > 0 {
		v.sel = list[0].ID
		return &list[0]
	}
	return nil
}

func idx(list []domain.Autopilot, id string) int {
	for i := range list {
		if list[i].ID == id {
			return i
		}
	}
	return 0
}

// detailRows is the detail cursor's order: triggers, shown runs, the skipped group (and its runs when open).
func (v *view) detailRows(c *app.Ctx, id string) []string {
	var out []string
	if d, st := c.Store.Autopilot(id); st.Loaded {
		for _, t := range d.Triggers {
			out = append(out, "t:"+t.ID)
		}
	}
	runs, _ := c.Store.AutopilotRuns(id)
	shown, skipped := splitRuns(runs)
	for _, r := range shown {
		out = append(out, "r:"+r.ID)
	}
	if len(skipped) > 0 {
		out = append(out, "skipped")
		if v.skippedOpen {
			for _, r := range skipped {
				out = append(out, "r:"+r.ID)
			}
		}
	}
	return out
}

func (v *view) trigger(c *app.Ctx, apID, tid string) *domain.AutopilotTrigger {
	d, _ := c.Store.Autopilot(apID)
	for i := range d.Triggers {
		if d.Triggers[i].ID == tid {
			return &d.Triggers[i]
		}
	}
	return nil
}

func (v *view) run(c *app.Ctx, apID, rid string) *domain.AutopilotRun {
	runs, _ := c.Store.AutopilotRuns(apID)
	for i := range runs {
		if runs[i].ID == rid {
			return &runs[i]
		}
	}
	return nil
}

// issueIdent resolves a run's issue uuid to its identifier via the cached issue set (the detail entry
// loads lazily when the issue is not in the set).
func issueRef(c *app.Ctx, id string) (ident, title string) {
	if id == "" {
		return "", ""
	}
	is, st := c.Store.Issue(id)
	if st.Loaded || is.Identifier != "" {
		return is.Identifier, is.Title
	}
	return "", ""
}

func webhookURL(c *app.Ctx, t *domain.AutopilotTrigger) string {
	if t.WebhookURL != nil && *t.WebhookURL != "" {
		return *t.WebhookURL
	}
	if t.WebhookPath != nil && *t.WebhookPath != "" {
		return strings.TrimRight(c.Store.Client().Config().ServerURL, "/") + *t.WebhookPath
	}
	return ""
}

func newKey() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "tern-multica-" + hex.EncodeToString(b[:])
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// errText turns API errors into a sentence for a toast.
func errText(err error) string {
	var ae *api.Error
	if errors.As(err, &ae) {
		if errors.Is(err, api.ErrRateLimited) && ae.RetryAfter > 0 {
			return fmt.Sprintf("Run quota reached; try again in %s", kit.Span(ae.RetryAfter))
		}
		if errors.Is(err, api.ErrForbidden) {
			return "Not allowed: " + ae.Message
		}
		if ae.Message != "" {
			return ae.Message
		}
	}
	return err.Error()
}

// ---- labels ----

func modeLabel(m string) string {
	switch m {
	case "create_issue":
		return "Create issue"
	case "run_only":
		return "Run only"
	}
	return m
}

// runDot is the web's last-run dot color (autopilots-page.tsx runStatusDotClass): the data-t of an
// ap-dot / ap-run glyph.
func runDot(s string) string {
	switch s {
	case "completed", "issue_created":
		return "success"
	case "failed":
		return "danger"
	case "skipped":
		return "warning"
	case "running":
		return "brand"
	}
	return "muted"
}

// kindIcon is a trigger kind's icon (the web's Clock / Webhook / Zap).
func kindIcon(k string) ui.IconName {
	switch k {
	case "schedule":
		return ui.IconClock
	case "webhook":
		return ui.IconName("link")
	}
	return ui.IconName("bolt")
}

// presence is an assignee agent's presence dot: success when its runtime (or, without a runtime row,
// its own runtime availability) is online, warning when unstable; none for squads and offline agents.
func presence(c *app.Ctx, typ, id string) ui.Tone {
	if typ != "agent" {
		return ""
	}
	agents, _ := c.Store.Agents()
	for i := range agents {
		a := &agents[i]
		if a.ID != id {
			continue
		}
		avail := a.RuntimeAvailability
		if rts, st := c.Store.Runtimes(); st.Loaded {
			for j := range rts {
				if rts[j].ID == a.RuntimeID {
					avail = rts[j].Status
				}
			}
		}
		switch avail {
		case "online":
			return ui.ToneSuccess
		case "unstable":
			return ui.ToneWarning
		}
		return ""
	}
	return ""
}

// spanEl is a styled el span (classes in autopilots.css) with an optional tooltip and children.
func spanEl(class, title string, attrs map[string]any, kids ...tern.Element) tern.Element {
	return el.Span{Common: ui.Common{Title: title}, Class: class, Attrs: attrs, Children: kids}
}

// icon is a Tern icon with a role (ap.ico: 14 px muted).
func icon(name ui.IconName, role string) tern.Element {
	return ui.Icon{Common: ui.Common{Key: "i-" + string(name), Role: role}, Name: name}
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func runStatusLabel(s string) string {
	switch s {
	case "issue_created":
		return "Issue created"
	}
	return kit.Humanize(s)
}

func kindLabel(k string) string {
	switch k {
	case "schedule":
		return "Schedule"
	case "webhook":
		return "Webhook"
	case "api":
		return "API"
	}
	return k
}

// when formats a timestamp for tables: relative in the past ("3h ago"), weekday+time within a week ahead,
// date+time beyond.
func when(t domain.Time, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	if t.Before(now) {
		if now.Sub(t.Time) < time.Minute {
			return "just now"
		}
		return kit.Ago(t.Time, now) + " ago"
	}
	lt := t.Local()
	if t.Sub(now) < 6*24*time.Hour {
		return lt.Format("Mon 15:04")
	}
	return lt.Format("2 Jan 15:04")
}

func triggerSummary(t *domain.AutopilotTrigger) string {
	switch t.Kind {
	case "schedule":
		expr, tz := "", ""
		if t.CronExpression != nil {
			expr = *t.CronExpression
		}
		if t.Timezone != nil {
			tz = *t.Timezone
		}
		return DescribeCron(expr, tz)
	case "webhook":
		s := "Webhook"
		if t.Label != nil && *t.Label != "" {
			s += ": " + *t.Label
		}
		return s
	case "api":
		return "API (deprecated)"
	}
	return t.Kind
}

// listTrigger is the list's trigger cell: the first trigger's kind and its schedule in words (or the
// webhook label) when the detail is cached (it loads lazily per row), else the trigger kinds; kind ""
// with "Manual only" when there is none.
func listTrigger(c *app.Ctx, a *domain.Autopilot) (kind, text string) {
	if d, st := c.Store.Autopilot(a.ID); st.Loaded && len(d.Triggers) > 0 {
		parts := make([]string, 0, len(d.Triggers))
		for i := range d.Triggers {
			parts = append(parts, triggerSummary(&d.Triggers[i]))
		}
		return d.Triggers[0].Kind, strings.Join(parts, " + ")
	}
	if len(a.TriggerKinds) == 0 {
		return "", "Manual only"
	}
	parts := make([]string, len(a.TriggerKinds))
	for i, k := range a.TriggerKinds {
		parts[i] = kindLabel(k)
	}
	return a.TriggerKinds[0], strings.Join(parts, ", ")
}
