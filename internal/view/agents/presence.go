package agents

import (
	"slices"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Presence derivation, ported from K/agents/derive-presence.ts and K/runtimes/derive-health.ts:
// availability comes from runtime reachability only, workload from the task snapshot only.

const (
	recentlyLost = 5 * time.Minute
	longOffline  = 6 * 24 * time.Hour
)

// runtimeHealth is online | recently_lost | offline | long_offline.
func runtimeHealth(rt *domain.Runtime, now time.Time) string {
	if rt.Status == "online" {
		return "online"
	}
	var off time.Duration
	if rt.LastSeenAt.IsZero() {
		off = now.Sub(time.Unix(0, 0))
	} else {
		off = now.Sub(rt.LastSeenAt.Time)
	}
	switch {
	case off < recentlyLost:
		return "recently_lost"
	case off > longOffline:
		return "long_offline"
	}
	return "offline"
}

type presence struct {
	Availability string // online | unstable | offline | archived
	Workload     string // working | queued | idle
	Running      int
	Queued       int
	Capacity     int
}

// derivePresence is deriveAgentPresenceDetail: archived wins; a known runtime decides availability
// (recently lost → unstable, offline/long offline → offline); without one the agent's own
// runtime_availability is used, else offline. tasks must already be this agent's.
func derivePresence(a *domain.Agent, rt *domain.Runtime, tasks []domain.Task, now time.Time) presence {
	p := presence{Workload: "idle", Capacity: a.MaxConcurrentTasks}
	if !a.ArchivedAt.IsZero() {
		p.Availability = "archived"
		return p
	}
	switch {
	case rt != nil:
		switch runtimeHealth(rt, now) {
		case "online":
			p.Availability = "online"
		case "recently_lost":
			p.Availability = "unstable"
		default:
			p.Availability = "offline"
		}
	case a.RuntimeAvailability == "online" || a.RuntimeAvailability == "unstable" || a.RuntimeAvailability == "offline":
		p.Availability = a.RuntimeAvailability
	default:
		p.Availability = "offline"
	}
	for _, t := range tasks {
		switch t.Status {
		case "running":
			p.Running++
		case "queued", "dispatched", "waiting_local_directory":
			p.Queued++
		}
	}
	switch {
	case p.Running > 0:
		p.Workload = "working"
	case p.Queued > 0:
		p.Workload = "queued"
	}
	return p
}

// accessScope is effectiveAccessScope (K/agents/effective-access.ts): private → owner only; public_to with
// a workspace target → workspace; public_to otherwise → specific people.
func accessScope(a *domain.Agent) string {
	if a.PermissionMode != "public_to" {
		return "Owner only"
	}
	if slices.ContainsFunc(a.InvocationTargets, func(t domain.InvocationTarget) bool { return t.TargetType == "workspace" }) {
		return "Workspace"
	}
	return "Specific people"
}

// runtimeBound mirrors isAgentRuntimeBound: runtime_bound is not false and a runtime id is set.
func runtimeBound(a *domain.Agent) bool {
	return a.RuntimeBound && strings.TrimSpace(a.RuntimeID) != ""
}

// lastActiveDays is the days since the agent's most recent activity bucket with runs (0 = today, UTC
// days like the server's buckets); -1 when nothing in the 30-day window (agents-page.tsx lastActiveDaysAgo).
func lastActiveDays(buckets []domain.AgentActivityBucket, agentID string, now time.Time) int {
	today := now.UTC().Truncate(24 * time.Hour)
	best := -1
	for _, b := range buckets {
		if b.AgentID != agentID || b.TaskCount <= 0 {
			continue
		}
		d := int(today.Sub(b.BucketAt.UTC().Truncate(24*time.Hour)) / (24 * time.Hour))
		if d < 0 {
			d = 0
		}
		if best < 0 || d < best {
			best = d
		}
	}
	return best
}
