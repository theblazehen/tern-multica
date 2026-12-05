# Views

tern-multica is a set of views: each one is a screen of Multica data drawn inside a Tern pane. This page
covers every view. For each one it explains what the view shows, how it maps to the Multica web app, what
you can do there (including which writes it sends), its keys, how it adapts to the pane width, and what it
does not do.

A few things hold for every view:

- **Three modes by pane width.** Compact (under 70 columns) is one column with drill-in and drill-out.
  Companion (70–129) is the roomier single-view layout. Management (130 and up) is a three-pane mail-style
  layout: Issues, My issues and Inbox show only their rows in the middle pane, and the selected issue opens
  in a reading pane on the right. Every other view takes the middle and right panes together. See
  [Layouts](layouts.md).
- **The key legend is always on screen.** It shows the keys that work right now, and it changes with the
  view's state (a picker, a confirm, a drawer). The key tables below follow those legends. Everything can also
  be done with the pointer: rows select on click and open on a second click or a double click.
- **Anything that can start an agent run asks first.** That covers assigning an agent, moving an agent-owned
  issue out of Backlog, posting a comment that mentions an agent, running an autopilot and turning one back
  on. Where the server allows it, the confirm offers a "don't start" choice.
- **Runs are read-only.** No view cancels, reruns, stops or steers an agent run.
- **Issue details all use one panel.** Every view that shows a single issue embeds the shared
  [issue panel](#issue-panel-and-create-form).
- **Writes go through the store.** They update the screen at once and roll back if the server refuses, and
  each one ends with a toast. In fixture mode (`--source fixture:fixtures/demo`) writes are applied in memory
  only. See [Architecture](architecture.md) and [API coverage](api-coverage.md).

Start on any view with `--view <id>` (see [Usage](usage.md)). Without `--view`, the app opens Issues when
`--issue` is given, This window when a ticket is pinned to the pane, and Home otherwise.

## Contents

| View | Id | In the web app |
|---|---|---|
| [Home](#home) | `home` | none (a dashboard that exists only here) |
| [This window](#this-window) | `window` | none (a ticket pinned to the Tern pane) |
| [Issues and My issues](#issues-and-my-issues) | `list`, `mine` | Issues, My issues |
| [Views directory](#views-directory) | `views` | Views, sidebar pins |
| [Board](#board) | `board` | Issues board |
| [Gantt](#gantt) | `gantt` | Project gantt |
| [Frontier](#frontier) | `frontier` | none (a dependency planner) |
| [Inbox](#inbox) | `inbox` | Inbox |
| [Projects](#projects) | `projects` | Projects |
| [Chat](#chat) | `chat` | Chat |
| [Autopilots](#autopilots) | `autopilots` | Autopilots |
| [Agents](#agents) | `agents` | Agents, Squads, Runtimes |
| [Search](#search) | none (an overlay) | Search dialog |
| [Issue panel and create form](#issue-panel-and-create-form) | none (embedded) | Issue page, New issue dialog |

---

## Home

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/home-dark.webp">
  <img alt="Home: the workspace at a glance" src="images/home-light.webp">
</picture>

**What it shows.** The workspace at a glance, as a grid of tiles. Each tile opens a full view. The page
header names the workspace and the signed-in user. Under it, a strip of four number tiles shows your open
issues (and how many are in progress), issues in review or blocked, unread inbox items, and active autopilots
(with the next run). Each number tile opens its view. Then come the tiles, in this order:

| Tile | Content | The tile head opens | A row opens |
|---|---|---|---|
| This window | Pinned: a summary of the pinned ticket (status and time in it, assignee, live-run dot, sub-issue and checklist counts, blockers, latest comment, PR, last run). Unpinned: an invitation with a **Pin a ticket…** button. | This window | – |
| Needs you | Open issues in review or blocked that are yours or your agents', or that you created. Oldest in status first. | My issues | the issue in My issues |
| In progress | Your started work, newest first. When you have none, the workspace's, labelled as such. | Board | the issue on the Board |
| Inbox | Top 5 items, unread first. | Inbox | the item's issue in Inbox |
| Chat | Unread chat sessions, newest first. | Chat | the Chat list |
| Agent work | Running, waiting, dispatched and queued agent tasks. Read-only. | Agents | the issue in Agents |
| Autopilots | Active autopilots with a schedule (soonest first), then trigger-only ones, then paused ones, each with a dot for the last run's result and the next run. | Autopilots | the Autopilots list |
| Projects | Active projects, most recent activity first, with done/total and a progress bar. | Projects | the project's page |
| Recently updated | The workspace's latest changes, and how many changed today. | Issues | the issue in Issues |

Each tile has a loading state, a designed empty state that says what is missing, and an error state with the
server's message. If the app is signed in with an agent token, the Inbox and Chat tiles explain that a
personal token is needed (see [Inbox](#inbox)).

**In the web app.** The web app has no dashboard. Home only summarises pages that exist there (My issues,
Inbox, Chat, Agents, Autopilots, Projects, Issues) and adds no feature of its own.

**Actions.** Pinning a ticket to this pane (`p`, or `⇧P` to change the pin) is the only action. It is local
to the pane and writes nothing to Multica.

**Keys.**

| Key | Does |
|---|---|
| `←↑↓→` / `hjkl` | `j`/`k` walk the focused tile's rows and continue into the tile below or above. `h`/`l` move to the previous or next tile. |
| `tab` / `⇧tab` | next or previous tile, when the shell does not use `tab` itself |
| `g` / `⇧G` (`home` / `end`) | first or last tile |
| `enter` | on a tile head, open its view; on a row, open its issue in that view |
| `esc` | from a row, back to the tile head |
| `p` (unpinned) / `⇧P` | pin picker: your issues, then in-progress, then recent. `enter` pins, `esc` cancels. |

**Modes.** Tiles flow into at most 1 column in compact, 2 in companion and 3 in management, and never get
narrower than 40 columns. With one or two columns, This window takes a full-width band at the top. When
the pane is short, only the focused tile stays open and the others fold to their head plus a row or two. In
a very short strip the page header and the number strip go away. The pinned ticket always stays on the page.

**Limitations.** Chat and Autopilots rows open those views' lists, not the single session or autopilot.
Tile heights come from an estimate of the pane's rows, so a shell with tall chrome can clip the last row of
a tile.

---

## This window

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/issue-detail-dark.webp">
  <img alt="This window: the ticket pinned to the pane, in companion mode" src="images/issue-detail-light.webp">
</picture>

**What it shows.** The ticket pinned to this Tern pane. The app does not watch the agent, its working
directory or its git branch. The pane knows its ticket because you pinned it.

- **The pin is local state.** It is stored per workspace and per window key under
  `$XDG_STATE_HOME/tern-multica` (default `~/.local/state/tern-multica`). Fixture runs keep it in memory. It
  is not a Multica sidebar pin and writes nothing to the workspace.
- **The window key** is `--window` if given, else the pane identity from `tern whoami --json`, else
  `default`. So the pin survives restarts of the program in the same pane, and a new pane starts unpinned.
- **Ways to pin:** `p` and an identifier, `⇧P` and a pick from a list, `enter` on a row of the unpinned
  lists, `--pin NW-42` on the command line, or the pin actions in Home, Issues and the issue panel.

**Screens.**

- **Unpinned.** An empty state with **Pin a ticket…** (`p`) and **Pick from list…** (`⇧P`), followed by two
  lists. **Assigned to you** holds open issues assigned to you, to agents you own, or to squads those agents
  lead. **In progress** holds the workspace's other started issues. Both are ordered in progress → review →
  blocked → todo → backlog, then by most recent update.
- **Pin prompt.** Type `42`, `#42`, `nw-42` or `NW42`; the workspace's issue prefix is filled in. A cached
  match shows its title and status as you type. `↓` switches to the picker, which lists issues assigned to you,
  then those in progress, then the 60 most recently updated.
- **Pinned.** From the top:
  1. A strip: "Pinned to this window" (or a "Peeking" badge), and `←` "12 of 65 your open issues" `→`.
  2. The ticket card: status glyph (with a halo while an agent runs), identifier, a live "Working" dot, the
     assignee, the title, then facts: time in the current status ("In Review for 1h 47m"), sub-issue
     progress, checklist progress ("3/7 checked"), a "Blocked by NW-40" badge or "No blockers", the first PR
     and the due date. Under that come the description's first paragraph, the checklist around its first open
     item, the blockers, open sub-issues, the latest comment, pull requests and the latest run (read-only).
  3. The full [issue panel](#issue-panel-and-create-form) for every edit, comments and the timeline.

**Time in status** has no equivalent in the web app. It comes from the issue's timeline: the latest status
change to the current status gives the start time. Until the timeline loads, or when it disagrees with the
current status, the card shows an approximation from the last update, marked with `~`.

**In the web app.** The issue page, with a summary card on top. Per-pane pins, time in status and checklist
progress exist only here.

**Actions.** Pin, change pin and unpin (local only). Peeking at another issue (`n`/`p`, `space` on an
unpinned row, or another view opening an issue here) leaves the pin alone. All issue writes go through the
issue panel.

**Keys.**

| Key | Where | Does |
|---|---|---|
| `p` | unpinned | pin prompt |
| `⇧P` | unpinned | pick from list |
| `j`/`k`, `g`/`G` | unpinned | move in the lists |
| `enter` / `space` | unpinned | pin the row / peek at it |
| `n` / `p` | pinned | next or previous of your open issues. With none assigned to you, it steps through the workspace's issues in progress instead. The pin does not move. |
| `⇧P` | pinned | change the pin (`esc` keeps the old one) |
| `⇧P` | peeking | pin the issue you are peeking at |
| `u` | pinned | unpin |
| `esc` | peeking | back to the pin |
| anything else | pinned | the issue panel's keys (the panel's priority stays on `!`) |

**Modes.** Compact and companion stack the card over the panel. Management puts the card beside the panel.
Shells that dock the window permanently use a condensed version of the card.

**Limitations.** The app cannot suggest a pin from the pane title or the git branch: the Tern handshake
carries no title, and reading the agent's working directory is out of scope.

---

## Issues and My issues

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/filters-dark.webp">
  <img alt="Issues with the filter panel open" src="images/filters-light.webp">
</picture>

Two views (`list` = Issues, `mine` = My issues) share one engine and differ only in scope.

**What it shows.** The web issue list: a header with the view switcher, the issue count, Filter, Save view
(when the applied view is modified), the scope tabs, Display and New issue. Under it are the filter chips
and then grouped rows.

- **Rows** show priority, identifier, status glyph (when not grouped by status), title with
  blocked/progress/PR/unread/pin markers and label pills, project, due date (red when overdue) and assignee
  avatar.
- **Group bars** show a checkbox, a fold chevron, the group's glyph or avatar, its name and count.
- **Layout** (in Display) is List or Table. Table adds the columns you pick.
- **Paging.** Up to 100 rows per group, then a "Show 100 more" row.

**Scopes.**

- **Issues:** `All | Members | Agents` (by assignee type).
- **My issues:** `Assigned | Created | My agents | All`. The Relationship filter is hidden there, as on the
  web.
- A project hand-off (Projects' **Open in List**, or a pinned project) scopes Issues to one project.

**Views.** The four built-in views are All issues, My work, Working and Subscribed, plus the workspace's
saved views. `v` applies one. `w` opens the view menu: save changes, save as new, reset changes, rename,
change visibility, duplicate, copy link and delete. Management items appear only for views you may manage. A
"modified" badge shows when the current query or display differs from the applied view.

**Filters (`f`).** Every web dimension is available: status, priority, assignee (member, agent, squad,
none), creator, relationship, project, project status, label, due date, created and updated (presets or a
custom range), agent running/idle, unread, and custom properties. Each dimension has an is / is-not toggle
(`tab`) and facet counts. Values are ORed within a dimension and ANDed across dimensions. Press `a` in the
filter sheet for the advanced filter tree: an all/any root with conditions and one level of groups, up to 50
conditions. It is ANDed with the simple filters. `F` clears every filter and the project scope.

**Display (`o`).**

- **Group by:** status, assignee, project, priority, label, parent, none, or a select/checkbox property.
- **Order by:** manual (only when grouped by status), status, priority, start, due, created, updated, title,
  or a property; ascending or descending.
- **Also:** List or Table, show sub-issues, hidden statuses (Cancelled by default), and the Table column
  picker.

**Actions and writes.** Batch actions apply to the selection, or to the cursor issue when nothing is
selected. A toast reports how many issues were updated, unchanged or skipped.

- **Fields:** status (only statuses that every selected issue's workflow shares), priority, assignee,
  labels (add, remove, clear), project, start/due date (`YYYY-MM-DD`, `today`, `+3d`, `+2w`, or clear),
  parent, stage (sub-issues only) and custom properties.
- **Run confirm:** assigning an agent, or moving an agent-owned issue out of Backlog, asks first and offers
  "Apply, don't start".
- **Copy:** links, identifiers, or identifiers with titles, through a sheet with a Copy button.
- **Delete:** asks first.
- **CSV export:** asks for a file path and writes the identifier plus the visible columns. With no
  selection it exports all loaded rows.
- **Manual reorder** with `ctrl-j`/`ctrl-k` (when sorted manually).
- **Pins:** `.` pins or unpins the issue in the Multica sidebar. `b` pins it to this Tern pane (see
  [This window](#this-window)).
- **Create:** `c` opens the [create form](#issue-panel-and-create-form), pre-filled with the project scope
  and the cursor's status group (and with you as assignee in My issues › Assigned).
- **Search:** `/` searches the workspace (300 ms debounce, `tab` toggles closed issues). Results replace the
  rows and show the matched snippet.

**Keys.** The legend shows the common keys. `?` expands it to all of them.

| Key | Does |
|---|---|
| `j`/`k`, `g`/`G` | move |
| `enter` | open the issue (on a group bar: fold; on a "Show more" row: load more) |
| `space` | peek on/off (companion) |
| `x` | select the issue (on a group bar: its loaded issues) |
| `J`/`K` | extend the selection |
| `ctrl-a` / `esc` | select all loaded rows / clear the selection |
| `/` | search |
| `f` / `F` | filters / clear filters |
| `o` | display options |
| `v` / `w` | apply a view / view menu |
| `t` | next scope tab |
| `c` | new issue |
| `s` `p` `a` `l` `m` `d` | status, priority, assignee, labels, project, dates |
| `P` `S` `u` | parent, stage, custom property |
| `y` `E` `D` | copy, CSV export, delete |
| `.` | pin in Multica (with a selection: more actions) |
| `b` | pin to this window |
| `z` (`h`, `←`/`→`) | fold or unfold the group |
| `n` | load more |
| `ctrl-j`/`ctrl-k` | manual order |
| `r` | refresh |
| `?` | more or fewer keys in the legend |

**Modes.**

- **Compact:** one column; `enter` drills into the issue and `esc` comes back.
- **Companion:** the list on top, the cursor issue's panel below; `space` toggles the peek.
- **Wide single-view layouts:** list and issue side by side.
- **Management:** the view renders only its rows, as two-line mail-style rows, with an inline batch bar.
  The shell's reading pane shows the issue under the cursor. There is no embedded panel and no peek.

**Data.** In live mode the rows come from the server's paged table API, the same one the web uses. The list
refetches when issues change, after its own writes, every 30 seconds and on `r`. In fixture mode an
in-memory engine computes the same result, so edits regroup at once.

**Limitations.**

- No table calculations (sum, average, count).
- No column resizing: Tern sizes the columns.
- No go-to chords or command palette.
- Grouping by priority, label, parent or none is not written into a saved view's board grouping.
- In a batch picker, a value is pre-marked only when every selected issue shares it.
- Inside an open peek, `j`/`k` belong to the issue panel. Press `esc` first to step through the list.
- With an agent task token the server usually refuses saved-view, star and Multica pin writes; use a
  personal token for them.

---

## Views directory

**What it shows.** The saved and built-in issue views, with the tabs `All | Built-in | Mine | Shared | Pins`.
Each row shows the view's icon and name, location, filter count, visibility, owner and a star. The selected
view's card shows its filter summary, display settings, owner and revision.

The **Pins** tab lists your Multica sidebar pins (issues, projects and views) in sidebar order.

**In the web app.** The Views page and the sidebar's pinned items and starred views.

**Actions and writes.**

- **Apply:** `enter` applies the view and opens it in Issues, or in My issues for views scoped to you.
- **Star:** `s` stars or unstars the view (saved in your sidebar preferences).
- **Pin:** `.` pins the view in the Multica sidebar.
- **Manage:** `m` offers rename, share with the workspace or make private, duplicate, copy link and delete.
  Delete asks first. Rename, visibility and delete appear only for views you may manage.
- **On the Pins tab:** `enter` opens the pin (an issue in Issues, a project as the project-scoped Issues
  list, a view applied). `J`/`K` reorder, and `x` unpins.

**Keys.**

| Key | Does |
|---|---|
| `j`/`k` | move |
| `enter` | open |
| `s` | star |
| `.` / `m` | pin / manage (saved views only) |
| `J`/`K` / `x` | reorder / unpin (Pins tab) |
| `t` | next tab |

**Modes.** Compact keeps name and star. Companion adds location and visibility. Management shows every
column, and the card moves beside the list on very wide panes.

**Limitations.** With an agent task token the server usually refuses these writes, and the error shows in
the view; use a personal token for them.

---

## Board

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/board-dark.webp">
  <img alt="The board" src="images/board-light.webp">
</picture>

**What it shows.** The web kanban board. Columns are statuses in workflow order (or assignees, projects or
a property). Cards show priority, identifier, a blocked mark with the count of open blockers, the agent's
activity (a pill with a spinner and the elapsed time while a run is live), the title, chips (custom status,
project, up to two labels, up to two PRs, custom properties), the assignee, start and due dates, and
sub-issue progress.

Two extras that the web board does not have:

- **Age in column.** A small time at the card's foot. In started columns (in progress, in review, blocked)
  it turns amber at 3 days and red at 7. When the exact time is not known it is approximate and marked `~`.
- **Collapsed columns stay visible.** A collapsed column becomes a chip with its count in a rail beside the
  trays, and still accepts dropped cards. Done and Cancelled start collapsed. The web hides only Cancelled.

**In the web app.** The Issues board, including swimlanes (by parent, project or assignee), the display
menu (grouping, ordering, sub-issues, card properties, column colour) and the peek. The board uses the same
filter model as the Issues list.

**Actions and writes.**

- **Move a card** with `m` (move mode), `⇧H`/`⇧L` (one column now), or by dragging. The move uses the web's
  move endpoint, with the card's neighbours as position anchors.
- **Run confirm.** A move that would start an agent run asks first: `enter` moves and starts, `d` moves
  without starting.
- **Handoff confirm.** A move into a workflow step with a handler shows the server's handoff preview first.
- **Refused moves.** Moves into archived or out-of-workflow statuses are refused with a toast. Reordering
  within a column needs manual sort.
- **Create:** `n` (or a column's `+`) creates an issue pre-filled with the column's and lane's values.

**Keys.**

| Key | Does |
|---|---|
| `h`/`l`, `j`/`k` | column / card (`j`/`k` continue into the next or previous swimlane) |
| `g` / `⇧G` | first / last card |
| `enter` | peek (opens the issue panel in a drawer) |
| `m` | move mode |
| `⇧H` / `⇧L` | move the card one column left / right |
| `n` | new issue in this column |
| `s` | swimlanes: off → parent → project → assignee |
| `c` / `⇧C` | collapse this column / expand every column |
| `b` | collapse or expand Backlog |
| `f` / `/` / `o` | filter / search / display menu |
| `esc` | clear search and filters |

In **move mode**: `h`/`l` choose the target column (collapsed ones included), `j`/`k` the lane, `J`/`K` the
slot (manual sort only), `enter` drops and `esc` cancels. In the **peek**: `J`/`K` step through cards, `H`/`L`
jump to the previous or next column, `esc` closes, and every other key goes to the issue panel.

**Modes.**

- **Compact:** one column at a time, with a row of column pills to switch (or `h`/`l`).
- **Companion:** a window of about three columns that follows the cursor, with the rail beside it.
- **Management:** every open column side by side.

The peek drawer covers the full width in compact mode and part of the pane otherwise.

**Limitations.**

- No batch selection (the web board has none either).
- The board does not load saved views; apply those in Issues.
- The handoff confirm never offers "stop previous run".
- Timelines load only for started columns, so ages elsewhere are approximate.

---

## Gantt

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/gantt-dark.webp">
  <img alt="The Gantt view of a project" src="images/gantt-light.webp">
</picture>

**What it shows.** One project's scheduled issues on a timeline. An issue is scheduled when it has a start
or due date.

- **Bars** run from start to due, inclusive. A single date is a milestone diamond. A start date after the
  due date gets a red ring.
- **Colour** comes from the status category, as on the web.
- **Completed issues** (done or cancelled) are hidden until you turn them on.
- **Zoom** is day, week or month (week by default). The chart opens with today a quarter of the way in.
- **Grouping:** rows are grouped by parent by default, with children indented.

**In the web app.** The project gantt. Here it is its own view with a project picker. The default project is
the one with the most open scheduled issues. Grouping by parent is an addition; the web list is flat.

**Actions.** None. The chart is read-only (no dragging bars). `enter` opens the issue panel in a drawer,
and the panel can edit the issue.

**Keys.** The axes follow the picture: in the vertical layout, issues are columns and time runs down.

| Key | Horizontal | Vertical |
|---|---|---|
| `j`/`k` | next / previous issue | pan later / earlier |
| `h`/`l` | pan by a quarter window | previous / next issue |
| `g` / `⇧G` | first / last issue | first / last issue |
| `enter` | peek | peek |
| `z`, `+`/`-` | cycle zoom, finer / coarser | same |
| `t` | back to today | same |
| `p` | project picker | same |
| `c` | show / hide completed | same |
| `o` | group by parent / flat list | same |
| `v` | switch to vertical | switch to horizontal |

In the peek, `J`/`K` step to the next or previous row, `esc` closes, and other keys go to the panel.

**Modes.** Companion and management draw the horizontal chart: a label column with the issue's status,
priority, identifier, title and assignee, and a timeline with a two-band axis and a today line. Compact
defaults to the vertical layout, with the selected issue's card under the chart. `v` switches either way at
any width. The visible window is capped so bars stay readable: 60 days, 26 weeks or 12 months horizontally,
and 42 days, 26 weeks or 18 months vertically.

**Limitations.** Read-only; no drag to reschedule.

---

## Frontier

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/frontier-dark.webp">
  <img alt="Frontier: what can start now and the critical path" src="images/frontier-light.webp">
</picture>

**What it shows.** A planner that answers "what can be started right now, and what does it unblock?". The web
app has nothing like it. Everything is derived from the cached issues (blockers, parents, status
categories) and the agent task list, so it makes no extra API calls.

- **Scope:** one project, or all projects (`p`). It opens on the project with the most planning: 3 points
  for each blocker link, 1 for each sub-issue.
- **Planned issues:** sub-issues and either end of a blocker link, but not epics (issues with children).
- **Readiness:**

  | Readiness | Rule |
  |---|---|
  | Done | done category |
  | Cancelled | cancelled category |
  | Needs you | in review or blocked |
  | Running | started, or an agent task is active on it |
  | Waiting | has open blockers |
  | Ready | everything else: this is the **frontier** |

- **Critical path:** the longest chain of open work, shown as a strip of steps under the stats.
- **Plan rot:** cards point out problems such as "prereq NW-40 cancelled" or "done before its blockers".
- **Three sub-views:**
  - **Map:** cards in columns by blocker depth.
  - **Epics:** progress meters, with the selected epic's tree of children.
  - **Ready now:** the frontier plus loose todo work. Issues labelled `Recurring` are counted but not
    listed.
- **Settled cards** are hidden unless they explain someone's readiness. `⇧S` shows them all.

**Actions and writes.**

- **`s` start** moves the issue to the first started status of its workflow. It always asks first. When the
  assignee is an agent or squad, the issue leaves Backlog and nothing blocks it, the confirm says an agent
  run will start: `enter` starts and runs, `n` starts without a run. Otherwise it says why nothing will run.
  On an epic, `s` starts its first ready child.
- **`d` done** moves the issue to the first done status, after a confirm that names what it frees.
- Starting an issue that is not ready shows a toast explaining what it waits on.

**Keys.**

| Key | Does |
|---|---|
| `↑↓←→` / `hjkl` | move (`←→` cross depth columns on the map) |
| `g` / `⇧G` | first / last |
| `m` / `e` / `r` (`v` cycles) | Map / Epics / Ready now |
| `enter` | open the issue panel (`esc` back) |
| `s` / `d` | start / done |
| `p` | scope |
| `⇧S` | show settled |
| `c` | jump to the first critical step |

**Modes.** Compact shows the map as rows grouped by depth, and the panel drills in. Companion shows depth
columns (rows when there are more than four depths), with a facts card for the selection, and the panel
drills in. Management keeps the issue panel beside the map, following the selection.

**Limitations.** The plan is built only from sub-issues and blocker links. Other open work shows up only in
Ready now, as loose todo items, and an epic's own status is not planned.

---

## Inbox

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/inbox-dark.webp">
  <img alt="The inbox" src="images/inbox-light.webp">
</picture>

**What it shows.** Your notifications, one row per issue, with the selected issue in the issue panel.

- **Tabs:** Inbox / Snoozed / Archived, with counts.
- **Rows** show the actor's avatar (a bell for system notifications), an unread dot, the issue title (bold
  while unread), the identifier, a detail label built from the notification ("Set status to In review",
  "Assigned to Atlas", "Failed: …"), a `+N` count for the rest of the group, the issue's status glyph and
  the age.
- **Notification types:** all of Multica's types are labelled with the web's English wording; unknown ones
  fall back to a readable form of their key.
- **Detail:** above the issue panel, a card lists the group's notifications and the row's actions.
  Notifications without an issue (an autopilot paused, a quota notice) show their title and body.
- **Snoozed tab:** when each item comes back.
- **Archived tab:** the newest 50 archived items.
- **Badge:** the navigation badge is the server's unread count.

**In the web app.** The Inbox page: grouping, kinds, filters, snooze, archive and undo.

**Actions and writes.**

- **Archive** (`e`) and **restore** (`e` on the Archived tab).
- **Snooze** (`h`): 1 hour, 3 hours, 1 day, 3 days or 1 week. Day presets chosen at night (22:00–06:00) land
  at 09:00. On the Snoozed tab, `h` changes the time and `u` brings the item back now.
- **Read state** (`u`): mark read or unread. Opening a row marks it read.
- **Unsubscribe & archive** (`⇧E`): unsubscribes from the issue and archives the row.
- **Delete** (`d`): asks first.
- **More** (`.`): mark all as read, archive all (asks first), archive all read, archive completed.
- **Undo** (`z`): reverses the last archive, snooze or unsubscribe.

**Filters (`f`).** Received, type, from, status, priority, project, assignee, label and due date, each with
facet counts and an "is not" option, plus an Unread toggle. Values are ORed within a dimension and ANDed
across dimensions. `⇧F` clears them.

**Keys.**

| Key | Does |
|---|---|
| `j`/`k`, `g`/`G` | move (and open the row) |
| `enter` / `l` | focus the issue panel (compact: drill in); `esc` back |
| `e` | archive (Archived tab: restore) |
| `⇧E` | unsubscribe and archive |
| `h` | snooze (Snoozed tab: change time) |
| `u` | read / unread (Snoozed tab: bring back) |
| `d` | delete |
| `f` / `⇧F` | filter / clear filters |
| `t` / `⇧T` | next / previous tab |
| `.` | more actions |
| `z` | undo |
| `r` | refresh |

While the issue panel has focus, the notification actions keep their keys (`e` archives rather than opening
the panel's edit menu). The panel's other keys still work.

**Modes.**

- **Compact:** the list alone; `enter` drills into the detail.
- **Companion:** a short page of rows over the detail.
- **Wide single-view layouts:** a fixed-width list beside the detail.
- **Management:** the view renders only the list, with a toolbar of the selected row's actions, and the
  shell's reading pane shows the issue. Moving the cursor marks a row read only after it rests there for
  0.7 seconds, so rows you skim past stay unread. `enter` or a click marks it read at once.

**Agent tokens.** Multica keeps the inbox for the person it belongs to and refuses agent task tokens
(`mat_…`). With one, the view shows a card that explains this and how to give the app a personal token
(`mul_…`): the `--token` flag, the `MULTICA_TOKEN` environment variable, or `multica login --token`. The rest
of the app keeps working. See [Usage](usage.md).

**Limitations.**

- No custom snooze date or time; only the presets.
- No "this issue and its sub-issues" unsubscribe scope.
- No agent running/idle filter.
- The Archived tab shows the newest 50 items, filtered locally.
- No approving app requests, quota actions or auto-archive prompts.
- The issue panel opens at the top, not at the first unread comment.

---

## Projects

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/projects-dark.webp">
  <img alt="Projects" src="images/projects-light.webp">
</picture>

**What it shows.** The project list and each project's page.

- **List:** scope tabs All / Active / Closed / Archived with counts, title search, filters (status,
  priority, lead) and sort (name, priority, status, progress, start, due, last activity, created). It opens
  on last activity, newest first.
- **Rows** show the project's icon and title, a status chip, priority, a progress bar with percent, the
  lead, start and due dates, last activity and issue count. Fewer columns show in narrower panes. Clicking a
  column header sorts by it, and clicking again reverses.
- **Selected project:** a properties card beside the list (management) or under it (companion).
- **Project page** (`enter`), with three tabs:
  - **Overview:** stats (progress, started, unstarted, forecast), a scope-vs-completed chart with the
    forecast as a sentence, the description, progress by assignee, resources (read-only), properties and
    members.
  - **Issues:** the project's issues grouped by status. `enter` opens one in the issue panel.
  - **Activity:** the newest page of the project's activity, under day headings. Clicking a row opens the
    issue.

**In the web app.** The Projects page and project detail.

**Actions and writes.**

| Key | Where | Action |
|---|---|---|
| `n` | list | new project (title prompt; status Planned, no priority, as on the web) |
| `⇧A` | list and page | archive, or restore an archived project, after a confirm |
| `r` | page | rename |
| `s` / `p` / `⇧L` | page | status / priority / lead pickers. In the list, click the field in the selected project's card. |
| `⇧O` | page | open the project's issues in the Issues list, with all of its layouts and filters |

**Keys (list).**

| Key | Does |
|---|---|
| `j`/`k`, `g`/`G` | move |
| `enter` | open the project page |
| `s` / `⇧S` | next / previous scope |
| `/` | search titles |
| `f` / `x` | filters / clear filters |
| `o` / `⇧O` | sort / reverse |
| `n` | new project |
| `⇧A` | archive / restore |

**Keys (project page).** `esc` (or `backspace`) back to the list, `←→`/`h l` switch tabs, then `s`, `p`,
`⇧L`, `r`, `⇧A` as above. On the Issues tab, `j`/`k` move, `enter` opens the issue and `⇧O` opens it in
the list.

**Modes.** Compact shows the list with no header row and no side card; `enter` drills into the page, which
is one column. Companion shows a card under the list and a properties column beside the overview. Management
shows the properties panel beside the list and the issue panel beside the Issues tab.

**Limitations.**

- No delete.
- No editing of dates, icon, visibility, workflow, members or resources.
- No project subscriptions.
- No board layout for projects, and no column picker.
- The Activity tab shows only the newest page.
- The progress chart draws the forecast as text, not as a dashed segment.

---

## Chat

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/chat-dark.webp">
  <img alt="Chat with an agent" src="images/chat-light.webp">
</picture>

**What it shows.** Your conversations with agents.

- **Session list:** pinned chats first, then the rest by last message, newest first. Archived chats are
  hidden until `v`. Each row shows the agent's avatar, the title (with an unread dot), a pin mark, the age of
  the last message, and the agent's name with a one-line preview. The navigation badge counts unread chats.
- **Thread:** the newest 40 messages, with a count of the earlier ones.
  - **Your messages** are bubbles.
  - **Agent replies** are prose with a foldable trace of their thinking, tool calls and results, and a
    footer ("Replied in 23s · 13:07") with a copy action. The latest reply's quick actions fill the
    composer.
  - **Failures** show an error card with the reason. A turn without a text reply says so. Wakeups show as a
    divider.
  - **A turn in flight** shows the transcript so far, the text as it streams in, a spinner with the web's
    status words (Queued, Thinking, Running a command, …) and an elapsed timer.
- **Composer:** Enter sends, Shift+Enter adds a line. `@` at a word start opens a member/agent picker, and
  `/` at a word start opens the agent's skills. Chips choose the agent and the project.

**In the web app.** The Chat page.

**Actions and writes.**

- **New chat** (`n`): pick an agent, grouped into "My agents" and "Others". The session is created on the
  first send, untitled, so the server names it from the first message.
- **While a turn is in flight**, sending follows the server's rules. When it allows it, the message is added
  to the current run. Otherwise it is queued to start after the run, or sending waits for the reply. Adding
  to a run is a chat message, not run control: there is no stop, cancel, reprioritise or clear-queue. Queued
  messages are listed read-only.
- **Chat management:** rename (`r`), set the project (`⇧P`), pin (`p`), archive or restore (`x`), and delete
  (`⇧D`, archived chats only, after a confirm, as on the web).
- Opening an unread chat marks it read.

**Keys.**

| Key | Does |
|---|---|
| `j`/`k` | move between chats |
| `enter` | open the thread, then write |
| `i` / `c` | write |
| `esc` / `h` | back to the list |
| `n` | new chat |
| `r` | rename |
| `⇧P` | project |
| `p` | pin / unpin |
| `x` | archive / restore |
| `⇧D` | delete (archived chats) |
| `o` | unfold or fold every finished trace |
| `v` | show / hide archived chats |

While writing: `enter` sends (or adds to the run, or queues), `shift+enter` adds a new line, `@` mentions,
`/` picks a skill, `ctrl+a` picks the agent, `ctrl+p` the project, and `esc` stops writing.

**Modes.** Compact and companion show the list or the thread, with a back button. Management puts the list
in a fixed panel with the thread beside it. In every mode the composer stays at the bottom of the pane.

**Streaming.** With a personal token the app receives realtime events, so the thread updates as they arrive.
Without realtime it polls every 1.5 seconds while a turn is in flight and the view is on screen. See
[Realtime](realtime.md).

**Agent tokens.** As with the [Inbox](#inbox), Multica keeps chats for their owner. An agent task token gets
a refusal, and the view shows how to give the app a personal token.

**Limitations.**

- No uploads, voice, annotations or page-context chip.
- No wakeup management.
- Mentions show as raw markdown links while you type.
- Only the last 40 messages are shown.

---

## Autopilots

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/autopilots-dark.webp">
  <img alt="Autopilots" src="images/autopilots-light.webp">
</picture>

**What it shows.** Autopilots run an agent or squad on a schedule, on a webhook call, or on demand.

- **List:** a header with scope tabs (All / Active / Paused with counts) and **New autopilot**, then rows:
  - the name, muted with a "Paused" chip when paused;
  - the assignee, with a presence dot for agents;
  - the trigger, with its schedule in words ("Every weekday 09:00 UTC", "Webhook: GitHub PRs and issues",
    "Manual only");
  - the last run, with a result dot and its age;
  - the next run, and the mode on wide panes.
- **Autopilot page:**
  - **Header:** a trigger icon, the title, one line on what it does, and Edit, Pause/Activate and
    **Run now**. A paused autopilot with a reason shows a banner.
  - **Properties:** status switch, agent or squad, output mode, issue title template, project, next and last
    run, subscribers, creator.
  - **Runbook:** the prompt, rendered as Markdown.
  - **Triggers:** kind, label, schedule or webhook filters in words, next or last fire, with edit and delete
    buttons. A webhook URL stays masked until you reveal it.
  - **Run history:** status, time, the run's issue or failure reason, source and duration. Skipped runs fold
    into one row.

**In the web app.** The Autopilots page, the autopilot page and the create/edit dialog.

**Actions and writes.**

| Action | Key | Notes |
|---|---|---|
| Pause / activate | `e`, button, status switch | Pausing is immediate. Activating asks first, because the triggers start runs again. |
| Run now | `r`, button | Asks first. A double confirm cannot start two runs. Paused autopilots refuse with a hint. A skipped or failed admission, or a quota limit, shows as a warning. |
| New autopilot | `n`, button | Creates the autopilot, then its trigger, as the web does. If the trigger fails the autopilot stays and the toast says so. |
| Edit | `⇧E` | Sends only the changed fields. |
| Delete autopilot | `x` | Asks first. |
| Add trigger | `t` | A new webhook trigger shows its URL once. |
| Edit trigger | `enter` on a trigger | Enabled, schedule and time zone, label, webhook event filters. |
| Delete trigger | `d` on a trigger | Asks first. |
| Show / copy webhook URL | `v` / `y` | `y` opens a sheet with a Copy button. |
| Rotate webhook URL | `⇧R` | Asks first, then shows the new URL once. |
| Scope / filter / sort | `s` / `f`, `F` / `o` | Filters: assignee, mode, trigger kind, creator. Sort: last run (default), next run, name, created. Picking the current sort reverses it. |
| Search | `/` | Opens the [search](#search) overlay. |

**Forms.** Create and edit are keyboard-first sheets with labelled fields. `tab`/`⇧tab` (or `↑↓`) move
between fields, `enter` advances (and opens the chooser on a choice field), `shift+enter` adds a line in
the prompt, `ctrl+s` saves and `esc` cancels.

- **Schedules** are entered as cron plus a time zone. As you type, the form asks the server for a preview
  and shows the schedule in words with the next three runs, or the server's error.
- **Validation** checks before saving: name, prompt and assignee are required; the title template allows
  only `{{date}}`; cron needs five fields or an `@descriptor`; webhook filters must be a valid JSON array.

**Keys.**

| Where | Keys |
|---|---|
| List | `j`/`k` move, `enter` open, `r` run now, `e` pause/activate, `n` new, `s` scope, `f` filter, `o` sort, `/` search |
| Autopilot page | `j`/`k` move between triggers and runs, `enter` edit trigger / open the run's issue / unfold skipped runs, `r`, `e`, `t` add trigger, `⇧E` edit, `x` delete, `esc` back |
| On a trigger | `d` delete. On a webhook: `v` show/hide URL, `y` copy URL, `⇧R` rotate |

**Modes.** Compact drills from the list into the autopilot page and shows only name and assignee in the
list. Companion shows the page under the list, with properties in two columns. Management gives the page the
full area, with a breadcrumb and properties in a column on the right. A run's issue opens in the issue
panel, beside the page in management mode.

**Limitations.**

- No visual schedule editor: raw cron with a preview and a plain-language readback.
- No access or collaborator management, and subscribers cannot be edited.
- No webhook signing secrets, delivery log, replay or payload preview.
- No quota panel, templates gallery or wakeups tab.
- Runs cannot be stopped.
- A `run_only` run's result shows as a JSON tree.
- The trigger column fills in as each autopilot's detail loads.

---

## Agents

**What it shows.** Who can do work in the workspace and what they are doing now. Three tabs: `a` agents,
`s` squads, `r` runtimes. The navigation badge counts running tasks.

- **Agents** (archived agents are hidden):
  - Each row shows the avatar with a presence dot (online, unstable, offline), name, model, a status chip
    ("Working 6", "Queued 1", "Online", "Unstable", "Offline", "Needs a runtime"), owner and access (wide
    panes), runtime, last active and runs in the last 30 days.
  - Sort order: last active first, then runs, then name, as on the web.
  - An agent's page shows **Now** (active tasks) and **Recent work** as rows that open their issue, plus
    properties: workload, owner, runtime, provider, device, model, access, runs and skills. The agent's
    instructions sit in a folded section.
- **Squads:** leader, members, handoff and created date. A squad's page lists its members and instructions.
- **Runtimes:** health (Online / Recently lost / Offline), CLI provider, mode, device, last seen and agent
  count. There is no runtime page.

**Presence** combines the runtime's availability with the agent's current tasks. An agent is unstable when
its runtime went offline less than 5 minutes ago. It is working when it has a running task, and queued when
its tasks are only queued, dispatched or waiting.

**In the web app.** The Agents, Squads and Runtimes pages.

**Actions.** None: the view is read-only context. `enter` on a work row opens the issue in the issue panel,
and edits there work as usual.

**Keys.**

| Key | Does |
|---|---|
| `j`/`k`, `g`/`G` | move |
| `enter` | open the agent's or squad's page; on a work row, open the issue |
| `esc` | back |
| `a` / `s` / `r` | agents / squads / runtimes |
| `/` | search |

**Modes.** Compact drills into the page. Companion shows the selected agent's page under the list. Management
shows the list, then the page with its properties in a column on the right. Under about 84 columns, the list
keeps only the agent and status columns.

**Limitations.**

- No creating, editing or archiving agents or squads, and no runtime binding.
- No scopes (mine, all, archived), filters, column menu or activity chart.
- Avatars are drawn icons and initials, not uploaded images.

---

## Search

**What it shows.** A modal search over issues and projects. It is not a command palette: it only finds
things and opens them. Open it with `/` in Agents and Autopilots, or with the Search button in the shell.

- **Search:** 300 ms after the last key it searches issues and projects in parallel. A slow reply never
  overwrites a newer query.
- **Identifiers:** `NW-42`, `nw-42` or a bare `42` resolve to that issue (when the prefix is the workspace's
  own) and rank first.
- **Results:** grouped into Issues (status glyph, identifier, title, status and the matched snippet) and
  Projects.
- **Closed issues** are included by default, as on the web. `tab` toggles them.

`enter` (or a click) opens an issue in Issues and a project on its page.

**In the web app.** The search dialog, limited to issues and projects. Pages, commands, agents, members,
views, autopilots, chats and recent items are not searched.

**Keys.** Type to search, `↑↓` (or `ctrl-n`/`ctrl-p`) to move, `enter` to open, `tab` to include or hide
closed issues, `esc` to close.

**Limitations.** A failed project search is ignored. A failed issue search shows an error.

---

## Issue panel and create form

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/run-confirm-dark.webp">
  <img alt="The run confirmation when assigning an agent" src="images/run-confirm-light.webp">
</picture>

The issue panel is the one issue detail used everywhere: as This window's detail, the reading pane in
management mode, and the peek or drawer in Issues, Board, Gantt, Frontier, Inbox, Projects, Autopilots and
Agents. The create form is the same everywhere too: New issue in the shell, `c` in Issues, `n` on the Board,
and new sub-issue in the panel.

**What it shows.** The web issue page:

- **Header:** a breadcrumb ("Website relaunch › NW-42") and the title.
- **Body:** the description as Markdown, and sub-issues grouped by stage with a progress ring.
- **Activity:** comment threads and activity lines, oldest first, with the latest 8 shown and
  "Show N earlier" to expand. Comment cards have reactions and actions (reply, resolve, edit, delete), and
  similar activities are coalesced.
- **Side panel:**
  - **Properties:** status, priority, assignee, project, labels, dates, stage, parent and custom properties.
  - **Relations:** blocked by, blocking, duplicates.
  - **Pull requests:** state, checks, mergeability, +/− lines.
  - **Deliverables:** files on the issue and its comments.
  - **Execution log:** runs, with agent, status, trigger, duration, tokens and cost.
  - **Subscribers**, **Metadata**, and "Created by".

**Actions and writes.**

- **Status** follows the issue's workflow. A step with a handler shows the server's handoff preview first.
  Moving an agent-owned issue out of Backlog asks "Start work now?" with a "Don't start yet" option.
- **Assignee:** members, agents (unarchived, with a runtime) and squads, recent picks first. Assigning an
  agent outside Backlog asks first, with a "Don't start yet" option.
- **Other fields:**
  - priority;
  - project (with a handoff confirm when it may enter a workflow step);
  - labels (type a new name to create one);
  - stage (sub-issues only);
  - start and due dates (`YYYY-MM-DD`, `today`, `tomorrow`, `+3d`, `+2w`, weekday names; empty clears);
  - parent;
  - custom properties, with one editor per type. Unknown kinds are shown read-only.
- **Title** (conflict-checked) and **description**. The description editor is in-app, or `ctrl+o` hands the
  pane to `$VISUAL`/`$EDITOR`.
- **Relations:** add or remove blocked-by and blocking links by identifier, mark or unmark a duplicate, and
  open any related issue in place.
- **Comments:** post, reply in a thread, resolve or reopen, and edit or delete your own. `@` opens a mention
  list. Before posting, "Will trigger" chips show who the comment will start. A comment that may start an
  agent run asks first ("Start an agent run?"). Starting the comment with `/note` never triggers anyone.
- **Subscribe or unsubscribe yourself.**
- **Pull requests:** link by URL, unlink, toggle auto-complete.
- **Deliverables:** `enter` fetches a fresh download link.
- **Runs:** read-only. `enter` opens a run's transcript.
- **The `e` menu** holds every field (including start date, parent, stage, custom properties, relations and
  linking a PR) and the issue actions:
  - run a quick action (asks first, since it starts an agent);
  - pin to this window or to the Multica sidebar;
  - mark unread;
  - delete (asks first).

**Create form.** A title, a description, and a row of property chips (status, priority, assignee, project,
labels, parent, stage, dates, custom properties).

- **Run hint:** when the issue will start an agent right after creation, a caption says so and creating asks
  first. "Don't start yet" creates it in Backlog.
- **Duplicates:** an active duplicate title offers to view the existing issue, create anyway, or go back.
- **Agent mode** ("Switch to agent") sends a prompt to an agent or squad, which creates the issue.
- **Create another** keeps the form open after creating.

**Keys.**

| Key | Does |
|---|---|
| `j`/`k` | item in the focused section |
| `J`/`K` | next / previous section |
| `g` | jump to a section |
| `z` | fold the section |
| `enter` | edit the selected field / open a sub-issue or relation / comment or PR actions / run transcript / fresh download link |
| `backspace` | back after opening a sub-issue or relation in place |
| `s` `a` `p` (or `!`) `P` `l` | status, assignee, priority, project, labels |
| `d` `t` `D` | due date, title, description |
| `c` / `r` / `x` | comment / reply to the selected thread / resolve or reopen it |
| `e` | edit menu |
| `N` | new sub-issue |

| Where | Keys |
|---|---|
| Composer | `enter` send, `shift+enter` new line, `@` mention (`↑↓`, `enter`/`tab` insert, `esc` dismiss), `esc` close (keeps the draft) |
| Description editor | `enter` new line, `ctrl+s` save, `ctrl+o` `$EDITOR`, `esc` cancel |
| Run transcript | `n`/`p` page, `g`/`G` first/last, `t` expand or fold tool input and output, `esc` close |
| Create form | `tab`/`↑↓` field, `←→` between chips, `enter` edit (on the title: create), `⌫` clear, `ctrl+s` create, `esc` cancel |

Views that use `p`, `n` or `u` themselves still reach the panel's priority through `!` and everything else
through `e`.

**Modes.** Compact is one column with a row of section pills (All, Sub-issues, Relations, PRs, Files,
Runs, Activity). A pill opens that section and folds the others, so it sits right under the row. Companion
and management use the web layout: a reading column beside a side panel. On very wide panes the reading
column is capped at a comfortable width. When the composer is open, it is docked at the bottom of the pane.

**Limitations.**

- Runs are read-only: no cancel, rerun, stop or steer.
- No subtree subscribe, and no subscribing other people.
- No wakeups, environments, apps or plugins.
- No attachment uploads, and no version grouping of deliverables.
- No copy link or identifier (Tern gives programs no clipboard write).
- No live collaborative editing of the description. The editor warns about concurrent edits and uses the
  server's conflict check.
- `J`/`K` into a section below the fold does not scroll the page. In compact mode, use the section pills.
- Deliverables are rows, not image thumbnails.
- Folded sections are not remembered between issues.

See [Styling](styling.md) for how the views are drawn and [Testing](testing.md) for how they are tested.
