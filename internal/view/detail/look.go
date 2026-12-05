package detail

import (
	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/el"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/kit"
)

func init() { app.RegisterStyle("50-detail", detailCSS) }

var kitAgo = kit.Ago

// elSpan is a bare classed span (CSS-drawn marks: live dot, reaction pill).
type elSpan struct{ key, class, title, text string }

func (s elSpan) el() tern.Element {
	return el.Span{Common: ui.Common{Key: s.key, Title: s.title}, Class: s.class, Text: s.text}
}

// noShrink keeps a node at its content height inside a bounded scroll (cards would clip otherwise).
func noShrink() *float64 { z := 0.0; return &z }

// detailCSS is the issue page's own sheet (after the theme's 00-/10-/20- sheets): the web's issue-detail.tsx,
// prop-row.tsx, comment-card.tsx and comment-input.tsx in the theme's tokens (--mc-*), for roles mc.dt.*
// set by this package (the picker glyphs live in the theme: kit.RolePickStatus / kit.RolePickPriority).
const detailCSS = `
/* the page: 8 px gutters so row hover fills and cursor rings (which bleed 8 px past the text) are not
   clipped by the pane edge */
:is(.sf-row, .sf-col)[data-role='mc.dt.page'] { padding: 0 8px; }

/* head: breadcrumb, then the large title (the web draws no rule under it; a description often opens
   with one) */
:is(.sf-row, .sf-col)[data-role='mc.dt.head'] { padding-bottom: 4px; }
.sf-row[data-role='mc.dt.marks'] { flex: none; margin-top: 6px; }
.sf-row[data-role='mc.dt.crumb'] { min-height: 22px; color: var(--mc-muted); }
.sf-row[data-role='mc.dt.live'] { margin-left: 6px; }
.sf-icon[data-role='mc.dt.crumbicon'], .sf-icon[data-role='mc.dt.crumbicon'] .ico { flex: none; width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='mc.dt.crumb'] > .sf-text[data-role='mc.caption'] { cursor: pointer; }
.sf-row[data-role='mc.dt.crumb'] > .sf-text[data-role='mc.caption']:hover { color: var(--mc-fg); }
.sf-text[data-role='mc.dt.ident'] { font: 500 12.5px/16px var(--sans); color: var(--mc-fg); font-variant-numeric: tabular-nums; }
:is(.sf-row, .sf-col)[data-role='mc.dt.head'] > .sf-text[data-role='mc.display'] { font-size: 23px; line-height: 30px; cursor: text; }
:is(.sf-row, .sf-col)[data-role='mc.dt.head'] > .sf-text[data-role='mc.title'] { cursor: text; }

/* side panel (the web's 320 px properties panel): a hairline on its left, hairlines between sections,
   13 px semibold titles with a small chevron after them */
.sf-col[data-role='mc.dt.side'] { padding-left: 18px; box-shadow: inset 1px 0 0 var(--mc-line-soft); }
.sf-col[data-role='mc.dt.side'] > .sf-col[data-role='mc.section'] + .sf-col[data-role='mc.section'] { margin-top: 8px; padding-top: 12px; box-shadow: inset 0 1px 0 var(--mc-line-soft); }
.sf-text[data-role='mc.dt.sechead'] { font: 600 13px/18px var(--sans); color: var(--mc-fg); letter-spacing: -0.003em; }
.sf-row[data-role='mc.section.head'] { cursor: default; }
.sf-row[data-role='mc.section.head'].sf-act { cursor: pointer; }
.sf-icon[data-role='mc.dt.chev'], .sf-icon[data-role='mc.dt.chev'] .ico { flex: none; width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='mc.section.head']:hover .sf-icon[data-role='mc.dt.chev'] { color: var(--mc-fg); }
.sf-text[data-role='mc.dt.cost'] { font: 500 12px/16px var(--sans); color: var(--mc-fg2); font-variant-numeric: tabular-nums; flex: none; }
.sf-text[data-role='mc.dt.created'] { padding-top: 14px; font-size: 12px; line-height: 17px; color: var(--mc-muted); }
.sf-text[data-role='mc.dt.created'] .sf-t-muted { color: var(--mc-muted); }

/* rows inside sections: flush with the section titles, 30 px, hover fill; the keyboard cursor a ring */
.sf-col[data-role='mc.dt.secbody'] > .sf-row[data-role='mc.row'] { min-height: 30px; padding: 0 8px; margin: 0 -8px; }
.sf-col[data-role='mc.dt.side'] .sf-row[data-role='mc.row'] { font-size: 12.5px; }
.sf-row[data-role='mc.dt.addrow'] { min-height: 30px; padding: 0 8px; margin: 0 -8px; border-radius: 6px; cursor: pointer; transition: background-color 150ms ease; }
.sf-row[data-role='mc.dt.addrow']:hover { background: var(--mc-hover); }
.sf-text[data-role='mc.dt.add'] { font-size: 12.5px; color: var(--mc-muted); }
.sf-row[data-role='mc.dt.addrow']:hover .sf-text[data-role='mc.dt.add'] { color: var(--mc-fg); }
:is(.sf-row[data-role='mc.dt.addrow'], .sf-row[data-role='mc.prop'], .sf-row[data-role='mc.dt.fold'])[data-mark='cursor'] { box-shadow: inset 0 0 0 1px rgb(from var(--mc-ring) r g b / 60%); }
.sf-row[data-role='mc.prop'] { min-height: 32px; }
.sf-row[data-role='mc.prop'] > .sf-text[data-role='mc.label'] { width: 96px; font-size: 12.5px; }
.sf-row[data-role='mc.prop'].sf-act { cursor: pointer; }
.sf-icon[data-role='mc.dt.addicon'], .sf-icon[data-role='mc.dt.addicon'] .ico,
.sf-icon[data-role='mc.dt.valicon'], .sf-icon[data-role='mc.dt.valicon'] .ico { flex: none; width: 14px; height: 14px; color: var(--mc-faint); }
.sf-text[data-role='mc.dt.substage'] { padding: 8px 0 2px; font: 500 11.5px/15px var(--sans); color: var(--mc-muted); }
.sf-col[data-role='mc.dt.secbody'] > .sf-text[data-role='mc.caption'] { padding: 4px 0; }
.sf-row[data-role='mc.prop'] .sf-text[data-role='mc.caption'] { flex: none; }
.sf-col[data-role='mc.section'][data-mark='folded'] { padding: 0; }
.sf-col[data-role='mc.section'][data-mark='folded'] > .sf-row[data-role='mc.section.head'] { margin-bottom: 0; }

/* this package's dialogs (confirms, menus): the keyboard cursor row filled, as Tern fills only on hover */
.sf-overlay .sf-item[data-mark='sel'] { border-radius: 6px; background: var(--mc-sel); }

/* description: the web's 14/22 reading text, quiet tools under it */
.sf-md[data-role='mc.dt.prose'] { font-size: 14px; line-height: 22px; color: var(--mc-fg); }
.sf-text[data-role='mc.dt.placeholder'] { font-size: 14px; line-height: 22px; color: var(--mc-faint); cursor: text; }
.sf-row[data-role='mc.dt.tools'] { opacity: 0.7; transition: opacity 150ms ease; }
.sf-row[data-role='mc.dt.tools']:hover { opacity: 1; }
.mc-dt-react { display: inline-flex; flex: none; align-items: center; height: 22px; padding: 0 8px; border-radius: 999px; font: 500 12px/16px var(--sans);
  color: var(--mc-fg2); background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line); font-variant-numeric: tabular-nums; }
.mc-dt-react.on { color: var(--mc-brand); background: rgb(from var(--mc-brand) r g b / 8%); box-shadow: inset 0 0 0 1px rgb(from var(--mc-brand) r g b / 35%); }

/* activity: quiet event lines, comment cards holding their thread, the fold toggle */
.sf-row[data-role='mc.dt.fold'] { min-height: 26px; padding: 0 6px; border-radius: 6px; cursor: pointer; color: var(--mc-muted); }
.sf-row[data-role='mc.dt.fold']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.dt.fold'] .sf-icon, .sf-row[data-role='mc.dt.fold'] .sf-icon .ico { width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='mc.dt.event'] { padding: 2px 4px; }
.sf-text[data-role='mc.dt.evtext'] { font-size: 12.5px; line-height: 18px; color: var(--mc-muted); }
.sf-text[data-role='mc.dt.evtext'] .sf-t-strong { font-weight: 500; color: var(--mc-fg2); }
.sf-icon[data-role='mc.dt.evicon'], .sf-icon[data-role='mc.dt.evicon'] .ico { flex: none; width: 16px; height: 16px; color: var(--mc-faint); }
.sf-col[data-role='mc.dt.thread'] { border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); overflow: hidden; }
.sf-col[data-role='mc.dt.cmt'] { padding: 12px 16px 12px 14px; transition: background-color 150ms ease; }
.sf-col[data-role='mc.dt.thread'] > .sf-col[data-role='mc.dt.cmt'] + .sf-col[data-role='mc.dt.cmt'],
.sf-col[data-role='mc.dt.thread'] > .sf-col[data-role='mc.dt.cmt'] + .sf-row[data-role='mc.dt.fold'] { box-shadow: inset 0 1px 0 var(--mc-line-soft); }
.sf-col[data-role='mc.dt.thread'] > .sf-row[data-role='mc.dt.fold'] { margin: 0; padding: 0 16px 0 46px; border-radius: 0; min-height: 32px; }
.sf-col[data-role='mc.dt.cmt'][data-mark='sel'] { background: rgb(from var(--mc-sel) r g b / 70%); }
.sf-row[data-role='mc.dt.chead'] { min-height: 26px; }
.sf-text[data-role='mc.dt.author'] { font: 600 13px/18px var(--sans); color: var(--mc-fg); }
.sf-col[data-role='mc.dt.cbody'] { padding-left: 32px; }
.sf-row[data-role='mc.dt.acts'] { opacity: 0; transition: opacity 120ms ease; }
.sf-col[data-role='mc.dt.cmt']:hover .sf-row[data-role='mc.dt.acts'],
.sf-col[data-role='mc.dt.cmt'][data-mark='sel'] .sf-row[data-role='mc.dt.acts'] { opacity: 1; }

/* the composer (comment-input.tsx): a radius-10 card with a hairline ring; ring + halo while writing */
.sf-col[data-role='mc.composer'] { padding: 10px 10px 8px 12px; border-radius: 10px; background: var(--mc-surface); cursor: text;
  box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); transition: box-shadow 150ms ease; }
.sf-col[data-role='mc.composer']:hover { box-shadow: inset 0 0 0 1px var(--mc-ring), var(--mc-shadow); }
.sf-col[data-role='mc.composer'][data-mark='cursor'] { box-shadow: inset 0 0 0 1px var(--mc-ring), var(--mc-shadow); }
.sf-col[data-role='mc.composer'][data-mark='focus'] { cursor: auto; box-shadow: inset 0 0 0 1px var(--mc-ring), 0 0 0 3px rgb(from var(--mc-ring) r g b / 22%); }
.sf-col[data-role='mc.composer'] > .sf-text[data-role='mc.dt.placeholder'] { min-height: 30px; }
.sf-col[data-role='mc.composer'] .sf.sf-editor, .sf-col[data-role='mc.composer'] .sf.sf-editor.focused { background: transparent; box-shadow: none; }
.sf-row[data-role='mc.dt.cbar'] { min-height: 28px; }
.sf-row[data-role='mc.dt.cbar'] .sf-text[data-role='mc.caption'] { color: var(--mc-faint); font-size: 11.5px; }
.sf-button[data-role='mc.dt.send'] { flex: none; width: 26px; min-width: 26px; height: 26px; padding: 0; border-radius: 50%; justify-content: center; }

/* the open composer docked at the bottom of the pane (an inset drawer sized to its content, no grabber):
   the drawer card is the composer itself */
.sf.sf-overlay.at-side.side-bottom[data-role='mc.dt.dock'] { --ov-size: auto; }
.sf.sf-overlay.at-side[data-role='mc.dt.dock'] > .sf-ov-card { height: auto; max-height: 70%; top: auto; padding: 0; background: transparent; box-shadow: none; backdrop-filter: none; pointer-events: none; }
.sf.sf-overlay[data-role='mc.dt.dock'] > .sf-ov-card::before, .sf.sf-overlay[data-role='mc.dt.dock'] > .sf-ov-card::after { display: none; }
.sf.sf-overlay[data-role='mc.dt.dock'] .sf-ov-body { padding: 0; display: flex; flex-direction: column; justify-content: flex-end; height: 100%; }
.sf.sf-overlay[data-role='mc.dt.dock'] .sf-col[data-role='mc.composer'] { pointer-events: auto; background: var(--mc-raised); box-shadow: inset 0 0 0 1px var(--mc-ring), var(--mc-pop-shadow); }
.sf-col[data-role='mc.composer'] .sf.sf-editor, .sf-col[data-role='mc.composer'] .sf.sf-editor * { font-family: var(--sans); font-size: 14px; line-height: 21px; }

/* compact: the section jump row under the title (caption pills; the shown section filled) */
.sf-row[data-role='mc.dt.jump'] { padding-bottom: 8px; box-shadow: inset 0 -1px 0 var(--mc-line-soft); }
.sf-text[data-role='mc.dt.jumpchip'] { padding: 2px 8px; border-radius: 999px; font: 500 12px/18px var(--sans); color: var(--mc-muted); cursor: pointer;
  box-shadow: inset 0 0 0 1px var(--mc-line); transition: background-color 150ms ease; }
.sf-text[data-role='mc.dt.jumpchip']:hover { color: var(--mc-fg); background: var(--mc-hover); }
.sf-text[data-role='mc.dt.jumpchip'][data-mark='on'] { color: var(--mc-fg); background: var(--mc-sel); box-shadow: none; }

/* the create modal (create-issue-modal): borderless large title and description, pill chips for the
   properties, a footer bar under a hairline */
.sf-col[data-role='mc.cf.form'] { gap: 10px; }
.sf-overlay[data-role='mc.cf.modal'] .sf-ov-card { width: 620px; max-width: calc(100% - 24px); }
.sf.sf-input[data-role='mc.cf.title'], .sf.sf-input[data-role='mc.cf.title'].focused,
.sf.sf-editor[data-role='mc.cf.desc'], .sf.sf-editor[data-role='mc.cf.desc'].focused { background: transparent; box-shadow: none; padding-left: 0; padding-right: 0; }
.sf.sf-input[data-role='mc.cf.title'], .sf.sf-input[data-role='mc.cf.title'] * { font-family: var(--sans); font-size: 19px; line-height: 28px; font-weight: 600; letter-spacing: -0.01em; }
.sf.sf-editor[data-role='mc.cf.desc'], .sf.sf-editor[data-role='mc.cf.desc'] * { font-family: var(--sans); font-size: 14px; line-height: 22px; }
.sf.sf-editor[data-role='mc.cf.desc'] { min-height: 88px; }
.sf.sf-input[data-role='mc.cf.title'], .sf.sf-editor[data-role='mc.cf.desc'] { color: var(--mc-fg); --t2: var(--mc-fg); }
.sf-row[data-role='mc.cf.chips'] { padding-top: 6px; row-gap: 6px; }
.sf.sf-row[data-role='mc.cf.chip'] { height: 28px; padding: 0 12px 0 10px; border-radius: 999px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line); cursor: pointer;
  transition: background-color 150ms ease; max-width: 240px; }
.sf-row[data-role='mc.cf.chip']:hover { background: var(--mc-hover); }
.sf-row[data-role='mc.cf.chip'][data-mark='cursor'], .sf-row[data-role='mc.cf.more'][data-mark='cursor'] { box-shadow: inset 0 0 0 1px var(--mc-ring), 0 0 0 3px rgb(from var(--mc-ring) r g b / 22%); }
.sf-text[data-role='mc.cf.chiptext'] { font: 500 12.5px/16px var(--sans); color: var(--mc-fg); }
.sf-text[data-role='mc.cf.chipempty'] { font: 500 12.5px/16px var(--sans); color: var(--mc-muted); }
.sf-icon[data-role='mc.cf.icon'], .sf-icon[data-role='mc.cf.icon'] .ico { flex: none; width: 14px; height: 14px; color: var(--mc-faint); }
.sf-row[data-role='mc.cf.note'] { padding: 6px 10px; border-radius: 8px; background: rgb(from var(--mc-brand) r g b / 7%); }
.sf-row[data-role='mc.cf.foot'] { margin-top: 6px; padding-top: 10px; box-shadow: inset 0 1px 0 var(--mc-line-soft); }
.sf-row[data-role='mc.cf.more'] { padding: 2px 6px; border-radius: 6px; cursor: pointer; }

@media (prefers-reduced-motion: reduce) {
  .sf-row[data-role='mc.dt.addrow'], .sf-col[data-role='mc.dt.cmt'], .sf-row[data-role='mc.dt.acts'], .sf-col[data-role='mc.composer'], .sf-row[data-role='mc.dt.tools'] { transition: none; }
}
`
