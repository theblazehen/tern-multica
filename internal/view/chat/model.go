package chat

import (
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// lastAt is when a session last spoke: its last message, else its update time.
func lastAt(s *domain.ChatSession) time.Time {
	if s.LastMessage != nil && !s.LastMessage.CreatedAt.IsZero() {
		return s.LastMessage.CreatedAt.Time
	}
	return s.UpdatedAt.Time
}

// orderSessions is the web's list order (K/chat/queries.ts): pinned first, then by last message,
// newest first. Archived sessions are split out (they list under "Archived").
func orderSessions(all []domain.ChatSession) (active, archived []domain.ChatSession) {
	for _, s := range all {
		if s.Status == "archived" {
			archived = append(archived, s)
		} else {
			active = append(active, s)
		}
	}
	by := func(l []domain.ChatSession) {
		sort.SliceStable(l, func(a, b int) bool {
			if l[a].Pinned != l[b].Pinned {
				return l[a].Pinned
			}
			return lastAt(&l[a]).After(lastAt(&l[b]))
		})
	}
	by(active)
	by(archived)
	return active, archived
}

// inFlight reports a pending turn the server is still working on.
func inFlight(p domain.PendingChatTask) bool {
	if p.TaskID == "" {
		return false
	}
	switch p.Status {
	case domain.TaskQueued, domain.TaskDispatched, domain.TaskRunning, domain.TaskWaitingLocal, "":
		return true
	}
	return false
}

// Send modes while composing.
const (
	ModeSend    = "send"    // nothing in flight: a new turn
	ModeSteer   = "steer"   // add to the current run (the agent reads it after its current step)
	ModeQueue   = "queue"   // handled in a new run after this one
	ModeBlocked = "blocked" // the server cannot queue: wait for the reply
)

// sendMode mirrors the web composer (chat-input.tsx willSteer): with a turn in flight, a text-only
// message steers when the server says the run can take a supplement, otherwise it queues; a message
// carrying a slash-skill link never steers.
func sendMode(p domain.PendingChatTask, text string) string {
	if !inFlight(p) {
		return ModeSend
	}
	if !p.SupportsQueue {
		return ModeBlocked
	}
	if p.CanSupplement && !strings.Contains(text, "](slash://skill/") {
		return ModeSteer
	}
	return ModeQueue
}

var linkRe = regexp.MustCompile(`\[([^\]\n]*)\]\((?:mention|slash)://[^)\s]*\)`)

// displayText renders mention and slash-skill links as bold labels ("**@Maya Chen**", "**/deploy**").
func displayText(s string) string { return linkRe.ReplaceAllString(s, "**$1**") }

var mdMarkRe = regexp.MustCompile("(?m)^\\s{0,3}(?:#{1,6}\\s+|>\\s?|[-*+]\\s+|\\d+\\.\\s+)|\\*\\*|__|`+")

// plainLine is a message as one line of plain text for a preview: links as their labels, markdown marks
// (headings, quotes, bullets, bold, code ticks) dropped, whitespace collapsed.
func plainLine(s string) string {
	s = linkRe.ReplaceAllString(s, "$1")
	s = mdMarkRe.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

// mentionLink is the markdown the server parses as a mention (server/internal/util/mention.go).
func mentionLink(label, typ, id string) string {
	return "[@" + escapeLabel(label) + "](mention://" + typ + "/" + id + ")"
}

// skillLink is the web's slash command markdown (views/editor/schema/slash-command.ts).
func skillLink(name, id string) string {
	return "[/" + escapeLabel(name) + "](slash://skill/" + id + ")"
}

func escapeLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`).Replace(s)
}

// agentChoices splits agents into the viewer's own and everyone else's ("My agents" / "Others",
// new-chat-button.tsx), dropping archived agents, each group by name.
func agentChoices(agents []domain.Agent, me string) (mine, others []domain.Agent) {
	for _, a := range agents {
		if !a.ArchivedAt.IsZero() || a.Status == "archived" {
			continue
		}
		if a.OwnerID != nil && *a.OwnerID == me && me != "" {
			mine = append(mine, a)
		} else {
			others = append(others, a)
		}
	}
	by := func(l []domain.Agent) {
		slices.SortStableFunc(l, func(a, b domain.Agent) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	}
	by(mine)
	by(others)
	return mine, others
}

// step is one line of a turn's timeline (the task transcript): thinking, a tool call with its result,
// intermediate text, or an error.
type step struct {
	ID     string
	Kind   string // thinking | tool | text | result | error
	Tool   string
	Target string
	Detail string
	Status ui.RunState
	Full   string // the line's full content when opened
}

// toolKeys are the inputs that name what a tool acted on, most telling first.
var toolKeys = []string{"command", "cmd", "file_path", "path", "pattern", "query", "url", "description", "prompt", "name"}

func toolTarget(in map[string]any) string {
	for _, k := range toolKeys {
		if s, ok := in[k].(string); ok && strings.TrimSpace(s) != "" {
			return kit.Trunc(s, 80)
		}
	}
	if len(in) > 0 {
		b, _ := json.Marshal(in)
		return kit.Trunc(string(b), 80)
	}
	return ""
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return kit.Trunc(s, 120)
}

// buildSteps turns a transcript into timeline steps plus the answer text (the last text entry, which
// the web shows as the reply rather than a step). live marks tool calls without a result as running.
func buildSteps(msgs []domain.TaskMessage, live bool) (steps []step, answer string) {
	ms := slices.Clone(msgs)
	sort.SliceStable(ms, func(a, b int) bool { return ms[a].Seq < ms[b].Seq })
	lastText := -1
	for i, m := range ms {
		if m.Type == "text" && strings.TrimSpace(m.Content) != "" {
			lastText = i
		}
	}
	byCall := map[string]int{}
	for i, m := range ms {
		id := "s" + strconv.Itoa(m.Seq)
		switch m.Type {
		case "thinking":
			if strings.TrimSpace(m.Content) == "" {
				continue
			}
			steps = append(steps, step{ID: id, Kind: "thinking", Detail: firstLine(m.Content), Status: ui.Done, Full: m.Content})
		case "tool_use":
			st := ui.Done
			if live {
				st = ui.Running
			}
			target := toolTarget(m.Input)
			if m.DetailsHidden {
				target = "details hidden"
			}
			full := ""
			if len(m.Input) > 0 {
				b, _ := json.MarshalIndent(m.Input, "", "  ")
				full = string(b)
			}
			byCall[m.CallID] = len(steps)
			steps = append(steps, step{ID: id, Kind: "tool", Tool: m.Tool, Target: target, Status: st, Full: full})
		case "tool_result":
			out := m.Output
			if out == "" {
				out = m.Content
			}
			if j, ok := byCall[m.CallID]; ok && m.CallID != "" {
				steps[j].Status = ui.Done
				steps[j].Detail = firstLine(out)
				if out != "" {
					steps[j].Full = strings.TrimSpace(steps[j].Full + "\n\n" + out)
				}
				continue
			}
			steps = append(steps, step{ID: id, Kind: "result", Tool: m.Tool, Detail: firstLine(out), Status: ui.Done, Full: out})
		case "text":
			if i == lastText {
				answer = m.Content
				continue
			}
			if strings.TrimSpace(m.Content) == "" {
				continue
			}
			steps = append(steps, step{ID: id, Kind: "text", Detail: firstLine(m.Content), Status: ui.Done, Full: m.Content})
		case "error":
			steps = append(steps, step{ID: id, Kind: "error", Detail: firstLine(m.Content), Status: ui.Errored, Full: m.Content})
		}
	}
	return steps, answer
}

// activity is the live status pill's words for the newest step (chat.json status_pill).
func activity(steps []step, status string) string {
	switch status {
	case domain.TaskQueued:
		return "Queued"
	case domain.TaskWaitingLocal:
		return "Waiting for local directory"
	case domain.TaskDispatched:
		return "Starting up"
	}
	if len(steps) == 0 {
		return "Thinking"
	}
	last := steps[len(steps)-1]
	switch last.Kind {
	case "tool":
		if last.Status != ui.Running {
			return "Thinking"
		}
		switch t := strings.ToLower(last.Tool); {
		case strings.Contains(t, "bash") || strings.Contains(t, "shell") || strings.Contains(t, "exec"):
			return "Running a command"
		case strings.Contains(t, "read") || strings.Contains(t, "view"):
			return "Reading files"
		case strings.Contains(t, "grep") || strings.Contains(t, "glob") || strings.Contains(t, "search") && !strings.Contains(t, "web"):
			return "Searching the code"
		case strings.Contains(t, "edit") || strings.Contains(t, "write") || strings.Contains(t, "patch"):
			return "Making edits"
		case strings.Contains(t, "web") || strings.Contains(t, "fetch"):
			return "Searching the web"
		}
		return "Working"
	case "text":
		return "Typing"
	}
	return "Thinking"
}

// failureText is the web's human reason for a failed turn (chat.json message_list.failure).
var failureText = map[string]string{
	"agent_error":                     "The agent ran into an error and couldn't finish replying. Please try again.",
	"timeout":                         "The agent took too long and stopped before finishing. Try again, or break your request into smaller steps.",
	"codex_semantic_inactivity":       "The agent went idle and stopped before finishing. Please try again.",
	"runtime_offline":                 "The agent is offline right now, so it couldn't reply. Please try again once it's back online.",
	"runtime_access_denied":           "This agent's private runtime isn't accessible. Make the runtime public, or bind the agent to an accessible runtime.",
	"runtime_recovery":                "The agent restarted before it could finish. Please try again.",
	"runtime_access_revoked":          "Runtime access was revoked. Bind the agent to an accessible runtime before starting another run.",
	"manual":                          "This reply was cancelled.",
	"skill_bundle_unavailable":        "The agent's skills couldn't be downloaded, so it never got started. This is usually a connection problem — please try again.",
	"environment_prepare_failed":      "The machine running the agent couldn't set this run up, so it never started.",
	"local_directory_missing":         "The local folder linked to this project no longer exists on the machine running the agent, so the run never started.",
	"provider_network":                "The connection to the model provider dropped before the reply finished. Check your network and try again.",
	"provider_content_filter":         "The model provider's content filter blocked this run. Rephrase it or review the provider's content filter settings.",
	"provider_auth_or_access":         "The provider rejected this agent's credentials or access. Check the API key or account.",
	"provider_quota_limit":            "The agent's model account has run out of credit. Top it up or switch accounts, then retry.",
	"provider_capacity_or_rate_limit": "The model provider is busy or rate-limiting this account. Please try again in a moment.",
	"context_overflow":                "This chat got too long for the model. Start a new chat to continue.",
	"runtime_missing_executable":      "The agent's CLI couldn't be run on this machine. Check that it's installed correctly and on PATH, then retry.",
	"runtime_version_unsupported":     "The agent's CLI is too old for this runtime. Upgrade it, then retry.",
}

func failureReason(code string) string {
	if t, ok := failureText[code]; ok {
		return t
	}
	return "Something went wrong and the agent couldn't finish replying. Please try again."
}
