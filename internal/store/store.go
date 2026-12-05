// Package store owns the companion's view of one Multica workspace: lazily loaded, cached
// resources with background refresh, coalesced change notifications, optimistic mutations with
// rollback, realtime (or polling) invalidation, and the issue list engine (internal/store/query).
// It has no UI imports: views read snapshots (value + State) and re-render on Subscribe().
package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/fixture"
)

// State describes a snapshot: the four view states are Loading (no data yet), Err (with or
// without stale data), empty and success (Loaded).
type State struct {
	Loaded    bool      // a value has been fetched at least once (it may be stale)
	Loading   bool      // a fetch is in flight (first load or refresh)
	Err       error     // last fetch error (nil after a successful refresh)
	UpdatedAt time.Time // when the value was last fetched
}

// Change is a coarse notification: something of Kind changed; IDs lists affected ids when known
// (nil means "anything of this kind").
type Change struct {
	Kind api.Kind
	IDs  []string
}

// Extra change kinds the store emits besides api.Kind values.
const (
	KindMode api.Kind = "mode" // realtime/polling mode or connection state changed
)

// Options configure Open.
type Options struct {
	Source       api.Source
	Config       api.ConfigFlags
	PollInterval time.Duration // polling period when realtime is unavailable (default 15s)
	StateDir     string        // per-window pin state (default $XDG_STATE_HOME/tern-multica)
	Logf         func(format string, args ...any)
}

// Store is safe for concurrent use.
type Store struct {
	c      *api.Client
	ctx    context.Context
	cancel context.CancelFunc
	now    func() time.Time
	logf   func(string, ...any)

	replay *fixture.Replay
	rt     *api.Realtime
	pins   *PinStore

	mu       sync.Mutex
	entries  map[string]*entry
	issues   issueSet
	mode     string
	modeNote string
	poll     time.Duration

	subMu sync.Mutex
	subs  []*subscriber

	// List results memoized by input signature (issue set version, catalog fingerprints, day),
	// so renders without a relevant change (cursor keys, detail loads, ticks) skip
	// filter/sort/group.
	listMu   sync.Mutex
	listMemo map[string]ListResult
}

// Open builds a store for the source: live (config discovery, REST, websocket when the token
// allows it, else polling) or fixture:<dir> (replay transport and its event bus).
func Open(ctx context.Context, o Options) (*Store, error) {
	if o.Source.Kind == api.SourceFixture {
		rp, err := fixture.Load(o.Source.Dir)
		if err != nil {
			return nil, err
		}
		meta := rp.Meta()
		cfg := api.Config{ServerURL: "http://fixture.invalid", Token: "fixture", WorkspaceID: meta.WorkspaceID}
		cl, err := api.New(cfg, api.WithTransport(rp), api.WithRetries(0, 0))
		if err != nil {
			return nil, err
		}
		s := New(ctx, cl, rp, o)
		s.replay = rp
		s.pins = NewMemoryPinStore()
		s.now = rp.Now
		s.setMode("fixture", "replaying "+o.Source.Dir)
		return s, nil
	}
	cfg, err := api.DiscoverConfig(o.Config)
	if err != nil {
		return nil, err
	}
	cl, err := api.New(cfg)
	if err != nil {
		return nil, err
	}
	if api.TokenKind(cfg.Token) == "mat" && cfg.RealtimeToken == "" {
		s := New(ctx, cl, nil, o)
		s.startPolling("agent task token (mat_) cannot open /ws")
		return s, nil
	}
	rt := api.NewRealtime(cfg)
	s := New(ctx, cl, rt, o)
	s.rt = rt
	s.setMode("", "connecting") // "realtime" only once the socket has authenticated
	go func() {
		err := rt.Run(s.ctx)
		if s.ctx.Err() == nil {
			s.startPolling(fmt.Sprintf("realtime stopped: %v", err))
		}
	}()
	return s, nil
}

// New wires a store over an existing client and event source (events may be nil: no realtime;
// call StartPolling to poll instead). Open is the usual entry point.
func New(ctx context.Context, c *api.Client, events api.EventSource, o Options) *Store {
	cctx, cancel := context.WithCancel(ctx)
	s := &Store{c: c, ctx: cctx, cancel: cancel, now: time.Now, logf: o.Logf, entries: map[string]*entry{}, poll: o.PollInterval}
	if s.poll <= 0 {
		s.poll = 15 * time.Second
	}
	if s.logf == nil {
		s.logf = func(string, ...any) {}
	}
	s.issues.init()
	if ps, err := NewPinStore(o.StateDir); err == nil {
		s.pins = ps
	}
	if events != nil {
		go s.consume(events)
	}
	return s
}

// Close stops background work.
func (s *Store) Close() { s.cancel() }

// Client exposes the REST client for calls the store does not wrap.
func (s *Store) Client() *api.Client { return s.c }

// Now is the store clock (the fixture's frozen clock in fixture mode).
func (s *Store) Now() time.Time { return s.now() }

// Fixture reports the fixture meta (Synthetic/Banner) when replaying.
func (s *Store) Fixture() (fixture.Meta, bool) {
	if s.replay == nil {
		return fixture.Meta{}, false
	}
	return s.replay.Meta(), true
}

// Pending reports whether any fetch is in flight (the issue set or any cached resource). Plain-text
// output waits for it to clear so it prints data rather than loading states.
func (s *Store) Pending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.issues.loading {
		return true
	}
	for _, e := range s.entries {
		if e.loading {
			return true
		}
	}
	return false
}

// Realtime describes how the store stays fresh: "fixture", "realtime", "realtime (reconnecting)"
// or "polling"; note explains (e.g. why realtime is unavailable). Changes emit KindMode.
func (s *Store) Realtime() (mode, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode, s.modeNote
}

func (s *Store) setMode(mode, note string) {
	s.mu.Lock()
	changed := s.mode != mode || s.modeNote != note
	s.mode, s.modeNote = mode, note
	s.mu.Unlock()
	if changed {
		s.notify(Change{Kind: KindMode})
	}
}

// ---- subscriptions ----

type subscriber struct {
	in  chan Change
	out chan Change
}

// Subscribe returns a channel of coalesced changes: while the consumer is busy, pending changes
// of the same kind merge (ids unioned; more than 64 ids or any nil collapses to "all").
func (s *Store) Subscribe() <-chan Change {
	sub := &subscriber{in: make(chan Change, 256), out: make(chan Change)}
	s.subMu.Lock()
	s.subs = append(s.subs, sub)
	s.subMu.Unlock()
	go sub.run(s.ctx)
	return sub.out
}

func (s *Store) notify(c Change) {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for _, sub := range s.subs {
		select {
		case sub.in <- c:
		default: // consumer far behind: drop ids, the merged "all" change still arrives
			select {
			case sub.in <- Change{Kind: c.Kind}:
			default:
			}
		}
	}
}

func (sub *subscriber) run(ctx context.Context) {
	defer close(sub.out)
	var pending []Change
	for {
		var out chan Change
		var next Change
		if len(pending) > 0 {
			out, next = sub.out, pending[0]
		}
		select {
		case <-ctx.Done():
			return
		case c := <-sub.in:
			pending = mergeChange(pending, c)
		case out <- next:
			pending = pending[1:]
		}
	}
}

func mergeChange(pending []Change, c Change) []Change {
	for i := range pending {
		if pending[i].Kind != c.Kind {
			continue
		}
		if pending[i].IDs == nil || c.IDs == nil {
			pending[i].IDs = nil
			return pending
		}
		for _, id := range c.IDs {
			if !contains(pending[i].IDs, id) {
				pending[i].IDs = append(pending[i].IDs, id)
			}
		}
		if len(pending[i].IDs) > 64 {
			pending[i].IDs = nil
		}
		return pending
	}
	if c.IDs != nil {
		c.IDs = append([]string(nil), c.IDs...)
	}
	return append(pending, c)
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ---- cached entries ----

type entry struct {
	kind     api.Kind
	id       string
	val      any
	fp       [32]byte
	loaded   bool
	loading  bool
	stale    bool
	err      error
	at       time.Time
	lastRead time.Time
	load     func(context.Context) (any, error)
	gen      int       // bumped by local (optimistic) writes so a slower fetch cannot clobber them
	fails    int       // consecutive failed fetches
	retryAt  time.Time // wall clock: no refetch before this after a failure (backoff)
}

func fingerprint(v any) [32]byte {
	b, _ := json.Marshal(v)
	return sha256.Sum256(b)
}

// get returns the cached value for key and starts a fetch when it is missing or stale.
func get[T any](s *Store, key string, kind api.Kind, id string, load func(context.Context) (T, error)) (T, State) {
	s.mu.Lock()
	e := s.entries[key]
	if e == nil {
		e = &entry{kind: kind, id: id}
		s.entries[key] = e
	}
	e.load = func(ctx context.Context) (any, error) { return load(ctx) }
	e.lastRead = s.now()
	if (!e.loaded || e.stale) && !e.loading && !time.Now().Before(e.retryAt) {
		s.startFetch(key, e)
	}
	v, _ := e.val.(T)
	st := State{Loaded: e.loaded, Loading: e.loading, Err: e.err, UpdatedAt: e.at}
	s.mu.Unlock()
	return v, st
}

// startFetch must be called with s.mu held.
func (s *Store) startFetch(key string, e *entry) {
	e.loading, e.stale = true, false
	gen := e.gen
	load := e.load
	go func() {
		v, err := load(s.ctx)
		s.mu.Lock()
		e.loading = false
		changed := false
		if err != nil {
			changed = e.err == nil || e.err.Error() != err.Error()
			e.err = err
			if errors.Is(err, context.Canceled) {
				changed = false
			} else {
				// Retry with backoff instead of on every read (a render storm would hammer a
				// failing or rate-limiting server); the timer's notify makes readers re-read.
				e.fails++
				d := retryDelay(e.fails, err)
				e.retryAt, e.stale = time.Now().Add(d), true
				kind, id := e.kind, e.id
				time.AfterFunc(d, func() {
					if s.ctx.Err() == nil {
						s.notify(changeFor(kind, id))
					}
				})
			}
		} else if e.gen != gen {
			// a local write happened meanwhile: refetch to converge on server truth
			e.err = nil
			s.startFetch(key, e)
		} else {
			fp := fingerprint(v)
			changed = !e.loaded || fp != e.fp || e.err != nil
			e.val, e.fp, e.loaded, e.err, e.at = v, fp, true, nil, s.now()
			e.fails, e.retryAt = 0, time.Time{}
		}
		kind, id := e.kind, e.id
		s.mu.Unlock()
		if changed {
			s.notify(changeFor(kind, id))
		}
	}()
}

// retryDelay is the wait before refetching after the n-th consecutive failure: 2 s doubling to
// 60 s, or the server's Retry-After when longer.
func retryDelay(n int, err error) time.Duration {
	d := 2 * time.Second
	for i := 1; i < n && d < time.Minute; i++ {
		d *= 2
	}
	d = min(d, time.Minute)
	var ae *api.Error
	if errors.As(err, &ae) && ae.RetryAfter > d {
		d = ae.RetryAfter
	}
	return d
}

func changeFor(kind api.Kind, id string) Change {
	if id == "" {
		return Change{Kind: kind}
	}
	return Change{Kind: kind, IDs: []string{id}}
}

// update applies a local (optimistic) edit to a loaded entry and returns the previous value
// and whether the entry existed. fn receives a value it may modify in place only if it owns it:
// callers must copy slices/maps before editing.
func update[T any](s *Store, key string, fn func(T) T) (prev T, ok bool) {
	s.mu.Lock()
	e := s.entries[key]
	if e == nil || !e.loaded {
		s.mu.Unlock()
		return prev, false
	}
	prev, _ = e.val.(T)
	next := fn(prev)
	e.val, e.fp = next, fingerprint(next)
	e.gen++
	kind, id := e.kind, e.id
	s.mu.Unlock()
	s.notify(changeFor(kind, id))
	return prev, true
}

// restore puts back a previous value (rollback) unless the entry was refetched since.
func restore[T any](s *Store, key string, prev T) {
	s.mu.Lock()
	e := s.entries[key]
	if e == nil {
		s.mu.Unlock()
		return
	}
	e.val, e.fp = prev, fingerprint(prev)
	e.gen++
	kind, id := e.kind, e.id
	s.mu.Unlock()
	s.notify(changeFor(kind, id))
}

// Invalidate marks matching entries stale; entries read in the last two minutes refetch now
// (stale-while-revalidate), others on their next read. Empty id matches every entry of kind.
func (s *Store) Invalidate(kind api.Kind, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := s.now().Add(-2 * time.Minute)
	for key, e := range s.entries {
		if e.kind != kind || (id != "" && e.id != id) {
			continue
		}
		e.stale = true
		if e.loaded && !e.loading && e.lastRead.After(recent) {
			s.startFetch(key, e)
		}
	}
}

// invalidatePrefix is Invalidate by key prefix.
func (s *Store) invalidatePrefix(prefix string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recent := s.now().Add(-2 * time.Minute)
	for key, e := range s.entries {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		e.stale = true
		if e.loaded && !e.loading && e.lastRead.After(recent) {
			s.startFetch(key, e)
		}
	}
}

// InvalidateAll marks everything stale (after a realtime reconnect: the server replays nothing).
func (s *Store) InvalidateAll() {
	s.invalidatePrefix("")
	s.refreshIssues(true)
}
