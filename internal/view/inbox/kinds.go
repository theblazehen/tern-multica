package inbox

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// kind is the web's per-type label (packages/views/locales/en/inbox.json "types") plus the tone the
// TUI gives it. Tone is meaning only: failures error, blocked warning, finished success, a person
// asking for you accent, everything else neutral.
type kind struct {
	Label string
	Tone  ui.Tone
}

// kinds covers every InboxItemType in packages/core/types/inbox.ts.
var kinds = map[string]kind{
	"issue_assigned":                {"Assigned", ui.ToneAccent},
	"issue_subscribed":              {"Subscribed", ""},
	"issue_created":                 {"New issue", ""},
	"unassigned":                    {"Unassigned", ""},
	"assignee_changed":              {"Assignee changed", ""},
	"status_changed":                {"Status changed", ""},
	"priority_changed":              {"Priority changed", ""},
	"start_date_changed":            {"Start date changed", ""},
	"due_date_changed":              {"Due date changed", ""},
	"new_comment":                   {"New comment", ""},
	"mentioned":                     {"Mentioned", ui.ToneAccent},
	"doc_comment":                   {"New comment on a doc", ""},
	"doc_mentioned":                 {"Mentioned in a doc", ui.ToneAccent},
	"review_requested":              {"Review requested", ui.TonePending},
	"task_completed":                {"Run completed", ui.ToneSuccess},
	"task_failed":                   {"Run failed", ui.ToneError},
	"agent_blocked":                 {"Agent blocked", ui.ToneWarning},
	"agent_completed":               {"Agent completed", ui.ToneSuccess},
	"reaction_added":                {"Reacted", ""},
	"quick_create_done":             {"Created with agent", ui.ToneSuccess},
	"quick_create_failed":           {"Create with agent failed", ui.ToneError},
	"quick_create_unconfirmed":      {"Create with agent unconfirmed", ui.ToneWarning},
	"autopilot_paused":              {"Autopilot paused", ui.ToneWarning},
	"autopilot_quota_exceeded":      {"Autopilot run limit reached", ui.ToneWarning},
	"app_tool_calls_quota_exceeded": {"App call limit reached", ui.ToneWarning},
	"children_done":                 {"Sub-issues finished", ui.ToneSuccess},
	"blockers_done":                 {"Waiting tasks ended", ui.ToneSuccess},
	"project_owner_joined":          {"Owner joined project", ""},
	"app_action_requested":          {"Needs your confirmation", ui.ToneAccent},
	"app_action_reminder":           {"Confirmation expiring soon", ui.ToneWarning},
	"app_connect_requested":         {"Connect an app", ui.ToneAccent},
	"app_action_result":             {"App action result", ""},
}

// TypeLabel is the web's label for a notification type; unknown types fall back to the humanised key.
func TypeLabel(typ string) string {
	if k, ok := kinds[typ]; ok {
		return k.Label
	}
	return kit.Humanize(typ)
}

// TypeTone is the tone a type's label is drawn in ("" neutral).
func TypeTone(typ string) ui.Tone { return kinds[typ].Tone }

// Names resolves ids in details to display names.
type Names interface {
	Actor(typ, id string) string
	Status(key string) string
}

// details decodes an item's details object (nil-safe). Values stay any: stage arrives as a number.
func details(it *domain.InboxItem) map[string]any {
	var m map[string]any
	if len(it.Details) > 0 {
		_ = json.Unmarshal(it.Details, &m)
	}
	return m
}

func dstr(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func singleLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// shortDate renders a calendar date ("2026-12-09" or RFC3339) as "Dec 9" without shifting the day.
func shortDate(s string) string {
	if len(s) >= 10 {
		if t, err := time.Parse("2006-01-02", s[:10]); err == nil {
			return t.Format("Jan 2")
		}
	}
	return s
}

// priorityLabels follows packages/views/issues/utils/priority-label.ts (en).
var priorityLabels = map[string]string{"urgent": "Urgent", "high": "High", "medium": "Medium", "low": "Low", "none": "No priority"}

// DetailLabel is the row's one-line description, built from details exactly as the web's
// InboxDetailLabel (packages/views/inbox/components/inbox-detail-label.tsx) does.
func DetailLabel(it *domain.InboxItem, n Names) string {
	d := details(it)
	label := TypeLabel(it.Type)
	switch it.Type {
	case "status_changed":
		if to := dstr(d, "to"); to != "" {
			return "Set status to " + n.Status(to)
		}
	case "priority_changed":
		if to := dstr(d, "to"); to != "" {
			p, ok := priorityLabels[to]
			if !ok {
				p = kit.Humanize(to)
			}
			return "Set priority to " + p
		}
	case "issue_assigned", "assignee_changed":
		if id := dstr(d, "new_assignee_id"); id != "" {
			typ := dstr(d, "new_assignee_type")
			if typ == "" {
				typ = "member"
			}
			return "Assigned to " + n.Actor(typ, id)
		}
	case "unassigned":
		return "Removed assignee"
	case "start_date_changed":
		if to := dstr(d, "to"); to != "" {
			return "Set start date to " + shortDate(to)
		}
		return "Removed start date"
	case "due_date_changed":
		if to := dstr(d, "to"); to != "" {
			return "Set due date to " + shortDate(to)
		}
		return "Removed due date"
	case "new_comment":
		if it.Body != nil && strings.TrimSpace(*it.Body) != "" {
			return singleLine(*it.Body)
		}
	case "reaction_added":
		if e := dstr(d, "emoji"); e != "" {
			return "Reacted " + e + " to your comment"
		}
	case "quick_create_done":
		if id := dstr(d, "identifier"); id != "" {
			return "Created with agent: " + id
		}
	case "quick_create_failed":
		if det := quickCreateDetail(it, d); det != "" {
			return "Failed: " + det
		}
	case "quick_create_unconfirmed":
		if det := quickCreateDetail(it, d); det != "" {
			return det
		}
	case "autopilot_quota_exceeded":
		return "Run blocked because the limit was reached"
	case "app_tool_calls_quota_exceeded":
		return "Agents can no longer run app tools this month"
	case "children_done":
		if st := dstr(d, "stage"); st != "" {
			return "Stage " + st + "'s sub-issues finished"
		}
	}
	return label
}

func quickCreateDetail(it *domain.InboxItem, d map[string]any) string {
	if e := singleLine(dstr(d, "error")); e != "" {
		return e
	}
	if it.Body != nil {
		return singleLine(*it.Body)
	}
	return ""
}
