package chat

import "github.com/theblazehen/tern-multica/internal/app"

func init() { app.RegisterStyle("50-chat", chatCSS) }

// Roles (data-role) of the chat page; the selected session row carries kit.MarkSel.
const (
	roleRow       = "mc.chat.row"       // a session in the list (chat-session-list)
	roleRowTitle  = "mc.chat.title"     // its title, read
	roleRowUnread = "mc.chat.title.new" // its title, unread
	roleCaption   = "mc.chat.caption"   // its preview line, ages
	roleList      = "mc.chat.list"      // the session column beside the thread (Wide)
	roleThreadHd  = "mc.chat.thead"     // the thread's head row
	roleMsg       = "mc.chat.msg"       // ui.Message
	roleComposer  = "mc.chat.composer"  // the composer card: editor + bar
	roleChip      = "mc.chat.chip"      // agent / project chips in the composer bar
	roleSend      = "mc.chat.send"      // the round send button
	roleHint      = "mc.chat.hint"      // the steer / queue hint over the composer
	roleNew       = "mc.chat.new"       // the new-chat welcome block
)

// chatCSS follows chat-message-list.tsx and chat-input.tsx: user turns in a muted bubble (radius 16,
// p 8x14, max 80%) at the right; agent turns flat prose beside a small avatar with "Replied in 23s" and a
// copy action under them; the composer a radius-12 card holding the editor in the sans face, the agent
// and project chips and a round send button; session rows like the web's list (avatar, title + time,
// agent · preview).
const chatCSS = `
.sf-row[data-role='mc.chat.row'] { padding: 8px 8px; gap: 10px; border-radius: 8px; transition: background-color 150ms ease; }
.sf-row[data-role='mc.chat.row']:hover { background: rgb(from var(--mc-hover) r g b / 70%); }
.sf-row[data-role='mc.chat.row'][data-mark='sel'] { background: var(--mc-sel); }
.sf-row[data-role='mc.chat.row'] > .sf-col { gap: 2px; min-width: 0; }
.sf-row[data-role='mc.chat.row'] .sf-row { gap: 6px; min-width: 0; }
.sf-text[data-role='mc.chat.title'] { font: 400 13.5px/19px var(--sans); color: var(--mc-fg); }
.sf-text[data-role='mc.chat.title.new'] { font: 600 13.5px/19px var(--sans); color: var(--mc-fg); }
/* the semibold unread title overruns Tern's cell estimate in the proportional face: end it in an ellipsis */
.sf-text:is([data-role='mc.chat.title'], [data-role='mc.chat.title.new']).nowrap { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.sf-text[data-role='mc.chat.caption'] { font: 400 12px/16px var(--sans); color: var(--mc-muted); font-variant-numeric: tabular-nums; }
.sf-row[data-role='mc.chat.row'] .sf-icon { width: 12px; height: 12px; color: var(--mc-faint); }
.sf-row[data-role='mc.chat.row'] .sf-icon .ico { width: 12px; height: 12px; }
.mc-unread { display: inline-block; flex: none; width: 6px; height: 6px; border-radius: 50%; background: var(--mc-brand); }
.sf-col[data-role='mc.chat.list'] { padding-right: 12px; box-shadow: inset -1px 0 0 var(--mc-line); }
.sf-row[data-role='mc.chat.thead'] { min-height: 36px; gap: 8px; padding-bottom: 6px; box-shadow: inset 0 -1px 0 var(--mc-line-soft); }

.sf-message[data-role='mc.chat.msg'][data-side='end'] .sf-msg-body { padding: 8px 14px; border-radius: 16px; color: var(--mc-fg); background: var(--mc-mutedbg); max-width: 80%; }
.sf-message[data-role='mc.chat.msg'] .sf-msg-author { font-weight: 500; color: var(--mc-fg); }
.sf-message[data-role='mc.chat.msg'] .sf-msg-time, .sf-message[data-role='mc.chat.msg'] .sf-msg-status { font-family: var(--sans); font-size: 12px; color: var(--mc-muted); letter-spacing: 0; }
.sf-message[data-role='mc.chat.msg'] .sf-msg-body .sf-md { font-size: 14px; line-height: 22px; }
.sf-message[data-role='mc.chat.msg'] .sf-trace.summary .sf-trace-head { font-size: 12.5px; color: var(--mc-muted); }
.sf-message[data-role='mc.chat.msg'] .sf-trace.summary .sf-trace-title { font-weight: 500; color: var(--mc-muted); }

.sf-col[data-role='mc.chat.composer'] { padding: 8px 10px 8px; gap: 4px; border-radius: 12px; background: var(--mc-surface); box-shadow: inset 0 0 0 1px var(--mc-line), var(--mc-shadow); }
.sf-col[data-role='mc.chat.composer'] .sf-editor { box-shadow: none; background: transparent; font-family: var(--sans); font-size: 14px; line-height: 21px; padding: 2px 2px; }
.sf-col[data-role='mc.chat.composer'] .sf-editor.focused { box-shadow: none; }
.sf-col[data-role='mc.chat.composer'] .sf-ed-ph { font-family: var(--sans); color: var(--mc-faint); }
.sf.sf-button[data-role='mc.chat.chip'] { height: 24px; padding: 0 8px; border-radius: 999px; font-size: 12px; color: var(--mc-fg2); background: rgb(from var(--mc-mutedbg) r g b / 70%); box-shadow: none; }
.sf.sf-button[data-role='mc.chat.chip']:hover { background: var(--mc-hover); }
.sf.sf-button[data-role='mc.chat.send'] { width: 28px; min-width: 28px; height: 28px; padding: 0; border-radius: 50%; }
.sf-text[data-role='mc.chat.hint'] { font-size: 12px; color: var(--mc-muted); padding: 0 4px; }
.sf-col[data-role='mc.chat.new'] { padding: 32px 8px 8px; gap: 6px; align-items: center; }
.sf.sf-input[data-role='mc.chat.rename'], .sf.sf-input[data-role='mc.chat.rename'] * { font-family: var(--sans); font-size: 14px; }
@media (prefers-reduced-motion: reduce) { .sf-row[data-role='mc.chat.row'] { transition: none; } }
`
