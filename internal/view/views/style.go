package views

import "github.com/theblazehen/tern-multica/internal/app"

// The directory's sheet: the web's collection list (CollectionList): a caption header, 34 px rows
// with hover and a neutral selected fill, no dividers, the star at the row end.
func init() { app.RegisterStyle("50-views", css) }

const css = `
.sf-col[data-role='views.grid'] { gap: 0; }
.sf-row[data-role='views.head'] { min-height: 30px; padding: 0 12px; font: 500 12px/16px var(--sans); color: var(--mc-muted); box-shadow: inset 0 -1px 0 var(--mc-line-soft); margin-bottom: 4px; }
.sf-row[data-role='views.head'] > .sf-text { font: 500 12px/16px var(--sans); color: var(--mc-muted); }
.sf-row[data-role='views.row'] { min-height: 34px; padding: 0 12px; border-radius: 6px; transition: background-color 150ms ease; }
.sf-row[data-role='views.row']:hover { background: var(--mc-hover); }
.sf-row[data-role='views.row'][data-mark~='sel'] { background: var(--mc-sel); }
.sf-row[data-role='views.row'] .sf-icon { width: 15px; height: 15px; color: var(--mc-muted); }
.sf-row[data-role='views.row'] .sf-icon .ico { width: 15px; height: 15px; }
.sf-text[data-role='views.cell'] { font-size: 12.5px; color: var(--mc-muted); }
.sf-text[data-role='views.star'] { text-align: center; font-size: 14px; }
.sf-text[data-role='views.star']:hover { color: var(--mc-warning); }
`
