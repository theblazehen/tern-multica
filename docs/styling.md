# Styling

tern-multica draws its UI with Tern's TSP kinds (`github.com/stencil-hq/tern-sdk/go/tern/ui`) and
restyles them with program stylesheets so the app looks like the Multica web app: the same palette in
light and dark, the same status and priority glyphs, label colors, avatars, list rows, board cards and
page headers. This page explains how the look is built and what Tern's stylesheet support allows.

- [Theme sheets](#theme-sheets)
- [Tokens](#tokens)
- [Glyphs, chips and avatars](#glyphs-chips-and-avatars)
- [Kit helpers and roles](#kit-helpers-and-roles)
- [Adding styles to a view](#adding-styles-to-a-view)
- [Following the Tern theme instead](#following-the-tern-theme-instead)
- [What TSP stylesheets cannot do](#what-tsp-stylesheets-cannot-do)

## Theme sheets

`internal/theme` embeds the CSS in `internal/theme/css/` and registers it from `init` with
`app.RegisterStyle`. Sheets install sorted by name, so the global ones come before every view's own
sheet:

| Sheet | Contents |
| --- | --- |
| `00-theme` | the tokens (`tokens-web.css`), the remap of Tern's own variables, the page canvas and the type roles (`base.css`) |
| `10-kinds` | Tern's stock kinds restyled the web way (`kinds.css`): tables, tabs, lists and nav, cards, sections, buttons, badges, keys, inputs, overlays, pickers, scrollbars |
| `20-kit` | the kit components (`kit.css`): status and priority glyphs, label and meta chips, avatars, issue rows and group heads, board columns and cards, property rows |

Tern scopes program sheets to the app's surface. Rules lead with `.sf-sans`, the region class of a sans
surface, so they outrank Tern's defaults by one class without `!important`. Because the stock kinds are
restyled globally, any view that uses plain `ui.Table`, `ui.Tabs`, `ui.Card`, `ui.Button` and so on gets
the web look with no extra code.

## Tokens

All colors are CSS custom properties set on `.sf` with `light-dark()`, so they follow Tern's light or dark
mode. They are the web app's design tokens:

| Token | Light | Dark | Used for |
| --- | --- | --- | --- |
| `--mc-fg` | #09090b | #fafafa | text |
| `--mc-muted` | #64636e | #9f9fa9 | secondary text, ids, nav labels |
| `--mc-faint` | #81818b | #7f7f89 | chevrons, counts, empty dashes |
| `--mc-canvas` | #fbfbfb | #111114 | page background |
| `--mc-shell` | #f3f3f4 | #0c0c0e | the gray app frame |
| `--mc-surface` | #ffffff | #18181b | cards |
| `--mc-raised` | #ffffff | #1e1e21 | menus, dialogs |
| `--mc-hover`, `--mc-sel` | #f4f4f5, #eeeef0 | #27272a, #2d2d31 | row hover, selection |
| `--mc-line` | #e4e4e7 | white 10 % | borders |
| `--mc-primary` | #18181b | #e4e4e7 | primary buttons |
| `--mc-brand` | #0070e3 | #4390ee | links, unread dots, counts |
| `--mc-success`, `--mc-warning`, `--mc-info`, `--mc-danger` | #1c882d, #dca400, #0072d5, #e7000b | #4aa651, #cb9400, #0f92f7, #ff6467 | semantic tones |
| `--mc-high` | #ec6f00 | #f67f2f | high priority |

Tern's own variables (`--t1`…`--t4`, `--l1`, `--l2`, `--accent`, selection and tone colors, the primary
button gradient, and its markdown text tokens) are remapped to these, which is how stock kinds pick up
the palette. Rows are 32 px (`--mc-row-h`), the base radius is 8 px (`--mc-radius`).

**Type roles** (`ui.Text{Role: …}`): `mc.display` 22/28 semibold (issue title), `mc.title` 18/26,
`mc.heading` 14.5/22, `mc.body` 14/21, `mc.label` 12.5/17 muted, `mc.caption` 12/16 muted (ids, meta),
`mc.micro` 11/15 muted. The face is Tern's sans (Geist).

## Glyphs, chips and avatars

These are drawn in pure CSS on `el.Span` nodes with classes and `data-*` attributes, since program sheets
cannot load images.

- **Status** (`kit.StatusIcon`): 14 px rings as in the web app. Backlog is a dotted ring, todo an empty
  ring, in progress a half pie in yellow, in review a three-quarter pie in green, done a blue disc with a
  check, blocked a red ring with a slash, cancelled a ring with a cross. `kit.StatusTone` gives text the
  same hues; `kit.StatusDot` gives table and picker dots a tone the theme draws as the glyph.
- **Priority** (`kit.PriorityIcon`): urgent is a red rounded square with "!"; high, medium and low are three
  bars with 3, 2 or 1 filled in orange, yellow or blue; none is a dash.
- **Labels** (`kit.LabelChip`): a filled pill. A label's hex color is quantized to one of ten palette
  slots by nearest hue (`kit.PaletteSlot`, a port of the web app's palette), because nodes cannot carry
  inline styles. Text is dark or light by luminance (`kit.LabelTextColor`).
- **Avatars** (`kit.Avatar`, `kit.AvatarOf`): neutral circles with initials (`kit.Initials`: the first letter of
  the first two words, "Maya Chen" → "MC"); agents get a small bot face and a presence dot, squads a
  rounded square.
- **Meta chips** (`kit.Chip`, `kit.ProjectChip`): muted rounded pills with a small icon (📁 project).

## Kit helpers and roles

`internal/kit` holds pure helpers that return TSP elements; views compose them instead of styling nodes
themselves. The main ones:

| Helper | Draws |
| --- | --- |
| `IssueLine(q, is, now, LineOpts)` | the web list row: priority, id, title, labels, project, due date, assignee avatar; variants by room (`VariantFor(size)`: compact, normal, master, wide) and an optional two-line form for narrow master panes |
| `GroupHead`, `GroupHeadWith` | a group bar with chevron, status glyph, name, count, optional checkbox and "+" |
| `IssueColumns`, `IssueRow` | a `ui.Table` of issues in the web look (`Role: kit.RoleIssues`) |
| `Head(title, meta, end…)` | a page header; shells turn the first one of a view into the pane's header |
| `Section`, `PropertyRow`, `ValueText` | detail blocks and label/value rows |
| `StatusIcon`, `IssueStatusIcon`, `PriorityIcon`, `LabelChip(s)`, `Chip`, `ProjectChip`, `Badge`, `Count`, `Kbd`, `ProgressChip`, `Checkbox` | the components above |
| `Avatar`, `AvatarOf`, `ActorAvatar`, `Avatars` | people, agents and squads |
| `Legend`, `Toasts` | the key legend and toasts |
| `Empty`, `Loading`, `Failed`, `Explain` | the designed empty, loading and error states |
| `Pick`, `Line` | pickers and line editors used by forms |

Hooks the sheets style are `data-role` values (`kit.Role*`: `mc.page`, `mc.shell`, `mc.panel`, `mc.head`,
`mc.row`, `mc.group`, `mc.issues`, `mc.column`, `mc.card`, `mc.nav`, `mc.chips`, `mc.section`, `mc.prop`,
`mc.comment`, `mc.composer`, `mc.legend`, `mc.toast`, `mc.kbd`) and marks: the selected state is always
`Mark: kit.MarkSel` (a neutral fill, no accent bar) and the keyboard cursor `kit.MarkCursor` (a 1 px ring).

## Adding styles to a view

A view that needs more than the kit registers its own sheet from `init`:

```go
func init() { app.RegisterStyle("40-myview", css) }
```

Name sheets so they sort after `20-kit`. Use `data-role` hooks with a view prefix (`mv.…`) and read
colors from the tokens (`var(--mc-muted)`) rather than hard-coding them, so the sheet works in light and
dark and with `FollowTernTheme`. Many views keep their sheet in a `style.go` or a `*.css` file next to
the code.

## Following the Tern theme instead

`theme.FollowTernTheme` (a constant in `internal/theme/theme.go`, `false` by default) switches the
neutral palette (text, lines, canvas, surfaces, selection, brand) from the web app's colors to the
running Tern theme (`tokens-tern.css`). Status, priority and label colors stay the web app's either way.

## What TSP stylesheets cannot do

| Not available | Substitute |
| --- | --- |
| `url()`: images, logos, SVG masks, avatar pictures | CSS gradients and `::after` glyphs; initials avatars; Tern's icon set |
| loading fonts (`@font-face`), so no Inter | Tern's Geist sans with the web app's weights |
| styling the region itself (`.sf-main` background, padding) | shells paint a root `ui.Col` (`mc.shell`, `mc.panel`); the area just outside it stays Tern's own background |
| inline styles per node | quantize to classes and `data-*` attributes (label palette slots) |
| `position: fixed`, `:has()`, `~`, `rem`, `conic-gradient`, `text-shadow`, `aspect-ratio`, container queries, `@media (min-width)` | flex layout, `px`/`em`, `oklch()`, linear gradients; layout decisions are made in Go from `app.Size` |
| arbitrary nodes in table cells | restyle the cell dot as a glyph, or use composite rows (`IssueLine`) where icons, chips and avatars are needed |
| table row height | Tern places table body rows at a fixed pitch; lists that need the web's 32 px rows use `IssueLine` rows |
| toasts | Tern draws toasts in its own window chrome, outside program sheets |

Supported and used: `light-dark()`, `oklch()`, relative colors (`rgb(from var(--x) r g b / 40%)`),
`::after` content, layered gradients, `data-*` attribute selectors and per-role font sizes.
