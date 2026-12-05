# Layouts

tern-multica is one app whose layout follows the width of its Tern pane. A narrow column beside your
coding agent, a medium window or a strip under the agent, and a whole screen each get a layout that
fits. Resizing or moving the pane switches the layout live; the active view, its selection, open
filters and the pinned ticket stay where they were.

- [Modes at a glance](#modes-at-a-glance)
- [What every mode shares](#what-every-mode-shares)
- [Compact](#compact)
- [Companion](#companion)
- [Management](#management)
- [Forcing a mode or a shell](#forcing-a-mode-or-a-shell)

## Modes at a glance

| Pane width | Mode | Layout |
| --- | --- | --- |
| < 70 columns (a ~430 px column beside the agent) | compact | the web app as on a phone: a header with the menu chip, the view's title and the pinned ticket as a pill; a segmented view switcher; the view in a page card; a one-line key legend |
| 70–129 columns (a ~865 px window, or a strip under the agent) | companion | the web app's pill navigation with icons and counts (overflow under **More**), Search and New issue buttons, a pinned bar for the ticket, the view in a page card, the key legend |
| ≥ 130 columns (a laptop screen, a monitor, a window of its own) | management | a mail client's three panes: folders, the folder's list, and the selected issue in a reading pane |

The breakpoints are the same ones the views use to pick their own density (compact, normal, wide;
`app.DensityFor`), so a mode and the views inside it always agree.

## What every mode shares

- **Home leads.** Home is first in every switcher, nav bar and folder list. Without `--view`, the app
  starts on Issues with the issue selected when `--issue` is given, else on **This window** when the
  pane has a pinned ticket, else on Home.
- **Back to Home.** After you jump from Home to another view (a tile, a key or a click), `esc` on that
  view returns to Home when the view has nothing of its own to close. The legend then shows
  `esc back to Home`. Moving on to a third view forgets the jump.
- **The pinned ticket is always on screen**: a pill (compact), a bar (companion) or a card at the top of
  the folders (management). See [pins in Usage](usage.md#pinning-a-ticket-to-a-pane).
- **The key legend is always on screen** at the bottom. `?` expands it where the legend is shortened.
- **Data source.** The legend bar or folder foot shows how fresh the data is: `● Live` (websocket),
  `Reconnecting`, `Polling` or `Fixture`, plus a **Demo data** badge when you run the bundled demo
  fixture. See [Realtime](realtime.md).
- **Search and New issue** open as modal sheets that take every key until closed. Creating an issue asks
  before any assignment that could start an agent run (see
  [run confirmation](usage.md#run-confirmation)).
- Every mode is drawn in the Multica web app's palette, glyphs and page headers ([Styling](styling.md)).

## Compact

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/compact-dark.webp">
  <img alt="Compact mode in a narrow column beside a coding agent" src="images/compact-light.webp">
</picture>

For a column of fewer than 70 cells, typically a ~430 px split beside the agent.

- **Header:** the menu chip, the view's title, and the pinned ticket as a pill at the end: status glyph
  (with a halo while an agent works on it), identifier, time in status, an agent dot and a blocked mark.
  Its tooltip has the title. Clicking it opens **This window**.
- **Switcher:** a segmented control showing the views around the current one.
- **Menu sheet (`⇧V`):** Search, New issue and every view with its icon, count and digit, plus a summary
  of the pinned ticket.

| Key | Does |
| --- | --- |
| `[` `]` | previous / next view (wraps) |
| `1`–`9`, `0` | jump to the first ten views |
| `⇧V` | open the menu sheet (`j`/`k` move, `enter` open, digits jump, `esc` close) |
| `q`, `ctrl+c` | quit |

## Companion

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/companion-dark.webp">
  <img alt="Companion mode: the Issues list with an issue peeked below" src="images/companion-light.webp">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/strip-dark.webp">
  <img alt="Companion mode in a short strip under the agent" src="images/strip-light.webp">
</picture>

For 70–129 columns: a medium window, or a full-width strip under the agent.

- **Navigation:** the web app's pill tabs with icons and counts. Pills that do not fit go under
  **More**; the current view is always shown inline. Search and New issue sit at the end of the row.
- **Pinned bar:** under the nav, the pinned ticket's status glyph, identifier, title, a `● Working` mark
  while an agent runs, status with time in status, and its checklist progress. Click it (or press `` ` ``
  then `enter`) to open **This window**.
- **Short strips:** below 26 terminal rows the bar folds into a ticket pill at the end of the nav and
  the legend keeps to one line, so a short strip still shows the view's header and first rows.

| Key | Does |
| --- | --- |
| `tab` `⇧tab`, `[` `]` | next / previous view |
| `1`–`9`, `0` | jump to the first ten views |
| `` ` `` | focus the pinned bar (`enter` opens This window, `esc` goes back) |
| `?` | show every key |
| `q`, `ctrl+c` | quit |

The **More** menu and the Search / New issue buttons are pointer-driven; `esc` closes the More menu.

## Management

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/management-issues-dark.webp">
  <img alt="Management mode: folders, the Issues list and the reading pane" src="images/management-issues-light.webp">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="images/management-wide-dark.webp">
  <img alt="Management mode on a wide monitor" src="images/management-wide-light.webp">
</picture>

For 130 columns and more. It is laid out like a classic mail client, framed like the web app: folders
on a gray frame, the list and the reading pane in a white page card.

**Folders** mirror the web sidebar:

| Group | Folders |
| --- | --- |
| (top) | the pinned-ticket card, then Home |
| Work | Issues, My issues, Board, Gantt, Frontier |
| Plan | Projects, Views (with up to 8 saved views listed under it), Pins |
| Talk | Inbox, Chat |
| Automate | Autopilots, Agents |

A view without a folder of its own lands in a trailing **More** group. The workspace name, Search and
New issue sit at the top, the data source at the foot.

**Panes.** Issues, My issues and Inbox are lists: they render only their rows in the middle pane and the
selected issue opens in the reading pane on the right, with the full issue panel (every field editable,
description, comments, sub-issues, pull requests, runs). The reading pane follows the cursor after a
short pause (150 ms), so holding `j` does not fetch every issue. Its header is the web issue page's
breadcrumb (`📁 Project › NW-42 Title`) with buttons for the pin, previous / next issue and close. All
other views (Board, Gantt, Frontier, Projects, Chat, Autopilots, Agents, Home, This window) take the
middle and right panes together and use their own peek drawers.

When nothing is selected, the reading pane shows the pinned ticket (`📌 This window › NW-42 …`).

**Focus.** One pane has the keys at a time. It is marked with a brand underline under its page header,
and the legend bar starts with its name (`Folders`, the view's title, or `Reading`). Clicking a pane
focuses it.

| Key | Does |
| --- | --- |
| `tab` `⇧tab` | next / previous pane |
| `h` `l` | pane left / right (unless the focused content uses them, as the board does) |
| `enter` (list) | open the selection in the reading pane and focus it |
| `esc` (reading) | back to the list |
| `[` `]` | previous / next folder, from any pane |
| `j` `k` (folders) | move between folders, opening each as you go |
| `1`–`9` (folders) | jump to a folder |
| `enter` `l` (folders) | go to the list |
| `/` `c` (folders) | Search, New issue |
| `ctrl+b` | fold the folders to icons / unfold |
| `\|` `=` | swap which of list / reading is wider, make them even (list views) |
| drag the divider | resize list vs reading (kept until `\|` or `=`) |
| `q` | quit (when no pane is typing) |

**Geometry.**

| Pane width | Folders | List and reading pane |
| --- | --- | --- |
| 160+ columns | full rail with labels and digit keycaps, 26 cells growing to 32 on wide monitors | side by side |
| 130–159 columns | slim rail (20 cells) | side by side |
| < 130 columns (only with `--mode management` or `--shell mail`) | icons only | side by side; stacked below ~100 columns |

In a short pane every folder stays visible: the rail first tightens its spacing and the pinned-ticket
card shrinks to one line; if that is not enough, the saved views fold under one `Saved views N ›` row
(click to unfold; the active saved view always shows).

## Forcing a mode or a shell

- `--mode compact|companion|management` pins one layout regardless of width (`auto`, the default,
  follows the width). For example `--mode companion` on a monitor shows every nav pill inline, and
  `--mode compact` in a medium window gives the phone layout.
- `--shell` picks the whole layout family: `adaptive` (the default, described above), `mail` (the
  management layout at any width) or `tabs` (a minimal reference layout: a head row, one tab per view,
  the active view and the legend; `tab`/`⇧tab`, `[` `]` and digits switch views).

Shells are a small interface (`app.Shell`); see [Architecture](architecture.md#shells) for how to write
one.
