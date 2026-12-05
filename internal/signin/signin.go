// Package signin is the in-pane sign-in page tern-multica shows when it starts without usable credentials:
// "Sign in with browser" (the same browser flow as `tern-multica login`, internal/auth), "Paste a token",
// and the workspace choice. On success it saves the login and returns what the app should run with, so the
// process continues straight into the app in the same pane.
package signin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/stencil-hq/tern-sdk/go/tern"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/auth"
	"github.com/theblazehen/tern-multica/internal/domain"
	"github.com/theblazehen/tern-multica/internal/kit"
)

// ErrNoTern means the page cannot be shown: not a Tern pane (or no TSP). Callers print SignInText instead.
var ErrNoTern = errors.New("not running inside Tern")

// ErrClosed means the person closed the page without signing in.
var ErrClosed = errors.New("sign-in closed")

// Options configure the page.
type Options struct {
	// Reason is why the app could not start (api.ErrNoToken, api.ErrNoWorkspace, a 401, …), shown on the page.
	Reason error
	// Flags are the command's settings (server and app URL, workspace); the page discovers the rest.
	Flags api.ConfigFlags
	// CallbackHost is --callback-host for the browser flow.
	CallbackHost string
	// Store is where the login is saved (default auth.NewStore()).
	Store auth.Store
	// Open opens the sign-in URL (default auth.OpenBrowser).
	Open auth.Opener
	// HTTPClient talks to the API (default: 30 s timeout).
	HTTPClient *http.Client
	// Getenv reads the environment for the SSH hint (default os.Getenv).
	Getenv func(string) string
}

// Result is what the app runs with after signing in. Token is empty when only a workspace was chosen for
// a token found elsewhere (environment, flag, CLI config): keep that one.
type Result struct {
	ServerURL   string
	Token       string
	WorkspaceID string
	Workspace   string // name, for display
	User        string // name, for display
}

// Apply makes the result win for this process (as flags), so the app starts with exactly what was signed
// in to even when an environment variable would win on the next start.
func (r Result) Apply(f api.ConfigFlags) api.ConfigFlags {
	f.ServerURL = r.ServerURL
	if r.Token != "" {
		f.Token = r.Token
	}
	f.WorkspaceID, f.WorkspaceSlug = r.WorkspaceID, ""
	return f
}

// Run shows the sign-in page in this Tern pane until the person signs in (Result), closes it (ErrClosed),
// or ctx ends. Outside Tern it returns ErrNoTern at once.
func Run(ctx context.Context, o Options) (Result, error) {
	s, err := tern.Connect(ctx, tern.Options{App: "tern-multica"})
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrNoTern, err)
	}
	defer s.Close()
	sf, err := s.Open(tern.SurfaceOptions{Mode: tern.Screen, Title: "Multica: sign in", Font: tern.FontSans, Closable: true})
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrNoTern, err)
	}
	for _, sh := range app.Stylesheets() {
		if err := sf.Stylesheet(sh[0], sh[1]); err != nil {
			fmt.Fprintln(os.Stderr, "style", sh[0]+":", err)
		}
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	m := newModel(runCtx, o)
	redraw := make(chan struct{}, 1)
	m.redraw = func() {
		select {
		case redraw <- struct{}{}:
		default:
		}
	}
	m.finish = stop
	m.begin()
	defer m.cancelFlow()
	var rmu sync.Mutex
	render := func() {
		rmu.Lock()
		defer rmu.Unlock()
		if err := sf.Render(m.view()); err != nil && !errors.Is(err, tern.ErrClosed) {
			fmt.Fprintln(os.Stderr, "render:", err)
		}
	}
	render()
	go func() {
		tick := time.NewTicker(time.Second) // the countdown while waiting for the browser
		defer tick.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-redraw:
			case <-tick.C:
				if !m.ticking() {
					continue
				}
			}
			render()
		}
	}()
	for {
		in, err := s.Next(runCtx)
		if err != nil {
			if r, ok := m.outcome(); ok {
				render() // the "signed in" frame, until the app replaces the surface
				return r, nil
			}
			if ctx.Err() == nil && runCtx.Err() != nil {
				return Result{}, ErrClosed
			}
			return Result{}, err
		}
		switch ev := in.(type) {
		case tern.Key:
			if !m.key(ev) {
				return Result{}, ErrClosed
			}
			render()
		case *tern.Resize:
			render()
		}
	}
}

type step int

const (
	stepChoose      step = iota // Sign in with browser / Paste a token
	stepAppURL                  // ask for the web app URL (self-hosted, unknown)
	stepWaiting                 // the browser flow is running
	stepToken                   // paste a token
	stepBusy                    // checking, listing workspaces
	stepWorkspace               // choose one of several workspaces
	stepNoWorkspace             // the account has none
	stepDone                    // saved; the app takes over
)

// model is the page's state. Background work (the browser flow, token checks, workspace lists) runs in
// goroutines that update it under mu and ask for a redraw.
type model struct {
	ctx context.Context
	o   Options
	cfg api.Config // discovered settings (server, app URL, maybe a token without a workspace)

	redraw func()
	finish func()

	mu         sync.Mutex
	step       step
	cursor     int
	appURL     *kit.Line
	token      *kit.Line
	err        string // the last failure, shown on the current step
	busy       string
	flow       *auth.Flow
	stopFlow   context.CancelFunc
	openErr    error
	ssh        bool
	cred       auth.Credential // the token in use: a new one (fresh) or one found elsewhere, for the workspace list
	fresh      bool            // cred was just signed in here, so it is saved
	workspaces []domain.Workspace
	result     *Result

	// seams for tests
	start      func(context.Context, auth.Options) (*auth.Flow, error)
	verify     func(ctx context.Context, server, token string) (auth.User, error)
	listSpaces func(ctx context.Context, server, token string) ([]domain.Workspace, error)
}

func newModel(ctx context.Context, o Options) *model {
	if o.Store.Path == "" {
		o.Store = auth.NewStore()
	}
	if o.Open == nil {
		o.Open = auth.OpenBrowser
	}
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{Timeout: 30 * time.Second}
	}
	if o.Getenv == nil {
		o.Getenv = os.Getenv
	}
	cfg, _ := api.DiscoverConfig(o.Flags) // missing token/workspace is why we are here; server and app URL are known
	m := &model{ctx: ctx, o: o, cfg: cfg, redraw: func() {}, finish: func() {}, ssh: auth.InSSH(o.Getenv),
		appURL: kit.NewLine(cfg.ServerURL, false), token: kit.NewLine("", false), start: auth.Start}
	m.verify = func(ctx context.Context, server, token string) (auth.User, error) {
		return auth.Verify(ctx, o.HTTPClient, server, token)
	}
	m.listSpaces = func(ctx context.Context, server, token string) ([]domain.Workspace, error) {
		cl, err := api.New(api.Config{ServerURL: server, Token: token}, api.WithHTTPClient(o.HTTPClient), api.WithRetries(0, 0))
		if err != nil {
			return nil, err
		}
		return cl.Workspaces(ctx)
	}
	if errors.Is(o.Reason, api.ErrNoWorkspace) && cfg.Token != "" {
		// Signed in already (by whatever source), only the workspace is missing: go straight to the choice.
		m.cred = auth.Credential{ServerURL: cfg.ServerURL, AppURL: cfg.AppURL, Token: cfg.Token}
		m.step, m.busy = stepBusy, "Loading your workspaces…"
	}
	return m
}

// begin starts the background work the first step needs; call it once redraw and finish are set.
func (m *model) begin() {
	if m.step == stepBusy {
		go m.loadWorkspaces(false)
	}
}

func (m *model) ticking() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.step == stepWaiting
}

func (m *model) outcome() (Result, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.result == nil {
		return Result{}, false
	}
	return *m.result, true
}

// key handles one key press; false closes the page.
func (m *model) key(k tern.Key) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	esc := k.Name == "escape" || k.Name == "esc"
	if k.Ctrl && (k.Name == "c" || k.Name == "d") {
		return false
	}
	switch m.step {
	case stepChoose:
		switch {
		case k.Name == "q" || esc:
			return false
		case k.Name == "j" || k.Name == "down" || (k.Name == "tab" && !k.Shift):
			m.cursor = (m.cursor + 1) % 2
		case k.Name == "k" || k.Name == "up" || (k.Name == "tab" && k.Shift):
			m.cursor = (m.cursor + 1) % 2
		case k.Name == "enter":
			m.choose(m.cursor)
		case k.Name == "b":
			m.choose(0)
		case k.Name == "t":
			m.choose(1)
		}
	case stepAppURL:
		switch m.appURL.Key(k) {
		case kit.Submitted:
			m.submitAppURL()
		case kit.Cancelled:
			m.back()
		}
	case stepWaiting:
		switch {
		case esc || k.Name == "q":
			m.back()
		case k.Name == "o":
			m.openURL()
		}
	case stepToken:
		switch m.token.Key(k) {
		case kit.Submitted:
			m.submitToken()
		case kit.Cancelled:
			m.back()
		}
	case stepBusy:
		if esc || k.Name == "q" {
			return false
		}
	case stepWorkspace:
		switch {
		case k.Name == "q" || esc:
			return false
		case k.Name == "j" || k.Name == "down":
			m.cursor = kit.Move(m.cursor, len(m.workspaces), 1)
		case k.Name == "k" || k.Name == "up":
			m.cursor = kit.Move(m.cursor, len(m.workspaces), -1)
		case k.Name == "home" || k.Name == "g":
			m.cursor = 0
		case k.Name == "end" || (k.Name == "G") || (k.Name == "g" && k.Shift):
			m.cursor = len(m.workspaces) - 1
		case k.Name == "enter":
			m.pick(m.cursor)
		}
	case stepNoWorkspace:
		switch {
		case k.Name == "q" || esc:
			return false
		case k.Name == "r":
			m.step, m.busy, m.err = stepBusy, "Checking your workspaces…", ""
			go m.loadWorkspaces(true)
		}
	case stepDone:
	}
	return true
}

// choose runs a sign-in option: 0 the browser, 1 paste a token. Called with mu held.
func (m *model) choose(i int) {
	m.cursor, m.err = i, ""
	if i == 1 {
		m.step = stepToken
		return
	}
	if m.cfg.AppURL == "" {
		m.step = stepAppURL
		return
	}
	m.startFlow()
}

func (m *model) back() {
	m.cancelFlowLocked()
	m.step = stepChoose
}

func (m *model) submitAppURL() {
	v := strings.TrimRight(strings.TrimSpace(m.appURL.String()), "/")
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		m.err = "Enter the web address you open Multica at, starting with https:// (or http://)."
		return
	}
	m.cfg.AppURL, m.err = v, ""
	m.startFlow()
}

// startFlow starts the browser sign-in and opens the browser. Called with mu held.
func (m *model) startFlow() {
	m.cancelFlowLocked()
	fctx, cancel := context.WithCancel(m.ctx)
	f, err := m.start(fctx, auth.Options{ServerURL: m.cfg.ServerURL, AppURL: m.cfg.AppURL, CallbackHost: m.o.CallbackHost, HTTPClient: m.o.HTTPClient})
	if err != nil {
		cancel()
		m.step, m.err = stepChoose, "Couldn’t start the browser sign-in: "+err.Error()
		return
	}
	m.flow, m.stopFlow, m.step, m.openErr = f, cancel, stepWaiting, nil
	m.openURL()
	go func() {
		cred, err := f.Wait(fctx)
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.flow != f { // cancelled or restarted meanwhile
			return
		}
		m.flow, m.stopFlow = nil, nil
		cancel()
		switch {
		case err == nil:
			m.cred, m.fresh, m.step, m.busy = cred, true, stepBusy, "Signed in as "+cred.User.Display()+". Loading your workspaces…"
			go m.loadWorkspaces(false)
		case errors.Is(err, auth.ErrTimeout):
			m.step, m.err = stepChoose, "The browser sign-in timed out after 5 minutes. Try again, or paste a token."
		case errors.Is(err, context.Canceled), errors.Is(err, auth.ErrCancelled):
			m.step = stepChoose
		default:
			m.step, m.err = stepChoose, err.Error()
		}
		m.redraw()
	}()
}

// openURL asks the browser to open the sign-in page. Called with mu held.
func (m *model) openURL() {
	if m.flow == nil {
		return
	}
	m.openErr = m.o.Open(m.flow.LoginURL())
}

func (m *model) cancelFlow() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancelFlowLocked()
}

func (m *model) cancelFlowLocked() {
	if m.flow != nil {
		m.flow.Close()
		m.stopFlow()
		m.flow, m.stopFlow = nil, nil
	}
}

func (m *model) submitToken() {
	tok := strings.TrimSpace(m.token.String())
	if err := auth.ValidateTokenPrefix(tok); err != nil {
		m.err = "That doesn’t look like a personal access token: it starts with mul_."
		return
	}
	m.step, m.busy, m.err = stepBusy, "Checking the token…", ""
	server, appURL := m.cfg.ServerURL, m.cfg.AppURL
	go func() {
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		u, err := m.verify(ctx, server, tok)
		m.mu.Lock()
		if err != nil {
			m.step = stepToken
			if auth.IsUnauthorized(err) {
				m.err = "Multica didn’t accept that token: it may be expired or revoked. Create a new one in Settings → API tokens."
			} else {
				m.err = "Couldn’t check the token: " + err.Error()
			}
			m.mu.Unlock()
			m.redraw()
			return
		}
		m.cred, m.fresh = auth.Credential{ServerURL: server, AppURL: appURL, Token: tok, User: u}, true
		m.token.Clear()
		m.busy = "Signed in as " + u.Display() + ". Loading your workspaces…"
		m.mu.Unlock()
		m.redraw()
		m.loadWorkspaces(false)
	}()
}

// loadWorkspaces lists the signed-in account's workspaces (GET /api/workspaces) and applies the rules: a
// workspace asked for by flag, else exactly one is taken, several are a choice, none is explained.
func (m *model) loadWorkspaces(recheck bool) {
	m.mu.Lock()
	cred := m.cred
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
	defer cancel()
	list, err := m.listSpaces(ctx, cred.ServerURL, cred.Token)
	m.mu.Lock()
	defer m.redraw()
	defer m.mu.Unlock()
	if err != nil {
		m.step, m.err = stepChoose, "Couldn’t list your workspaces: "+kit.Explain(err).Title+" ("+err.Error()+")"
		if recheck {
			m.step = stepNoWorkspace
		}
		return
	}
	ws, ask, err := auth.ChooseWorkspace(list, m.o.Flags.WorkspaceID, m.o.Flags.WorkspaceSlug)
	switch {
	case errors.Is(err, auth.ErrNoWorkspaces):
		m.saveLocked(nil) // keep the sign-in; the workspace comes later
		m.step = stepNoWorkspace
	case err != nil:
		m.workspaces, m.cursor, m.step, m.err = list, 0, stepWorkspace, err.Error()
	case ask:
		m.workspaces, m.cursor, m.step = list, 0, stepWorkspace
	default:
		m.saveLocked(&ws)
	}
}

// pick saves workspace i. Called with mu held.
func (m *model) pick(i int) {
	if i < 0 || i >= len(m.workspaces) {
		return
	}
	ws := m.workspaces[i]
	m.saveLocked(&ws)
}

// saveLocked writes the login (with ws, when chosen) and, with a workspace, finishes the page.
func (m *model) saveLocked(ws *domain.Workspace) {
	var lg auth.Login
	if m.fresh {
		lg = auth.NewLogin(m.cred, ws)
	} else {
		// Only the workspace is new (the token came from the environment, a flag or the CLI config): keep what
		// the saved login already has for this server, and never copy a token from elsewhere into our file.
		if ws == nil {
			return
		}
		lg = auth.Login{ServerURL: m.cred.ServerURL, AppURL: m.cred.AppURL}
		if old, err := m.o.Store.Load(); err == nil && auth.SameServer(old.ServerURL, lg.ServerURL) {
			lg = old
		}
		lg.WorkspaceID, lg.WorkspaceSlug, lg.WorkspaceName = ws.ID, ws.Slug, ws.Name
		lg.SavedAt = time.Time{}
	}
	if err := m.o.Store.Save(lg); err != nil {
		m.step, m.err = stepChoose, "Couldn’t save the sign-in: "+err.Error()
		return
	}
	if ws == nil {
		return
	}
	r := Result{ServerURL: m.cred.ServerURL, WorkspaceID: ws.ID, Workspace: ws.Name, User: m.cred.User.Name}
	if m.fresh {
		r.Token = m.cred.Token
	}
	m.result, m.step = &r, stepDone
	m.finish()
}
