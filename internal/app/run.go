package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"
	"github.com/stencil-hq/tern-sdk/go/tern/ui"
	"golang.org/x/term"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/store"
)

// Run connects to Tern (or prints plain text outside it), opens one screen surface in the sans face and runs
// the loop until quit. It owns the redraw plumbing so shells and views stay pure render functions.
func Run(ctx context.Context, st *store.Store, opts Options) error {
	shellFactory, ok := lookupShell(opts.Shell)
	if !ok {
		return fmt.Errorf("unknown shell %q (have %v)", opts.Shell, ShellNames())
	}
	sh := shellFactory()
	reg := newRegistry()
	if len(reg.order) == 0 {
		return errors.New("no views registered")
	}
	if opts.View != "" && !reg.Go(opts.View) {
		return fmt.Errorf("unknown view %q", opts.View)
	}

	c := &Ctx{Store: st, Opts: opts, Window: windowKey(opts)}
	redrawCh := make(chan struct{}, 1)
	c.redraw = func() {
		select {
		case redrawCh <- struct{}{}:
		default:
		}
	}
	if opts.Pin != "" {
		if err := c.Store.Pins().Pin(c.Window, opts.Pin); err != nil {
			why := err.Error() // e.g. a deleted issue: say so instead of silently not pinning
			if ae := (*api.Error)(nil); errors.As(err, &ae) && ae.Message != "" {
				why = ae.Message
			}
			c.Errorf("Couldn’t pin %s: %s", opts.Pin, why)
		}
	}
	if opts.Issue != "" {
		c.Navigate("", opts.Issue)
	}

	s, err := tern.Connect(ctx, tern.Options{App: "tern-multica"})
	if opts.Plain || errors.Is(err, tern.ErrUnsupported) {
		if err == nil {
			_ = s.Close()
		}
		_, _ = fmt.Fprint(os.Stdout, settlePlain(c, reg, sh, redrawCh, plainLimit))
		return nil
	}
	if err != nil {
		return err
	}
	defer s.Close()
	sf, err := s.Open(tern.SurfaceOptions{Mode: tern.Screen, Title: "Multica", Font: tern.FontSans, Closable: true})
	if err != nil {
		return err
	}
	for _, sh := range Stylesheets() {
		if err := sf.Stylesheet(sh[0], sh[1]); err != nil {
			fmt.Fprintln(os.Stderr, "style", sh[0]+":", err)
		}
	}
	c.suspend = func(fn func() error) error {
		if err := sf.Suspend(); err != nil {
			return err
		}
		defer func() { _ = sf.Resume() }()
		return fn()
	}
	var mu sync.Mutex
	size := func() Size {
		cols := s.Caps().Cols
		if cols <= 0 {
			cols = 100
		}
		rows := 50
		if _, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && h > 0 {
			rows = h
		}
		if opts.Debug {
			c.Toast(fmt.Sprintf("debug: cols=%d cell=%v rows=%d density=%v", cols, s.Caps().Cell, rows, DensityFor(cols)), "")
		}
		return Size{Cols: cols, Rows: rows, Density: DensityFor(cols)}
	}
	// guard keeps a bug in one view from killing the app: a panic in a key handler, a pointer handler or a
	// render is logged with its stack to stderr (once per distinct panic) and, except for renders (a toast
	// would redraw, panic again and loop; the render shows a card instead), toasted. The loop keeps running.
	var pmu sync.Mutex
	lastPanic := ""
	guard := func(where string, toast bool, fn func()) (panicked bool) {
		defer func() {
			if p := recover(); p != nil {
				panicked = true
				pmu.Lock()
				fresh := fmt.Sprint(where, p) != lastPanic
				lastPanic = fmt.Sprint(where, p)
				pmu.Unlock()
				if fresh {
					fmt.Fprintf(os.Stderr, "panic in %s: %v\n%s", where, p, debug.Stack())
				}
				if toast {
					c.Errorf("Something broke (%s): %v. The app keeps running; details are on stderr.", where, p)
				}
			}
		}()
		fn()
		return false
	}
	render := func() {
		mu.Lock()
		defer mu.Unlock()
		var view tern.View
		if guard("drawing "+reg.Active, false, func() { c.applyNav(reg); view = sh.Render(c, reg, size()) }) {
			view = tern.Main(ui.Card{Common: ui.Common{Key: "panic", Tone: ui.ToneError}, Head: ui.T("This view hit a bug and can’t be drawn"),
				Children: ui.Nodes(ui.Text{Wrap: ui.WrapWord, Text: "Switch to another view (Tab, [ or ], or the view keys) or press q to quit. The details are on stderr; please report them."})})
		}
		if err := sf.Render(view); err != nil && !errors.Is(err, tern.ErrClosed) { // closed: a redraw racing quit
			// A bad tree (duplicate keys, unknown kind) must be visible, not a silently blank pane.
			fmt.Fprintln(os.Stderr, "render:", err)
			_ = sf.Render(tern.Main(ui.Card{Common: ui.Common{Tone: ui.ToneError}, Head: ui.T("Render error"), Children: ui.Nodes(ui.Text{Text: err.Error()})}))
		}
	}
	render()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	watchResize(c.Redraw, runCtx.Done())
	go func() { // coalesced redraws from store changes, handlers and toasts
		changes := st.Subscribe()
		tick := time.NewTicker(30 * time.Second) // keep relative times ("5m ago") honest
		defer tick.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-changes:
			case <-redrawCh:
			case <-tick.C:
			}
			time.Sleep(25 * time.Millisecond)
			for drained := false; !drained; { // one render for everything that arrived meanwhile
				select {
				case <-changes:
				case <-redrawCh:
				default:
					drained = true
				}
			}
			render()
		}
	}()

	for {
		var in tern.Input
		var err error
		if guard("a pointer action", true, func() { in, err = s.Next(runCtx) }) { // node handlers run inside Next
			render()
			continue
		}
		if err != nil {
			return err
		}
		quit := false
		guard("a key", true, func() {
			switch ev := in.(type) {
			case tern.Key:
				quit = !route(c, reg, sh, ev)
			}
		})
		if quit {
			return nil
		}
		switch in.(type) {
		case tern.Key, *tern.Resize:
			render()
		}
	}
}

// Plain output waits for the data: views load lazily, so the first frame is mostly loading states.
const (
	plainPoll  = 50 * time.Millisecond
	plainQuiet = 4               // consecutive equal, quiet polls (~200 ms) that count as settled
	plainLimit = 3 * time.Second // print whatever is there by then (slow or failing servers)
)

// settlePlain renders the shell as plain text (100 columns, companion density) until the frame stops
// changing: the same text on plainQuiet consecutive polls with no fetch in flight and no redraw requested
// (views ask for one when their own loads land). It gives up after limit and returns the last frame.
func settlePlain(c *Ctx, reg *Registry, sh Shell, redraw <-chan struct{}, limit time.Duration) string {
	sz := Size{Cols: 100, Rows: 40, Density: Normal}
	frame := func() string {
		c.applyNav(reg)
		return tern.Plain(sh.Render(c, reg, sz), sz.Cols)
	}
	deadline := time.Now().Add(limit)
	cur, quiet := frame(), 0
	for quiet < plainQuiet && time.Now().Before(deadline) {
		time.Sleep(plainPoll)
		woke := false
		select {
		case <-redraw:
			woke = true
		default:
		}
		next := frame()
		if next == cur && !woke && !c.Store.Pending() {
			quiet++
		} else {
			quiet = 0
		}
		cur = next
	}
	return cur
}

// route sends a key to the right place; false means quit.
func route(c *Ctx, reg *Registry, sh Shell, k tern.Key) bool {
	v := reg.Current()
	if v != nil && v.Capturing() {
		if k.Ctrl && (k.Name == "c" || k.Name == "d") {
			return false
		}
		v.Key(c, k)
		return true
	}
	if sh.Key(c, reg, k) {
		return true
	}
	if v != nil && v.Key(c, k) {
		return true
	}
	if k.Name == "q" || (k.Ctrl && (k.Name == "c" || k.Name == "d")) {
		return false
	}
	return true
}

func lookupShell(name string) (func() Shell, bool) {
	regMu.Lock()
	defer regMu.Unlock()
	if name == "" {
		name = "sidebar"
	}
	f, ok := shells[name]
	return f, ok
}

// windowKey identifies this Tern window/pane for pin storage: explicit option, then `tern whoami --json`
// (the identity chain of the pane we run in), else "default".
func windowKey(o Options) string {
	if o.Window != "" {
		return o.Window
	}
	out, err := exec.Command("tern", "whoami", "--json").Output()
	if err != nil {
		return "default"
	}
	var who struct {
		Session string `json:"session"`
		Pane    string `json:"pane"`
		Tab     string `json:"tab"`
		Window  string `json:"window"`
	}
	if json.Unmarshal(out, &who) != nil {
		return "default"
	}
	key := who.Session + "/" + who.Pane
	if key == "/" {
		return "default"
	}
	return key
}

// Stylesheets are the registered sheets (RegisterStyle) as (name, css) pairs in install order (sorted by
// name, a deterministic cascade). Run installs them; so does the sign-in page, which runs before it.
func Stylesheets() [][2]string {
	regMu.Lock()
	defer regMu.Unlock()
	names := make([]string, 0, len(styles))
	for n := range styles {
		names = append(names, n)
	}
	sort.Strings(names)
	sheets := make([][2]string, 0, len(names))
	for _, n := range names {
		sheets = append(sheets, [2]string{n, styles[n]})
	}
	return sheets
}
