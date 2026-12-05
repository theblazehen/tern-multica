package detail

// Read-only run transcript: messages paged (no cancel / rerun / steer, by design).

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"

	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

const transcriptPage = 12

type transcriptModal struct {
	task  domain.Task
	agent string
	page  int  // 0-based; -1 = last page (follow)
	tools bool // expand tool input/output
}

func (p *Panel) openTranscript(c *app.Ctx, t domain.Task, agent string) {
	p.st.push(&transcriptModal{task: t, agent: agent, page: -1})
}

func pages(n int) int {
	if n == 0 {
		return 1
	}
	return (n + transcriptPage - 1) / transcriptPage
}

// pageWindow is page cur of n messages counted from the end, so the last page is always full (the
// newest transcriptPage messages) and the first page holds the remainder.
func pageWindow(n, np, cur int) (lo, hi int) {
	hi = n - (np-1-cur)*transcriptPage
	lo = max(hi-transcriptPage, 0)
	return lo, max(hi, 0)
}

func (m *transcriptModal) key(c *app.Ctx, k tern.Key) bool {
	msgs, _ := c.Store.TaskMessages(m.task.ID)
	np := pages(len(msgs))
	cur := m.page
	if cur < 0 || cur >= np {
		cur = np - 1
	}
	k = shifted(k)
	switch {
	case k.Name == "escape" || k.Name == "q":
		return true
	case k.Name == "n" || k.Name == "pagedown" || k.Name == "l" || k.Name == "right" || k.Name == "j" || k.Name == "space":
		cur++
	case k.Name == "p" || k.Name == "pageup" || k.Name == "h" || k.Name == "left" || k.Name == "k":
		cur--
	case k.Name == "g" || k.Name == "home":
		cur = 0
	case k.Name == "G" || k.Name == "end":
		m.page = -1
		return false
	case k.Name == "t":
		m.tools = !m.tools
		return false
	default:
		return false
	}
	if cur < 0 {
		cur = 0
	}
	if cur >= np-1 {
		m.page = -1
	} else {
		m.page = cur
	}
	return false
}

func (m *transcriptModal) overlay(c *app.Ctx, sz app.Size) tern.Element {
	msgs, st := c.Store.TaskMessages(m.task.ID)
	sorted := append([]domain.TaskMessage(nil), msgs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Seq < sorted[j].Seq })
	np := pages(len(sorted))
	cur := m.page
	if cur < 0 || cur >= np {
		cur = np - 1
	}
	lo, hi := pageWindow(len(sorted), np, cur)
	var body []tern.Element
	meta := []ui.Span{kit.Sp(kit.Humanize(m.task.Status), kit.ToneStyle(runTone(m.task.Status)))}
	if !m.task.StartedAt.IsZero() {
		meta = append(meta, kit.Muted(" · started "+m.task.StartedAt.Format("2006-01-02 15:04")))
	}
	if !m.task.StartedAt.IsZero() && !m.task.CompletedAt.IsZero() {
		meta = append(meta, kit.Muted(" · took "+kit.Span(m.task.CompletedAt.Sub(m.task.StartedAt.Time))))
	}
	if cost, ok := runCost(&m.task); ok {
		meta = append(meta, kit.Muted(fmt.Sprintf(" · $%.2f", cost)))
	}
	if n := runTokens(&m.task); n > 0 {
		meta = append(meta, kit.Muted(" · "+humanCount(n)+" tokens"))
	}
	body = append(body, ui.Text{Common: ui.Common{Key: "meta"}, Spans: meta, Wrap: ui.WrapWord})
	if m.task.Error != nil && *m.task.Error != "" {
		body = append(body, ui.Text{Common: ui.Common{Key: "err", Tone: ui.ToneError}, Spans: []ui.Span{kit.Sp(*m.task.Error, "error")}, Wrap: ui.WrapWord})
	}
	switch {
	case !st.Loaded && st.Err != nil:
		body = append(body, kit.Failed("transcript", st.Err))
	case !st.Loaded:
		body = append(body, kit.Loading("transcript"))
	case len(sorted) == 0:
		body = append(body, kit.Empty("No messages", "This run recorded no transcript (or it is not readable with this token)."))
	default:
		var rows []tern.Element
		for _, msg := range sorted[lo:hi] {
			rows = append(rows, m.message(msg))
		}
		h := sz.Rows - 10
		if h < 12 {
			h = 12
		}
		body = append(body, ui.Scroll{Common: ui.Common{Key: "msgs", Max: &ui.Bounds{H: ui.Lines(float64(h))}}, Gap: ui.GapSM, Children: rows})
	}
	pager := fmt.Sprintf("page %d/%d · messages %d–%d of %d", cur+1, np, min(lo+1, len(sorted)), hi, len(sorted))
	if m.task.Active() {
		pager += " · live"
	}
	return ui.Overlay{Common: ui.Common{Key: "transcript"}, Modal: true, Side: ui.SideRight, Size: ui.SizeLG,
		Head: ui.T("Run · " + m.agent), Meta: ui.T(pager), Children: body}
}

func (m *transcriptModal) message(msg domain.TaskMessage) tern.Element {
	key := "m" + strconv.Itoa(msg.Seq)
	label := func(s, style string) ui.Span { return kit.Sp(s, style) }
	switch msg.Type {
	case "text":
		return ui.Col{Common: ui.Common{Key: key}, Children: []tern.Element{ui.Md{Common: ui.Common{Key: "md"}, Text: msg.Content}}}
	case "thinking":
		return ui.Text{Common: ui.Common{Key: key}, Spans: []ui.Span{label("thinking  ", "muted strong"), kit.Sp(kit.Trunc(msg.Content, 400), "muted em")}, Wrap: ui.WrapWord}
	case "tool_use":
		sp := []ui.Span{label("tool  ", "accent strong"), kit.Mono(msg.Tool)}
		if msg.DetailsHidden {
			sp = append(sp, kit.Muted("  (details hidden)"))
			return ui.Text{Common: ui.Common{Key: key}, Spans: sp}
		}
		if len(msg.Input) == 0 {
			return ui.Text{Common: ui.Common{Key: key}, Spans: sp}
		}
		in, _ := json.Marshal(msg.Input)
		if !m.tools {
			sp = append(sp, kit.Muted("  "+kit.Trunc(string(in), 120)))
			return ui.Text{Common: ui.Common{Key: key}, Spans: sp, Wrap: ui.WrapWord}
		}
		pretty, _ := json.MarshalIndent(msg.Input, "", "  ")
		return ui.Col{Common: ui.Common{Key: key}, Children: []tern.Element{ui.Text{Common: ui.Common{Key: "h"}, Spans: sp},
			ui.Code{Common: ui.Common{Key: "in"}, Text: string(pretty), Lang: "json"}}}
	case "tool_result":
		out := msg.Output
		if out == "" {
			out = msg.Content
		}
		sp := []ui.Span{label("result  ", "muted strong")}
		if msg.Tool != "" {
			sp = append(sp, kit.Mono(msg.Tool+"  "))
		}
		if msg.OutputTruncated != nil && *msg.OutputTruncated {
			sp = append(sp, kit.Muted("(truncated) "))
		}
		if !m.tools {
			sp = append(sp, kit.Muted(kit.Trunc(out, 160)))
			return ui.Text{Common: ui.Common{Key: key}, Spans: sp, Wrap: ui.WrapWord}
		}
		lines := strings.Split(out, "\n")
		if len(lines) > 40 {
			lines = append(lines[:40], fmt.Sprintf("… %d more lines", len(lines)-40))
		}
		return ui.Col{Common: ui.Common{Key: key}, Children: []tern.Element{ui.Text{Common: ui.Common{Key: "h"}, Spans: sp},
			ui.Code{Common: ui.Common{Key: "out"}, Text: strings.Join(lines, "\n")}}}
	case "error":
		return ui.Text{Common: ui.Common{Key: key, Tone: ui.ToneError}, Spans: []ui.Span{label("error  ", "error strong"), kit.Sp(msg.Content, "error")}, Wrap: ui.WrapWord}
	}
	return ui.Text{Common: ui.Common{Key: key}, Spans: []ui.Span{label(msg.Type+"  ", "muted"), kit.Sp(kit.Trunc(msg.Content+msg.Output, 300), "")}, Wrap: ui.WrapWord}
}

func (m *transcriptModal) hints() []app.Hint {
	what := "expand tools"
	if m.tools {
		what = "fold tools"
	}
	return []app.Hint{{Keys: "n/p", What: "page"}, {Keys: "g/G", What: "first/last"}, {Keys: "t", What: what}, {Keys: "esc", What: "close"}}
}
