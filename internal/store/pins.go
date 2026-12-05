package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/theblazehen/tern-multica/internal/api"
)

// WindowPin is what a Tern pane has pinned: one issue (the "This window" ticket).
type WindowPin struct {
	IssueID    string    `json:"issue_id"`
	Identifier string    `json:"identifier,omitempty"` // display hint, e.g. NW-42
	PinnedAt   time.Time `json:"pinned_at"`
}

// PinStore persists per-window pins under $XDG_STATE_HOME/tern-multica/pins/ (default
// ~/.local/state/tern-multica/pins/), one file per (workspace, window key). The window key is an
// opaque string chosen by the app; it is hashed for the file name.
type PinStore struct {
	dir string
	mu  sync.Mutex
	mem map[string]WindowPin // non-nil: in-memory only (fixture replay, tests)
}

// NewMemoryPinStore keeps pins in memory only (fixture mode: screenshots stay deterministic).
func NewMemoryPinStore() *PinStore { return &PinStore{mem: map[string]WindowPin{}} }

// DefaultStateDir is $XDG_STATE_HOME/tern-multica or ~/.local/state/tern-multica.
func DefaultStateDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" && filepath.IsAbs(d) {
		return filepath.Join(d, "tern-multica"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "tern-multica"), nil
}

// NewPinStore uses dir (DefaultStateDir() when empty).
func NewPinStore(dir string) (*PinStore, error) {
	if dir == "" {
		d, err := DefaultStateDir()
		if err != nil {
			return nil, err
		}
		dir = d
	}
	return &PinStore{dir: filepath.Join(dir, "pins")}, nil
}

func (p *PinStore) path(workspaceID, windowKey string) string {
	h := sha256.Sum256([]byte(workspaceID + "\x00" + windowKey))
	return filepath.Join(p.dir, hex.EncodeToString(h[:12])+".json")
}

type pinFile struct {
	WindowKey   string    `json:"window_key"`
	WorkspaceID string    `json:"workspace_id"`
	Pin         WindowPin `json:"pin"`
}

// Get returns the window's pin (ok=false when none).
func (p *PinStore) Get(workspaceID, windowKey string) (WindowPin, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mem != nil {
		pin, ok := p.mem[p.path(workspaceID, windowKey)]
		return pin, ok, nil
	}
	b, err := os.ReadFile(p.path(workspaceID, windowKey))
	if errors.Is(err, fs.ErrNotExist) {
		return WindowPin{}, false, nil
	}
	if err != nil {
		return WindowPin{}, false, err
	}
	var f pinFile
	if err := json.Unmarshal(b, &f); err != nil || f.Pin.IssueID == "" {
		return WindowPin{}, false, nil // a corrupt file means "unpinned"
	}
	return f.Pin, true, nil
}

// Set pins an issue to the window (atomic replace).
func (p *PinStore) Set(workspaceID, windowKey string, pin WindowPin) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pin.PinnedAt.IsZero() {
		pin.PinnedAt = time.Now().UTC()
	}
	if p.mem != nil {
		p.mem[p.path(workspaceID, windowKey)] = pin
		return nil
	}
	if err := os.MkdirAll(p.dir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(pinFile{WindowKey: windowKey, WorkspaceID: workspaceID, Pin: pin}, "", "  ")
	if err != nil {
		return err
	}
	dst := p.path(workspaceID, windowKey)
	tmp, err := os.CreateTemp(p.dir, ".pin-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

// Clear unpins the window.
func (p *PinStore) Clear(workspaceID, windowKey string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mem != nil {
		delete(p.mem, p.path(workspaceID, windowKey))
		return nil
	}
	err := os.Remove(p.path(workspaceID, windowKey))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// KindWindowPin is the Change kind for per-window pins (IDs = window keys).
const KindWindowPin api.Kind = "window_pin"

// WindowPins is the per-window pin API bound to the store's workspace (Store.Pins()).
type WindowPins struct {
	s  *Store
	ps *PinStore
}

// Pins returns the per-window pin API. The window key is opaque (the app chooses it).
func (s *Store) Pins() *WindowPins { return &WindowPins{s: s, ps: s.pins} }

// Get returns the window's pinned issue.
func (w *WindowPins) Get(window string) (WindowPin, bool) {
	if w.ps == nil {
		return WindowPin{}, false
	}
	p, ok, err := w.ps.Get(w.s.c.WorkspaceID(), window)
	if err != nil {
		w.s.logf("pins: %v", err)
	}
	return p, ok
}

// Pin pins an issue (UUID or identifier such as NW-42) to the window. Identifiers are resolved
// against the cache, else the server.
func (w *WindowPins) Pin(window, issue string) error {
	if w.ps == nil {
		return errors.New("pins: no state directory")
	}
	pin := WindowPin{IssueID: issue}
	if v, ok := w.s.cachedIssue(issue); ok {
		pin.IssueID, pin.Identifier = v.ID, v.Identifier
	} else if v, err := w.s.c.GetIssue(w.s.ctx, issue); err == nil {
		pin.IssueID, pin.Identifier = v.ID, v.Identifier
	} else {
		return fmt.Errorf("pin %s: %w", issue, err)
	}
	if err := w.ps.Set(w.s.c.WorkspaceID(), window, pin); err != nil {
		return err
	}
	w.s.notify(Change{Kind: KindWindowPin, IDs: []string{window}})
	return nil
}

// Unpin clears the window's pin.
func (w *WindowPins) Unpin(window string) error {
	if w.ps == nil {
		return nil
	}
	if err := w.ps.Clear(w.s.c.WorkspaceID(), window); err != nil {
		return err
	}
	w.s.notify(Change{Kind: KindWindowPin, IDs: []string{window}})
	return nil
}
