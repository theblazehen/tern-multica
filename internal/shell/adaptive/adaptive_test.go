package adaptive

import (
	"slices"
	"testing"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/app"
)

func TestModeFor(t *testing.T) {
	for _, tc := range []struct {
		cols   int
		forced string
		want   Mode
	}{
		{54, "", ModeCompact}, // 430 px beside the agent
		{69, "auto", ModeCompact},
		{70, "auto", ModeNormal},
		{108, "auto", ModeNormal}, // an 865 px window
		{129, "auto", ModeNormal},
		{130, "auto", ModeWide},
		{160, "auto", ModeWide}, // 1280x800 tablet
		{320, "", ModeWide},     // a monitor
		{320, "compact", ModeCompact},
		{54, "management", ModeWide},
		{320, "companion", ModeNormal},
		{108, "bogus", ModeNormal}, // unknown values follow the width
	} {
		if got := ModeFor(tc.cols, tc.forced); got != tc.want {
			t.Errorf("ModeFor(%d,%q) = %v want %v", tc.cols, tc.forced, got, tc.want)
		}
	}
}

func TestOrderHomeFirst(t *testing.T) {
	got := orderIDs([]string{"window", "list", "board", "home", "agents"})
	if !slices.Equal(got, []string{"home", "window", "list", "board", "agents"}) {
		t.Errorf("order = %v", got)
	}
	// No home view: the registry order stands.
	if got := orderIDs([]string{"window", "list"}); !slices.Equal(got, []string{"window", "list"}) {
		t.Errorf("order without home = %v", got)
	}
}

// probe is a renderer that records what it was asked to do.
type probe struct {
	renders int
	keys    []string
	cols    int
}

func (p *probe) Render(_ *app.Ctx, _ *app.Registry, sz app.Size) tern.View {
	p.renders++
	p.cols = sz.Cols
	return tern.View{}
}

func (p *probe) Key(_ *app.Ctx, _ *app.Registry, k tern.Key) bool {
	p.keys = append(p.keys, k.Name)
	return true
}

func TestRoutingFollowsWidth(t *testing.T) {
	cmp, nrm, wide := &probe{}, &probe{}, &probe{}
	s := &shell{modes: [3]renderer{cmp, nrm, wide}, booted: true}
	c := &app.Ctx{Opts: app.Options{Mode: "auto"}}
	r := &app.Registry{}
	render := func(cols int) { s.Render(c, r, app.Size{Cols: cols, Density: app.DensityFor(cols)}) }

	render(160)
	s.Key(c, r, tern.Key{Name: "j"})
	render(108) // the window shrank: the companion layout takes over, with its own state
	s.Key(c, r, tern.Key{Name: "k"})
	render(54)
	s.Key(c, r, tern.Key{Name: "]"})
	render(160) // and back: the management renderer is the same object, its state intact
	s.Key(c, r, tern.Key{Name: "tab"})

	if wide.renders != 2 || nrm.renders != 1 || cmp.renders != 1 {
		t.Errorf("renders wide %d normal %d compact %d", wide.renders, nrm.renders, cmp.renders)
	}
	if !slices.Equal(wide.keys, []string{"j", "tab"}) || !slices.Equal(nrm.keys, []string{"k"}) || !slices.Equal(cmp.keys, []string{"]"}) {
		t.Errorf("keys went to the wrong mode: wide %v normal %v compact %v", wide.keys, nrm.keys, cmp.keys)
	}
	if wide.cols != 160 {
		t.Errorf("the mode gets the whole pane, got %d cols", wide.cols)
	}

	c.Opts.Mode = "management" // forced: a narrow pane still gets the three panes
	render(54)
	if wide.renders != 3 || wide.cols != 54 {
		t.Errorf("forced management not honoured: %d renders, %d cols", wide.renders, wide.cols)
	}
}
