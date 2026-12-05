# Multica API coverage

tern-multica talks to Multica only through its public HTTP API (`/api/*`) and its realtime websocket
(`/ws`), the same interfaces the Multica web app and CLI use. All calls go through `internal/api`
(`Client` for REST, `Realtime` for the websocket). This page lists what is used, how the app compares to
the web app, and where it is deliberately more careful.

- [Authentication and tokens](#authentication-and-tokens)
- [Errors and retries](#errors-and-retries)
- [Feature parity with the web app](#feature-parity-with-the-web-app)
- [Conservative behaviour](#conservative-behaviour)
- [Read endpoints](#read-endpoints)
- [Write endpoints](#write-endpoints)
- [Known gaps](#known-gaps)
- [How well this is verified](#how-well-this-is-verified)

Realtime (`/ws`) has its own page: [Realtime](realtime.md).

## Authentication and tokens

Every request sends `Authorization: Bearer <token>` and the workspace as `X-Workspace-ID: <uuid>` (or
`X-Workspace-Slug`; a slug is resolved through `GET /api/workspaces`, as the multica CLI does). How the
token and workspace are found is described in [Usage](usage.md#signing-in).

Multica has three kinds of bearer token, and tern-multica works with each, within what the server allows:

| Token | What it is | What works |
| --- | --- | --- |
| `mul_…` | personal access token (Settings → API tokens) | everything your role allows, including inbox, chat, your saved views and pins, and realtime |
| `mat_…` | agent task token, injected by the Multica daemon as `MULTICA_TOKEN` into an agent's run | issues, board, projects, autopilots and the rest, acting as that agent. The server refuses the inbox and chat (they belong to a person), and human-only routes return 403. Saved views and pins work only while the triggering person's run is live, so they usually look empty. `/ws` rejects it: the app polls instead, unless `--realtime-token mul_…` (or a `mul_` token for the same workspace in the saved sign-in or the multica CLI config) is available for the socket |
| JWT | a browser session token | as `mul_`. The browser sign-in holds one only long enough to mint a `mul_` token, and never stores it |

The app never prints a token: `api.Config.String()` and `tern-multica doctor` show only the kind.

### Browser sign-in

`tern-multica login` and the in-pane **Sign in with browser** use the server's existing CLI login, exactly
as `multica login` does (`internal/auth`); nothing new is needed on the server:

| Step | Endpoint | Notes |
| --- | --- | --- |
| open in the browser | web app `GET <app>/login?cli_callback=http://localhost:<port>/callback&cli_state=<state>` | the web app accepts only an `http` loopback callback, or an RFC 1918 IPv4 one when the server sets `ALLOW_PRIVATE_CLI_CALLBACK=true`; after sign-in it sends the browser to `<callback>?token=<JWT>&state=<state>` |
| receive | `GET /callback` on a one-shot `tcp4` listener on `127.0.0.1:0` (`0.0.0.0` with `--callback-host`) | the 16-byte random `state` must match; 5-minute timeout |
| mint | `POST /api/tokens` with `Authorization: Bearer <JWT>`, `{"name": "tern-multica (<hostname>)", "expires_in_days": 90}` | → 201 `{…, "token": "mul_…"}`; humans only (machine credentials get 403) |
| verify | `GET /api/me` with the new token | the JWT is then dropped |
| workspace | `GET /api/workspaces` | an array of workspaces the user belongs to |

`login --token` checks a pasted `mul_` token with `GET /api/me` before saving it.

## Errors and retries

- Error bodies are `{"error": "...", "code"?: "..."}`. `*api.Error` maps them to sentinels usable with
  `errors.Is`: 401 → `ErrUnauthorized`, 403 → `ErrForbidden` (`api.IsHumanOnly(err)` detects the
  "needs a person" 403), 404 → `ErrNotFound`, 409 → `ErrConflict` (`code: revision_conflict` when an
  `expected_revision` is stale), 400/422 → `ErrBadRequest`, 429 → `ErrRateLimited`, 5xx → `ErrServer`.
- GET, PUT and DELETE are retried on 429 and 503 up to two times, honouring `Retry-After` (seconds or an
  HTTP date, capped at 30 s; 1 s then 2 s without it). POST and PATCH are never retried. Every request
  has a 30 s timeout.
- The store backs off failed loads (2 s doubling to 60 s, or the server's `Retry-After` when longer) and
  retries them by itself, so a failing server is not flooded with requests.
- The UI turns errors into a problem and a fix (`kit.Explain`): "Multica rejected the token",
  "Workspace not available", "Can't reach host", "Multica is rate limiting requests", and so on, with the
  raw error as small print.

## Feature parity with the web app

| Area | Web app | tern-multica |
| --- | --- | --- |
| Issue list | server-owned query (scope, filters, advanced filter tree, grouping, sort, sub-issues), selection and batch actions | the same query spec over `POST /api/issues/table/*`; simple and advanced filters with facet counts; display options; batch status, priority, assignee, labels, project, dates, parent, stage, custom properties, delete, CSV export and copy (shown as text to select) |
| Saved and built-in views | create, update, rename, delete, star, visibility | the same; the Views directory lists built-in, mine and shared views |
| Board | columns from the status catalog or the workflow, drag to move, handoff dialog | the same columns and cards; moves with keys or the pointer through the move endpoint, the handoff dialog, plus a run confirmation the web app does not ask for (see below) |
| Gantt | on the project page, day/week/month zoom, read-only bars | a Gantt view per project of its scheduled issues, read-only |
| Issue detail | every property, relations, sub-issues, comments, timeline, PRs, runs, quick actions, subscribers | every property (status, priority, assignee, project, labels including creating one, stage, dates, custom properties, parent, blockers, duplicates), comments (add, reply, edit, delete, resolve), timeline, sub-issues, PRs (link, unlink, auto-complete), read-only runs with transcripts, quick actions, subscribe |
| Description | live collaborative editor | an in-app editor or your `$EDITOR`; saved with `PUT` and `description_base`, which the server merges |
| Create issue | manual and agent mode, duplicate warning | manual (every field) and agent mode (`quick-create`), the duplicate dialog, "create another" |
| My issues, Inbox | scopes and relations; inbox read, archive, snooze, bulk actions | the same, including snooze and the bulk archive actions |
| Projects | list, detail with progress, activity, members, resources; create, edit, archive | the same |
| Pins | sidebar pins of issues, projects and views | listed, added, removed and reordered in the Views directory. Separately, each Tern pane has its own local pinned ticket (see [Usage](usage.md#pinning-a-ticket-to-a-pane)) |
| Search | issues and projects on the server | the same endpoints and debounce, plus an identifier fast path (`NW-42`, `42`) |
| Chat | sessions, streaming replies, steer or queue, rename, pin, archive, delete, uploads | all of it except uploads and voice |
| Autopilots | list, detail, create, edit, delete, triggers, webhook token rotation, run now, pause | the same, with a server cron preview |
| Agents, squads, runtimes | management pages | read-only |

Additions that have no web counterpart: the per-pane pinned ticket and its **This window** view, the
**Frontier** readiness map, and time-in-column ages on board cards. Their behaviour is
described in [Views](views.md).

## Conservative behaviour

The app never manages agent runs: it does not stop, cancel or rerun them. Anything that could start one
asks first.

- **Run confirmation.** Following the web app's run-confirm gate, assigning an agent or squad to an issue
  that is not in Backlog, or moving an agent-owned issue out of Backlog to a status that is not done or
  closed, opens a dialog: start the run, apply the change without starting (`suppress_run`), or cancel.
  This applies to the detail panel, batch actions in the list, and the create form ("Don't start yet"
  creates the issue in Backlog).
- **Board moves confirm too.** The web app does not ask on a board drop, and the move endpoint has no
  `suppress_run` flag. tern-multica asks anyway; "Move, don't start" applies the same change through
  `PUT /api/issues/{id}` with `suppress_run`.
- **Comments that would trigger an agent** (an agent assignee, an `@agent` or `@squad` mention, as the
  server's trigger preview reports) ask before posting. `/note` comments never trigger.
- **Quick actions, autopilot "run now" and activating an autopilot** ask first. Run now sends an
  `Idempotency-Key` minted when the dialog opens, so a double confirm cannot start two runs.
- **Writes are optimistic with rollback:** the screen updates at once and reverts with an error toast if
  the server refuses.

## Read endpoints

`?` marks optional parameters; responses are abbreviated.

| Endpoint | Client method | Request → response |
|---|---|---|
| GET /api/me | `Me` | User `{id,name,email,avatar_url,…}` |
| GET /api/workspaces | `Workspaces`, `ResolveWorkspaceID` | `[]Workspace` |
| GET /api/workspaces/{id} | `Workspace` | Workspace `{id,name,slug,issue_prefix,…}` |
| GET /api/workspaces/{id}/members | `Members` | `[]{id,user_id,role,name,email,avatar_url}` |
| GET /api/agents | `Agents` | `[]Agent {id,name,status,owner_id,runtime_id,model,…}` |
| GET /api/squads | `Squads` | `[]Squad {id,name,leader_id,member_preview}` |
| GET /api/squads/{id}/members | `SquadMembers` | `[]{member_type,member_id,role}` |
| GET /api/runtimes | `Runtimes` | `[]Runtime {id,name,custom_name,status,provider,…}` |
| GET /api/issue-statuses | `IssueStatuses` | `{statuses:[{key,name,category(unstarted/started/done/closed),position,is_system,archived_at}],categories,total}` |
| GET /api/issue-workflows | `Workflows` | `{workflows:[{id,name,is_default,steps:[{status_key,handler}],project_ids}],total}` |
| GET /api/projects?q,include_archived,sort,direction,limit,offset | `Projects` | `{projects:[Project+progress],total,has_more}` |
| GET /api/projects/{id} | `Project` | Project |
| GET /api/labels?resource_type=issue | `ListLabels` | `{labels:[{id,name,color,…}],total}` |
| GET /api/properties?include_archived | `ListProperties` | `{properties:[{id,name,type,config.options}],total}` |
| GET /api/issues (see params below) | `ListIssues`, `ListAllIssues` | `{issues:[Issue],total,created_by_user_id}` |
| GET /api/issues/search?q,limit≤50,offset,include_closed,project_id | `SearchIssues` | `{issues:[Issue+match_source,matched_*_snippet]}` |
| GET /api/issues/{id\|NW-42} | `GetIssue` | Issue + `blocking`, `reactions`, `attachments` |
| GET /api/issues/{id}/children | `ListChildren` | `{issues:[Issue]}` |
| GET /api/issues/child-progress | `ChildProgress` | `{progress:[{parent_issue_id,total,done}]}` |
| GET /api/issues/subscribed | `SubscribedIssueIDs` | `{issue_ids:[]}` |
| GET /api/issues/unread?cursor | `UnreadIssueIDs` | `{items:[{issue_id,outcome,…}],next_cursor}` |
| GET /api/issues/{id}/subscribers | `Subscribers` | `[]{issue_id,user_type,user_id,reason,created_at}` |
| GET /api/issues/{id}/workflow-handoff?status | `WorkflowHandoff` | `{handoff,from_status,to_status,handler_type?,previous_runs,brief?}` |
| GET /api/issues/{id}/comments?since,thread,roots_only,fold | `ListComments` | `[]Comment {id,parent_id,content,author_*,resolved_*,reactions,attachments}`, oldest first |
| GET /api/issues/{id}/timeline | `Timeline` | `[]{type:"activity"\|"comment",id,actor_*,action?,details?,content?,…}`, oldest first, unpaginated (cap 2000 per kind) |
| GET /api/issues/{id}/labels | `IssueLabels` | `{labels,issue_revision}` |
| GET /api/issues/{id}/attachments | `ListAttachments` | `[]Attachment {id,filename,content_type,size_bytes,download_url,markdown_url}` |
| GET /api/attachments/{id} | `GetAttachment` | Attachment with freshly signed `download_url` |
| (URL only) /api/attachments/{id}/download | `AttachmentDownloadURL` | 302 to a signed URL, or the bytes |
| GET /api/issues/{id}/pull-requests | `IssuePullRequests` | `{pull_requests:[{repo_*,number,title,state,html_url,checks_*}],auto_complete}` |
| GET /api/issues/pull-requests | `WorkspacePullRequests` | `{pull_requests:[{issue_id,…}]}` |
| GET /api/issues/{id}/usage | `IssueUsage` | `{total_*_tokens,cost_usd_ticks(1e-10 USD),task_count,…}` |
| GET /api/issues/{id}/task-runs?scope | `TaskRuns` | `[]Task {id,agent_id,status,started_at,completed_at,error,failure_reason,attribution,usage}`, newest first |
| GET /api/tasks/{id}/messages?since=seq | `TaskMessages` | `[]{task_id,seq,type(text/thinking/tool_use/tool_result/error),content?,tool?,input?,output?}` |
| GET /api/agent-task-snapshot | `AgentTaskSnapshot` | `[]Task` (active tasks plus each agent's latest finished one) |
| GET /api/inbox | `Inbox` | `[]InboxItem {id,type,severity,issue_id,title,body,read,archived,issue_* snapshot,actor_*,details,snoozed_until?}` |
| GET /api/inbox/unread-count | `InboxUnreadCount` | `{count}` |
| GET /api/inbox/archived/page?limit,cursor | `InboxArchived` | `{items,next_cursor,has_more}` |
| GET /api/inbox/snoozed | `InboxSnoozed` | `[]{issue_id,item_id,snoozed_until,…}` |
| GET /api/issue-views?scope_type=all\|workspace\|my\|project&scope_id | `IssueViews` | `[]IssueView {id,name,scope_type,visibility,query,display,revision}`. Without `scope_type` the server returns 400 `invalid scope_type` |
| GET /api/pins?include=view | `Pins` | `[]{id,item_type(issue/project/view),item_id,position}` |
| GET /api/chat/sessions?status=all | `ChatSessions` | `[]ChatSession {id,agent_id,title,status,pinned,has_unread,last_message}` |
| GET /api/chat/sessions/{id}/messages | `ChatMessages` | `[]{id,role,content,task_id,message_kind,quick_actions}`, chronological |
| GET /api/autopilots?status | `Autopilots` | `{autopilots:[{id,title,status,execution_mode,trigger_kinds,last_run_status,next_run_at}],total}` |
| GET /api/autopilots/{id} | `Autopilot` | `{autopilot,triggers:[{kind,enabled,cron_expression,timezone,next_run_at}],collaborators}` |
| GET /api/autopilots/{id}/runs?limit≤100,offset | `AutopilotRuns` | `{runs:[{source,status,issue_id,task_id,triggered_at,failure_reason}],total}` |
| GET /api/projects/{id}/progress | `ProjectProgress` | `{progress, by_assignee:[{assignee_type,assignee_id,scope,completed,started}], by_label:[…], history:[{date,scope,started,completed}], forecast:{completion_date,weekly_velocity}\|null}` |
| GET /api/projects/{id}/activity?before=<cursor> | `ProjectActivity` | `{entries:[{id,issue_id,issue_identifier,issue_title,issue_status,actor_*,action,details,created_at}], next_cursor}` |
| GET /api/projects/{id}/members | `ProjectMembers` | `{members:[{project_id,user_id,name,email,avatar_url,added_by,created_at,workspace_role}],total,manager_id}` |
| GET /api/projects/{id}/resources | `ProjectResources` | `{resources:[{id,resource_type,resource_ref,label,position}],total}` |
| GET /api/projects?include_archived=true | `AllProjects` | as `/api/projects` |
| GET /api/projects/search?q,limit,include_closed | `SearchProjects` | `{projects:[Project+match_source]}` |
| GET /api/issues/{id}/duplicates | `Duplicates` | `{duplicate_of: IssueRef\|null, duplicates:[Issue]}` |
| GET /api/issue-view-preferences?scope_type=sidebar | `IssueViewPreference` | `{scope_type,scope_id,prefs:{hidden,order},updated_at}`; `updated_at` is `""` until saved (RequireTrigger) |
| GET /api/agent-run-counts | `AgentRunCounts` | `[]{agent_id,run_count}` (30 days) |
| GET /api/agent-activity-30d | `AgentActivity30d` | `[]{agent_id,bucket_at,task_count,failed_count,completed_count,cancelled_count,duration_ms,duration_count}` |
| GET /api/chat/sessions/{id}/pending-task | `PendingChatTask` | `{task_id?,status?,created_at?,supports_queue,can_supplement,queued_tasks?}` |
| GET /api/autopilots/cron-preview?expr,tz | `CronPreview` | `{next_runs:[RFC3339 ×3]}`; 400 `code` is `invalid_cron` or `invalid_timezone` |
| POST /api/issues/{id}/comments/trigger-preview | `CommentTriggerPreview` | `{content,parent_id?}` → `{agents:[{id,name,source,reason}],blocked?}`. A read, but a POST |
| POST /api/issues/preview-trigger | `PreviewIssueTrigger` | `{issue_ids,is_create,assignee_type,assignee_id,status,project_id?}` → `{triggers:[{issue_id,agent_id,source}],total_count}`. A read, but a POST |
| GET /api/quick-actions | `QuickActions` | `{quick_actions:[{id,name,description,assignee_type,assignee_id,prompt,visibility,status,use_count,target_name,…}]}` |
| POST /api/issues/table/rows | `TableRows` | `{rows:[{issue,direct_child_count}],total,next_cursor,group_key,parent_id}` |
| POST /api/issues/table/groups | `TableGroups` | `{groups:[{key,value,count}],total}` |
| POST /api/issues/table/facets | `TableFacets` | `{facets:[{kind,values:[{key,count}]}],total}` |

**`GET /api/issues` params** (`ListIssuesParams`):
- Filters:
  - `statuses`, `status_categories`, `priorities`
  - `assignee_id`, `assignee_ids`, `assignee_types`, `assignee_filters` (`type:id` csv), `include_no_assignee`
  - `creator_id`, `creator_filters`, `created_by_user_id`
  - `project_id`, `project_ids`, `include_no_project`
  - `label_ids` (ANY)
  - `ids` (present but empty means an empty result)
  - `top_level_only`, `involves_user_id`, `blocked`, `scheduled`
  - `metadata` (JSON), `properties` (JSON `{defId:[value|{op,value}]}`)
  - `date_field` + `date_start` + `date_end`
  - `q`
- `open_only=true` takes a separate server path: no paging and no sort.
- Sort:
  - `sort` ∈ `position|title|created_at|updated_at|start_date|due_date|last_activity|status|priority|property:<id>`
  - `direction` is `asc|desc` and is ignored for `position`.
  - Dates, `last_activity` and properties sort nulls last.
  - Ties break on `created_at DESC, id DESC`.
- Paging: `limit` ≤ 100 (default 100) and `offset`.
- There is no `include_closed`, `parent` or `order` parameter.

## Write endpoints

Keys in update bodies are presence-sensitive: an absent key means unchanged, `null` clears.

| Endpoint | Client method | Request → response |
|---|---|---|
| POST /api/issues | `CreateIssue` | `{title, description?, status?, priority?, assignee_type/id?, parent_issue_id?, project_id?, stage?, start_date?, due_date?, blocked_by?, label_ids?, properties?}` → 201 Issue |
| PUT /api/issues/{id} | `UpdateIssue`, `Assign` | Key presence matters: an absent key means unchanged, `null` clears. Keys: title, description(+_base), status, priority, assignee_type/id, position, start/due_date, parent_issue_id, project_id, stage, blocked_by/remove_blocked_by, duplicate_of_issue_id, suppress_run, stop_previous_assignee_runs, enter_workflow_step, expected_revision → Issue |
| POST /api/issues/{id}/move | `MoveIssue` | `{status?, assignee_*?, project_id?, parent_issue_id?, before_id, after_id (both required, null = edge), expected_revision?}` → Issue |
| POST /api/issues/batch-update | `BatchUpdate` | `{issue_ids, updates, labels?{add,remove,clear}, properties?{set,unset}, dry_run?}` → `{updated, results:[{issue_id,outcome}]}` |
| POST /api/issues/{id}/read, /unread | `MarkIssueRead/Unread` | → 204 |
| POST /api/issues/{id}/subscribe, /unsubscribe | `Subscribe/Unsubscribe` | → 204 |
| POST /api/issues/{id}/comments | `CreateComment` | `{content, type?, parent_id?, attachment_ids?, suppress_agent_ids?, steer_task_ids?}` → 201 Comment. Content starting with `/note` never triggers agents |
| PUT /api/comments/{id} | `UpdateComment` | `{content, expected_revision?}` → Comment (author or admin only) |
| DELETE /api/comments/{id} | `DeleteComment` | → 204; a comment with replies becomes a tombstone |
| POST / DELETE /api/comments/{id}/resolve | `ResolveComment/UnresolveComment` | → Comment |
| POST /api/issues/{id}/labels | `AttachLabel` | `{label_id}` → `{labels,issue_revision}` |
| DELETE /api/issues/{id}/labels/{lid} | `DetachLabel` | → `{labels,issue_revision}` |
| PUT /api/issues/{id}/properties/{pid} | `SetIssueProperty` | `{value}`: string, number, bool or []string depending on type → `{properties,issue_revision}` |
| DELETE /api/issues/{id}/properties/{pid} | `DeleteIssueProperty` | → `{properties,issue_revision}` |
| POST /api/inbox/{id}/read, /unread, /archive, /unarchive | `MarkInboxRead/Unread`, `ArchiveInbox`, `UnarchiveInbox` | → item + `count`. `read` and `archive` act on the whole issue group |
| POST /api/inbox/{id}/snooze | `SnoozeInbox` | `{until: RFC3339}` → `{issue_id,snoozed_until,count}` |
| POST /api/inbox/{id}/unsnooze | `UnsnoozeInbox` | → `{issue_id,count}` |
| POST /api/inbox/mark-all-read, /archive-all-read | `MarkAllInboxRead`, `ArchiveAllReadInbox` | → `{count}` |
| POST /api/issue-views | `CreateIssueView` | `{name, scope_type, scope_id?, scope_variant?, visibility, definition_version:1, query, display}` → 201 IssueView (RequireTrigger) |
| PATCH /api/issue-views/{id} | `UpdateIssueView` | `{name?, visibility?, query?, display?, expected_revision (required)}` → IssueView |
| DELETE /api/issue-views/{id} | `DeleteIssueView` | → 204 |
| POST /api/pins | `Pin` | `{item_type, item_id}` → 201 Pin; 409 if already pinned (RequireTrigger) |
| DELETE /api/pins/{type}/{id} | `Unpin` | → 204 |
| PUT /api/pins/reorder | `ReorderPins` | `{items:[{id,position}]}` → 204 |
| POST /api/chat/sessions | `CreateChatSession` | `{agent_id, title, project_id?}` → 201 ChatSession (human only) |
| POST /api/chat/sessions/{id}/messages | `SendChatMessage` | `{content}` → 201 `{message_id, task_id, queued, …}`; the reply arrives via `chat:*` events |
| POST /api/chat/sessions/{id}/read; PATCH …/pin `{pinned}`; PATCH …/archive `{archived}` | `MarkChatRead`, `SetChatPinned`, `SetChatArchived` | → 204 |
| PATCH /api/autopilots/{id} | `SetAutopilotStatus` | `{status: active\|paused}` (enable/disable) → Autopilot |
| POST /api/autopilots/{id}/trigger | `TriggerAutopilot` | no body → AutopilotRun. 400 if not active; 429 with `Retry-After` when over quota |
| POST /api/projects | `CreateProject` | `{title, description?, icon?, status?, priority?, lead_type/id?, start/due_date?, visibility?, member_ids?, workflow_id?}` → 201 Project |
| PUT /api/projects/{id} | `UpdateProject` | absent key = unchanged, `null` clears → Project |
| POST /api/projects/{id}/archive, /restore | `ArchiveProject`, `RestoreProject` | → Project. Archiving also pauses the project's autopilots |
| POST /api/issues/batch-delete | `BatchDeleteIssues` | `{issue_ids, dry_run?}` → `{deleted, results}` |
| POST /api/issues/quick-create | `QuickCreate` | `{agent_id\|squad_id, prompt, priority?, due_date?, project_id?, parent_issue_id?}` → `{task_id}` |
| POST /api/issues (409) | `DuplicateIssue(err)` | `{code:"active_duplicate_issue", error, issue}` for an open issue with the same title; send `allow_duplicate` to create anyway |
| POST /api/labels | `CreateLabel` | `{resource_type:"issue", name, color, description}` → 201 Label |
| POST /api/issues/{id}/pull-requests | `LinkPullRequest` | `{url}` → the issue's `{pull_requests, auto_complete}`; 404 if the PR is not synced |
| DELETE /api/issues/{id}/pull-requests/{prId} | `UnlinkPullRequest` | → PR list |
| PUT /api/issues/{id}/pr-auto-complete | `SetPRAutoComplete` | `{disabled}` → PR list |
| PUT /api/issue-view-preferences | `PutIssueViewPreference` | `{scope_type, scope_id?, prefs}` → preference (RequireTrigger) |
| DELETE /api/inbox/{id} | `DeleteInboxItem` | → `{count}` (human only) |
| POST /api/inbox/archive-completed | `ArchiveCompletedInbox` | → `{count}` |
| PATCH /api/chat/sessions/{id} | `UpdateChatSession` | `{title?}` / `{project_id: uuid\|null}` → ChatSession |
| DELETE /api/chat/sessions/{id} | `DeleteChatSession` | → 204 |
| POST /api/chat/sessions/{id}/messages (busy session) | `SendChatMessage(…, steer)` | `{content, steer}` → `{steered:true}` when injected into the running turn, else `{queued:true}` |
| POST /api/autopilots | `CreateAutopilot` | `{title, description?, project_id?, assignee_type, assignee_id, execution_mode, issue_title_template?}` → 201 Autopilot |
| PATCH /api/autopilots/{id} | `UpdateAutopilot` | any of title, description, project_id (`null` clears), assignee_*, status, execution_mode, issue_title_template → Autopilot |
| DELETE /api/autopilots/{id} | `DeleteAutopilot` | → 204 |
| POST /api/autopilots/{id}/trigger | `TriggerAutopilot(…, key)` | header `Idempotency-Key` (≤255) dedupes repeated clicks |
| POST /api/autopilots/{id}/triggers | `CreateAutopilotTrigger` | `{kind: schedule\|webhook\|api, cron_expression?, timezone?, label?, provider?, event_filters?}` → Trigger. `cron_expression` may carry a `TZ=<zone>` prefix |
| PATCH / DELETE /api/autopilots/{id}/triggers/{tid} | `UpdateAutopilotTrigger`, `DeleteAutopilotTrigger` | `{enabled?, cron_expression?, timezone?, label?, event_filters?}` → Trigger / 204 |
| POST /api/autopilots/{id}/triggers/{tid}/rotate-webhook-token | `RotateWebhookToken` | → Trigger with a new `webhook_token` |
| POST /api/issues/{id}/quick-actions/{qaId}/run | `RunQuickAction` | no body → 201 Comment `"[@Target](mention://agent\|squad/<id>)\n\n<prompt>"` with `quick_action_id`. 400 when archived; 403/409 when dispatch is blocked |
| POST /api/inbox/archive-all | `ArchiveAllInbox` | → `{count}` |

## Known gaps

Not implemented, mostly because a terminal surface cannot do them well or they are out of scope:

- live collaborative description editing (Yjs over `/collab`); the description is saved with a merge-aware `PUT`
- file uploads (comments, chat) and attachment previews; attachments are listed with their download links
- emoji reactions are shown but cannot be added or removed
- issue wakeups, environments, plugin panels and connected apps
- copying to the clipboard, except where Tern copies a field itself (the sign-in link); elsewhere copy
  actions show the text to select instead
- stopping, cancelling or rerunning agent runs (by design)
- workspace settings, member and agent management
- browser-only flows: OAuth installs, cookie-based auth

`internal/api` also has client methods that the UI does not use yet (for example
`GET /api/issue-views/{id}/issues`, `GET /api/working-agents`, comment reactions and single-issue delete);
they follow the same conventions.

## How well this is verified

Request and response shapes follow the Multica server source. Read endpoints have been checked against a
running server. Writes are covered by unit tests against `httptest` servers and the in-memory fixture
replay (see [Testing](testing.md)); a Multica server version with different write semantics may behave
differently, so report anything that looks off.
