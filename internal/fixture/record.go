package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/domain"
)

// Recorder records every GET the views need from a live workspace. It never writes to the server.
type Recorder struct {
	Client *api.Client
	Dir    string
	Name   string
	// DetailIssues is how many of the most recently active issues get full detail (default 40).
	DetailIssues int
	// TranscriptRuns is how many recent runs get their message transcript recorded (default 6).
	TranscriptRuns int
	Log            func(format string, args ...any)

	notes []string
	count int
}

func (r *Recorder) logf(format string, args ...any) {
	if r.Log != nil {
		r.Log(format, args...)
	}
}

// get records one GET. A non-2xx API error is recorded as an error envelope and returned
// (callers decide whether it matters); transport errors abort.
func (r *Recorder) get(ctx context.Context, path string, q url.Values, out any) error {
	key := Key(path, q)
	body, err := r.Client.GetRaw(ctx, path, q)
	if err != nil {
		var ae *api.Error
		if !errors.As(err, &ae) {
			return err
		}
		env, _ := json.Marshal(errorEnvelope{Status: ae.Status, Body: mustJSON(map[string]string{"error": ae.Message})})
		if werr := writeFile(r.Dir, errorKey(key), env); werr != nil {
			return werr
		}
		r.notes = append(r.notes, fmt.Sprintf("GET %s: %d %s", path, ae.Status, ae.Message))
		r.logf("  %s → %d (recorded as error)", path, ae.Status)
		return err
	}
	var pretty json.RawMessage = body
	if err := writeFile(r.Dir, key, pretty); err != nil {
		return err
	}
	r.count++
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// soft ignores API errors (already recorded as envelopes) but not transport errors.
func soft(err error) error {
	var ae *api.Error
	if errors.As(err, &ae) {
		return nil
	}
	return err
}

// Record performs the recording.
func (r *Recorder) Record(ctx context.Context) (Meta, error) {
	if r.DetailIssues == 0 {
		r.DetailIssues = 40
	}
	if r.TranscriptRuns == 0 {
		r.TranscriptRuns = 6
	}
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return Meta{}, err
	}
	cfg := r.Client.Config()
	wsID, err := r.Client.ResolveWorkspaceID(ctx)
	if err != nil {
		return Meta{}, fmt.Errorf("resolve workspace: %w", err)
	}
	ws := "/api/workspaces/" + wsID
	none := url.Values(nil)

	// Identity and catalogs.
	for _, p := range []struct {
		path string
		q    url.Values
	}{
		{"/api/me", none}, {"/api/workspaces", none}, {ws, none}, {ws + "/members", none},
		{"/api/issue-statuses", none}, {"/api/issue-workflows", none},
		{"/api/labels", url.Values{"resource_type": {"issue"}}}, {"/api/properties", none},
		{"/api/projects", none}, {"/api/projects", url.Values{"include_archived": {"true"}}}, {"/api/agents", none}, {"/api/runtimes", none},
		{"/api/agent-run-counts", none}, {"/api/agent-activity-30d", none}, {"/api/quick-actions", none},
		{"/api/issue-view-preferences", url.Values{"scope_type": {"sidebar"}}},
		{"/api/agent-task-snapshot", none}, {"/api/working-agents", url.Values{"type": {"issue"}}},
		{"/api/issues/child-progress", none}, {"/api/issues/pull-requests", none},
		{"/api/issues/subscribed", none}, {"/api/issues/unread", none},
		{"/api/pins", url.Values{"include": {"view"}}}, {"/api/issue-views", url.Values{"scope_type": {"all"}}},
		{"/api/inbox", none}, {"/api/inbox/unread-count", none}, {"/api/inbox/snoozed", none},
		{"/api/inbox/archived/page", url.Values{"limit": {"50"}}},
	} {
		r.logf("GET %s", p.path)
		if err := soft(r.get(ctx, p.path, p.q, nil)); err != nil {
			return Meta{}, err
		}
	}

	// Project detail panels.
	var projects domain.ProjectList
	if err := soft(r.get(ctx, "/api/projects", url.Values{"include_archived": {"true"}}, &projects)); err != nil {
		return Meta{}, err
	}
	for _, p := range projects.Projects {
		for _, sub := range []string{"", "/progress", "/activity", "/members", "/resources"} {
			if err := soft(r.get(ctx, "/api/projects/"+p.ID+sub, none, nil)); err != nil {
				return Meta{}, err
			}
		}
	}

	// Squads and their members.
	var squads []domain.Squad
	if err := soft(r.get(ctx, "/api/squads", none, &squads)); err != nil {
		return Meta{}, err
	}
	for _, s := range squads {
		if err := soft(r.get(ctx, "/api/squads/"+s.ID+"/members", none, nil)); err != nil {
			return Meta{}, err
		}
	}

	// All issue pages, exactly as Client.ListAllIssues requests them.
	var issues []domain.Issue
	for off := 0; ; {
		q := url.Values{"limit": {strconv.Itoa(api.MaxIssuePage)}}
		if off > 0 {
			q.Set("offset", strconv.Itoa(off))
		}
		var page domain.IssueList
		if err := r.get(ctx, "/api/issues", q, &page); err != nil {
			return Meta{}, fmt.Errorf("issues page offset %d: %w", off, err)
		}
		issues = append(issues, page.Issues...)
		r.logf("issues: %d/%d", len(issues), page.Total)
		if len(page.Issues) < api.MaxIssuePage || len(issues) >= page.Total {
			break
		}
		off += len(page.Issues)
	}

	// Detail for the most recently active issues.
	recent := slices.Clone(issues)
	slices.SortFunc(recent, func(a, b domain.Issue) int {
		ta, tb := a.LastActivityAt, b.LastActivityAt
		if ta.IsZero() {
			ta = a.UpdatedAt
		}
		if tb.IsZero() {
			tb = b.UpdatedAt
		}
		return tb.Compare(ta.Time)
	})
	if len(recent) > r.DetailIssues {
		recent = recent[:r.DetailIssues]
	}
	var runs []domain.Task
	for _, is := range recent {
		base := "/api/issues/" + is.ID
		r.logf("detail %s", is.Identifier)
		for _, sub := range []string{"", "/comments", "/timeline", "/children", "/active-task", "/attachments", "/pull-requests", "/usage", "/labels", "/subscribers", "/duplicates"} {
			if err := soft(r.get(ctx, base+sub, none, nil)); err != nil {
				return Meta{}, err
			}
		}
		var tr []domain.Task
		if err := soft(r.get(ctx, base+"/task-runs", none, &tr)); err != nil {
			return Meta{}, err
		}
		runs = append(runs, tr...)
	}
	slices.SortFunc(runs, func(a, b domain.Task) int { return b.CreatedAt.Compare(a.CreatedAt.Time) })
	for i, t := range runs {
		if i >= r.TranscriptRuns {
			break
		}
		r.logf("transcript %s", t.ID)
		if err := soft(r.get(ctx, "/api/tasks/"+t.ID+"/messages", none, nil)); err != nil {
			return Meta{}, err
		}
	}

	// Autopilots: detail + runs.
	var aps struct {
		Autopilots []domain.Autopilot `json:"autopilots"`
	}
	if err := soft(r.get(ctx, "/api/autopilots", none, &aps)); err != nil {
		return Meta{}, err
	}
	for _, a := range aps.Autopilots {
		if err := soft(r.get(ctx, "/api/autopilots/"+a.ID, none, nil)); err != nil {
			return Meta{}, err
		}
		if err := soft(r.get(ctx, "/api/autopilots/"+a.ID+"/runs", none, nil)); err != nil {
			return Meta{}, err
		}
	}

	// Chat sessions + messages (human credential only).
	var sessions []domain.ChatSession
	if err := soft(r.get(ctx, "/api/chat/sessions", url.Values{"status": {"all"}}, &sessions)); err != nil {
		return Meta{}, err
	}
	for _, s := range sessions {
		for _, sub := range []string{"/messages", "/pending-task"} {
			if err := soft(r.get(ctx, "/api/chat/sessions/"+s.ID+sub, none, nil)); err != nil {
				return Meta{}, err
			}
		}
	}

	host := cfg.ServerURL
	if u, err := url.Parse(cfg.ServerURL); err == nil {
		host = u.Host
	}
	meta := Meta{Name: r.Name, RecordedAt: time.Now().UTC().Truncate(time.Second), Server: host, WorkspaceID: wsID,
		TokenKind: api.TokenKind(cfg.Token), Notes: r.notes}
	b, _ := json.MarshalIndent(meta, "", "  ")
	if err := os.WriteFile(filepath.Join(r.Dir, "meta.json"), b, 0o644); err != nil {
		return meta, err
	}
	r.logf("recorded %d responses, %d issues (%d with detail), %d notes", r.count, len(issues), len(recent), len(r.notes))
	return meta, nil
}
