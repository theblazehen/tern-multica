package app

import "github.com/theblazehen/tern-multica/internal/store"

// Test-only entry points for the external app_test package (it imports the shells and views, which import
// app, so it cannot live in package app).

// NewRegistryForTest instantiates every registered view, as Run does.
func NewRegistryForTest() *Registry { return newRegistry() }

// LookupShellForTest is lookupShell.
func LookupShellForTest(name string) (func() Shell, bool) { return lookupShell(name) }

// ApplyNavForTest applies queued navigations, as the loop does before each render.
func ApplyNavForTest(c *Ctx, r *Registry) { c.applyNav(r) }

// PlainForTest is the --plain output of Run for st and opts (shell and view), settled as Run settles it.
func PlainForTest(st *store.Store, opts Options) string {
	sh, _ := lookupShell(opts.Shell)
	reg := newRegistry()
	reg.Go(opts.View)
	ch := make(chan struct{}, 1)
	c := &Ctx{Store: st, Opts: opts, Window: "test", redraw: func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	}}
	return settlePlain(c, reg, sh(), ch, plainLimit)
}
