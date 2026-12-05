package domain

import "encoding/json"

// Workspace is WorkspaceResponse (GET /api/workspaces, /api/workspaces/{id}).
type Workspace struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Slug        string          `json:"slug"`
	Description *string         `json:"description"`
	Context     *string         `json:"context"`
	Settings    json.RawMessage `json:"settings"`
	Repos       json.RawMessage `json:"repos"`
	IssuePrefix string          `json:"issue_prefix"`
	AvatarURL   *string         `json:"avatar_url"`
	CreatedAt   Time            `json:"created_at"`
	UpdatedAt   Time            `json:"updated_at"`
}

// User is GET /api/me.
type User struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	AvatarURL   *string `json:"avatar_url"`
	Language    *string `json:"language"`
	Timezone    *string `json:"timezone"`
	OnboardedAt Time    `json:"onboarded_at"`
	CreatedAt   Time    `json:"created_at"`
	UpdatedAt   Time    `json:"updated_at"`
}

// Member is MemberWithUserResponse (GET /api/workspaces/{id}/members, bare array).
// ID is the membership row; UserID is what assignee_id/creator_id reference for members.
type Member struct {
	ID          string   `json:"id"`
	WorkspaceID string   `json:"workspace_id"`
	UserID      string   `json:"user_id"`
	Role        string   `json:"role"` // owner|admin|member|guest
	CreatedAt   Time     `json:"created_at"`
	Name        string   `json:"name"`
	Email       string   `json:"email"`
	AvatarURL   *string  `json:"avatar_url"`
	ProjectIDs  []string `json:"project_ids,omitempty"`
}

// AgentSkill is one entry of Agent.Skills.
type AgentSkill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

// Agent is AgentResponse (GET /api/agents, bare array). Status: idle|working|blocked|error|offline.
type Agent struct {
	ID                   string             `json:"id"`
	WorkspaceID          string             `json:"workspace_id"`
	RuntimeID            string             `json:"runtime_id"`
	RuntimeBound         bool               `json:"runtime_bound"`
	RuntimeAvailability  string             `json:"runtime_availability,omitempty"`
	Name                 string             `json:"name"`
	Description          string             `json:"description"`
	Instructions         string             `json:"instructions"`
	ConversationStarters json.RawMessage    `json:"conversation_starters,omitempty"`
	AvatarURL            *string            `json:"avatar_url"`
	RuntimeMode          string             `json:"runtime_mode"`
	Visibility           string             `json:"visibility"`
	PermissionMode       string             `json:"permission_mode"`
	InvocationTargets    []InvocationTarget `json:"invocation_targets"`
	Status               string             `json:"status"`
	MaxConcurrentTasks   int                `json:"max_concurrent_tasks"`
	Model                string             `json:"model"`
	ThinkingLevel        string             `json:"thinking_level"`
	ServiceTier          string             `json:"service_tier"`
	ToolDetailsVisible   string             `json:"tool_details_visibility,omitempty"`
	OwnerID              *string            `json:"owner_id"`
	Skills               []AgentSkill       `json:"skills"`
	CreatedAt            Time               `json:"created_at"`
	UpdatedAt            Time               `json:"updated_at"`
	ArchivedAt           Time               `json:"archived_at"`
	ArchivedBy           *string            `json:"archived_by"`
}

// SquadMemberRef is SquadResponse.member_preview[].
type SquadMemberRef struct {
	MemberType string `json:"member_type"`
	MemberID   string `json:"member_id"`
	Role       string `json:"role"`
}

// Squad is SquadResponse (GET /api/squads, bare array).
type Squad struct {
	ID            string           `json:"id"`
	WorkspaceID   string           `json:"workspace_id"`
	Name          string           `json:"name"`
	Description   string           `json:"description"`
	Instructions  string           `json:"instructions"`
	HandoffMode   string           `json:"handoff_mode"`
	AvatarURL     *string          `json:"avatar_url"`
	LeaderID      string           `json:"leader_id"`
	CreatorID     string           `json:"creator_id"`
	CreatedAt     Time             `json:"created_at"`
	UpdatedAt     Time             `json:"updated_at"`
	ArchivedAt    Time             `json:"archived_at"`
	ArchivedBy    *string          `json:"archived_by"`
	MemberCount   int              `json:"member_count"`
	MemberPreview []SquadMemberRef `json:"member_preview"`
}

// SquadMember is GET /api/squads/{id}/members.
type SquadMember struct {
	ID         string `json:"id"`
	SquadID    string `json:"squad_id"`
	MemberType string `json:"member_type"`
	MemberID   string `json:"member_id"`
	Role       string `json:"role"`
	CreatedAt  Time   `json:"created_at"`
}

// Runtime is AgentRuntimeResponse (GET /api/runtimes, bare array). Status: online|offline.
type Runtime struct {
	ID                 string          `json:"id"`
	WorkspaceID        string          `json:"workspace_id"`
	DaemonID           *string         `json:"daemon_id"`
	Name               string          `json:"name"`
	CustomName         *string         `json:"custom_name"`
	RuntimeMode        string          `json:"runtime_mode"`
	Provider           string          `json:"provider"`
	LaunchHeader       string          `json:"launch_header"`
	Status             string          `json:"status"`
	DeviceInfo         string          `json:"device_info"`
	Metadata           json.RawMessage `json:"metadata"`
	OwnerID            *string         `json:"owner_id"`
	Visibility         string          `json:"visibility"`
	MaxConcurrentTasks *int            `json:"max_concurrent_tasks"`
	LastSeenAt         Time            `json:"last_seen_at"`
	CreatedAt          Time            `json:"created_at"`
	UpdatedAt          Time            `json:"updated_at"`
}

// DisplayName is custom_name ?? name.
func (r *Runtime) DisplayName() string {
	if r.CustomName != nil && *r.CustomName != "" {
		return *r.CustomName
	}
	return r.Name
}

// ProjectProgress is ProjectResponse.progress.
type ProjectProgress struct {
	Unit      string `json:"unit"`
	Scope     int    `json:"scope"`
	Completed int    `json:"completed"`
	Started   int    `json:"started"`
	Unstarted int    `json:"unstarted"`
	Cancelled int    `json:"cancelled"`
	Percent   int    `json:"percent"`
}

// Project statuses.
const (
	ProjectPlanned    = "planned"
	ProjectInProgress = "in_progress"
	ProjectPaused     = "paused"
	ProjectCompleted  = "completed"
	ProjectCancelled  = "cancelled"
)

// Project is ProjectResponse (GET /api/projects → {projects,total,has_more}).
type Project struct {
	ID             string          `json:"id"`
	WorkspaceID    string          `json:"workspace_id"`
	Title          string          `json:"title"`
	Description    *string         `json:"description"`
	Icon           *string         `json:"icon"`
	Status         string          `json:"status"`
	Priority       Priority        `json:"priority"`
	LeadType       *string         `json:"lead_type"`
	LeadID         *string         `json:"lead_id"`
	CreatorType    *string         `json:"creator_type"`
	CreatorID      *string         `json:"creator_id"`
	StartDate      Time            `json:"start_date"`
	DueDate        Time            `json:"due_date"`
	CreatedAt      Time            `json:"created_at"`
	UpdatedAt      Time            `json:"updated_at"`
	LastActivityAt Time            `json:"last_activity_at"`
	IssueCount     int             `json:"issue_count"`
	DoneCount      int             `json:"done_count"`
	Progress       ProjectProgress `json:"progress"`
	ResourceCount  int             `json:"resource_count"`
	WorkflowID     *string         `json:"workflow_id"`
	Visibility     string          `json:"visibility"`
	ArchivedAt     Time            `json:"archived_at"`
	ArchivedByType *string         `json:"archived_by_type"`
	ArchivedByID   *string         `json:"archived_by_id"`
}

// ProjectList is GET /api/projects.
type ProjectList struct {
	Projects []Project `json:"projects"`
	Total    int       `json:"total"`
	HasMore  bool      `json:"has_more"`
}

// IssueStatus is one workspace status (GET /api/issue-statuses → {statuses, categories, total}).
// Category on this resource is the stored 4-value enum unstarted|started|done|closed.
type IssueStatus struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Key         string  `json:"key"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Category    string  `json:"category"`
	Color       string  `json:"color"`
	Icon        string  `json:"icon"`
	IsSystem    bool    `json:"is_system"`
	Position    float64 `json:"position"`
	ArchivedAt  Time    `json:"archived_at"`
	CreatedAt   Time    `json:"created_at"`
	UpdatedAt   Time    `json:"updated_at"`
}

// IssueStatusList is GET /api/issue-statuses.
type IssueStatusList struct {
	Statuses   []IssueStatus `json:"statuses"`
	Categories []string      `json:"categories"`
	Total      int           `json:"total"`
}

// WorkflowHandler is a workflow step's handler.
type WorkflowHandler struct {
	Type string `json:"type"` // none|agent|squad|member|project_lead|creator
	ID   string `json:"id,omitempty"`
}

// WorkflowStep is IssueWorkflowStepPayload.
type WorkflowStep struct {
	StatusKey     string          `json:"status_key"`
	Handler       WorkflowHandler `json:"handler"`
	Instructions  string          `json:"instructions"`
	NextStatusKey string          `json:"next_status_key,omitempty"`
	BackStatusKey string          `json:"back_status_key,omitempty"`
}

// Workflow is IssueWorkflowResponse (GET /api/issue-workflows → {workflows,total}).
type Workflow struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspace_id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	IsDefault   bool           `json:"is_default"`
	OwnerID     *string        `json:"owner_id"`
	Steps       []WorkflowStep `json:"steps"`
	ProjectIDs  []string       `json:"project_ids"`
	CreatedAt   Time           `json:"created_at"`
	UpdatedAt   Time           `json:"updated_at"`
}

// Property types (custom fields).
const (
	PropText        = "text"
	PropNumber      = "number"
	PropSelect      = "select"
	PropMultiSelect = "multi_select"
	PropDate        = "date"
	PropCheckbox    = "checkbox"
	PropURL         = "url"
	PropActor       = "actor"
	PropMultiActor  = "multi_actor"
	PropMultiText   = "multi_text"
	PropMultiURL    = "multi_url"
)

// PropertyOption is a select/multi_select option.
type PropertyOption struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// PropertyDef is PropertyResponse (GET /api/properties → {properties,total}).
type PropertyDef struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Config      struct {
		Options []PropertyOption `json:"options,omitempty"`
	} `json:"config"`
	Position   float64 `json:"position"`
	Archived   bool    `json:"archived"`
	ArchivedAt Time    `json:"archived_at"`
	UsageCount int64   `json:"usage_count"`
	CreatedAt  Time    `json:"created_at"`
	UpdatedAt  Time    `json:"updated_at"`
}

// Option returns the option with id, if any.
func (p *PropertyDef) Option(id string) (PropertyOption, bool) {
	for _, o := range p.Config.Options {
		if o.ID == id {
			return o, true
		}
	}
	return PropertyOption{}, false
}
