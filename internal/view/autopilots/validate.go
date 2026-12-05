package autopilots

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Client-side checks mirror the server's (handler/autopilot.go CreateAutopilot, CreateAutopilotTrigger;
// autopilot_webhook.go validateWebhookEventFilters; service/autopilot.go ValidateIssueTitleTemplate) so a
// form never sends what the server will refuse. The server stays the authority.

var templateToken = regexp.MustCompile(`\{\{\s*([^{}]*?)\s*\}\}`)

// validateTemplate allows only {{date}}, the one supported issue title variable.
func validateTemplate(t string) string {
	for _, m := range templateToken.FindAllStringSubmatch(t, -1) {
		if m[1] != "date" {
			return fmt.Sprintf("Unknown variable {{%s}}; only {{date}} is supported", m[1])
		}
	}
	return ""
}

type eventFilter struct {
	Event      string      `json:"event"`
	Actions    []string    `json:"actions,omitempty"`
	Conditions []condition `json:"conditions,omitempty"`
}

type condition struct {
	Path       string `json:"path"`
	Op         string `json:"op"`
	Value      any    `json:"value,omitempty"`
	Values     []any  `json:"values,omitempty"`
	IgnoreCase bool   `json:"ignore_case,omitempty"`
}

func scalar(v any) bool {
	switch v.(type) {
	case string, float64, bool:
		return true
	}
	return false
}

// parseFilters validates webhook event filter JSON. Blank means "accept all events" (nil, "").
// The result is the normalised JSON to send.
func parseFilters(src string) (json.RawMessage, string) {
	src = strings.TrimSpace(src)
	if src == "" || src == "[]" {
		return nil, ""
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(src)))
	dec.DisallowUnknownFields()
	var fs []eventFilter
	if err := dec.Decode(&fs); err != nil {
		return nil, "Filters must be a JSON array of {event, actions?, conditions?}: " + err.Error()
	}
	for i, f := range fs {
		if strings.TrimSpace(f.Event) == "" {
			return nil, fmt.Sprintf("filter %d: event must not be empty", i+1)
		}
		for _, a := range f.Actions {
			if strings.TrimSpace(a) == "" {
				return nil, fmt.Sprintf("filter %d: actions must not be empty strings", i+1)
			}
		}
		if len(f.Conditions) > 20 {
			return nil, fmt.Sprintf("filter %d: at most 20 conditions", i+1)
		}
		for j, c := range f.Conditions {
			if e := checkCondition(c); e != "" {
				return nil, fmt.Sprintf("filter %d condition %d: %s", i+1, j+1, e)
			}
		}
	}
	out, _ := json.Marshal(fs)
	return out, ""
}

func checkCondition(c condition) string {
	if strings.TrimSpace(c.Path) == "" {
		return "path must not be empty"
	}
	if utf8.RuneCountInString(c.Path) > 256 {
		return "path must not exceed 256 characters"
	}
	for seg := range strings.SplitSeq(c.Path, ".") {
		if seg == "" {
			return "path must not contain empty segments"
		}
	}
	switch c.Op {
	case "equals", "not_equals":
		if !scalar(c.Value) {
			return "value must be a string, number or boolean"
		}
	case "contains":
		if s, ok := c.Value.(string); !ok || s == "" {
			return "value must be a non-empty string"
		}
	case "in":
		if len(c.Values) == 0 || len(c.Values) > 100 {
			return "values must hold 1-100 entries"
		}
		for _, v := range c.Values {
			if !scalar(v) {
				return "values must be strings, numbers or booleans"
			}
		}
	case "exists":
		if c.Value != nil || len(c.Values) > 0 {
			return "exists takes no value"
		}
	default:
		return "op must be one of equals, not_equals, contains, in, exists"
	}
	return ""
}

// summarizeFilters is the trigger row's one-liner ("Accepts all events", "pull_request opened, reopened
// · 1 condition; issues …").
func summarizeFilters(raw json.RawMessage) string {
	var fs []eventFilter
	if len(raw) == 0 || json.Unmarshal(raw, &fs) != nil || len(fs) == 0 {
		return "Accepts all events"
	}
	parts := make([]string, len(fs))
	for i, f := range fs {
		s := f.Event
		if len(f.Actions) > 0 {
			s += " " + strings.Join(f.Actions, ", ")
		}
		switch n := len(f.Conditions); n {
		case 0:
		case 1:
			s += " · 1 condition"
		default:
			s += fmt.Sprintf(" · %d conditions", n)
		}
		parts[i] = s
	}
	return strings.Join(parts, "; ")
}

// prettyFilters indents stored filters for the edit field.
func prettyFilters(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// maskURL hides a webhook token like the web's hidden URL state: the scheme+path stay, the token keeps
// its prefix and last four characters.
func maskURL(u string) string {
	i := strings.LastIndex(u, "/")
	if i < 0 || i == len(u)-1 {
		return u
	}
	tok := u[i+1:]
	if len(tok) <= 12 {
		return u[:i+1] + strings.Repeat("•", len(tok))
	}
	pre := ""
	if p, _, ok := strings.Cut(tok, "_"); ok && len(p) < 6 {
		pre = p + "_"
	}
	return u[:i+1] + pre + "••••••••" + tok[len(tok)-4:]
}
