package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Login is what `tern-multica login` saves: the server it signed in to, the web app URL, the workspace and
// the personal access token, plus who it is for display. Token is a credential: never print or log it.
type Login struct {
	ServerURL     string    `json:"server_url"`
	AppURL        string    `json:"app_url,omitempty"`
	WorkspaceID   string    `json:"workspace_id,omitempty"`
	WorkspaceSlug string    `json:"workspace_slug,omitempty"` // display only; WorkspaceID is what is used
	WorkspaceName string    `json:"workspace_name,omitempty"` // display only
	Token         string    `json:"token,omitempty"`
	UserName      string    `json:"user_name,omitempty"`
	UserEmail     string    `json:"user_email,omitempty"`
	SavedAt       time.Time `json:"saved_at,omitzero"`
}

// NewLogin is the login to save after a sign-in: the credential and, when chosen, the workspace.
func NewLogin(c Credential, ws *domain.Workspace) Login {
	l := Login{ServerURL: c.ServerURL, AppURL: c.AppURL, Token: c.Token, UserName: c.User.Name, UserEmail: c.User.Email}
	if ws != nil {
		l.WorkspaceID, l.WorkspaceSlug, l.WorkspaceName = ws.ID, ws.Slug, ws.Name
	}
	return l
}

// Store is the saved login file. Its zero value is unusable; use NewStore or set Path.
type Store struct {
	Path string
}

// NewStore is the store at DefaultPath for this process's environment.
func NewStore() Store {
	home, _ := os.UserHomeDir()
	return Store{Path: DefaultPath(os.LookupEnv, home)}
}

// DefaultPath is tern-multica's own login file, on every OS: $XDG_CONFIG_HOME/tern-multica/login.json when
// XDG_CONFIG_HOME is an absolute path; else on Windows %APPDATA%\tern-multica\login.json (what
// os.UserConfigDir returns there); else ~/.config/tern-multica/login.json (macOS included). It is never
// the multica CLI's config. env is the environment (os.LookupEnv; injectable so tests stay hermetic).
func DefaultPath(env func(string) (string, bool), home string) string {
	if v, ok := env("XDG_CONFIG_HOME"); ok && filepath.IsAbs(strings.TrimSpace(v)) {
		return filepath.Join(strings.TrimSpace(v), "tern-multica", "login.json")
	}
	if runtime.GOOS == "windows" {
		if v, ok := env("APPDATA"); ok && filepath.IsAbs(strings.TrimSpace(v)) {
			return filepath.Join(strings.TrimSpace(v), "tern-multica", "login.json")
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "tern-multica", "login.json")
}

// Load reads the saved login. A missing file is an error matching os.ErrNotExist.
func (s Store) Load() (Login, error) {
	var l Login
	if s.Path == "" {
		return l, fmt.Errorf("no config directory for the login file: %w", os.ErrNotExist)
	}
	b, err := os.ReadFile(s.Path)
	if err != nil {
		return l, err
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, fmt.Errorf("parse %s: %w", s.Path, err)
	}
	if l.ServerURL == "" {
		return Login{}, fmt.Errorf("%s has no server_url; run tern-multica login again", s.Path)
	}
	l.ServerURL = strings.TrimRight(l.ServerURL, "/")
	l.AppURL = strings.TrimRight(l.AppURL, "/")
	return l, nil
}

// Save writes the login atomically: the directory is made 0700, a temporary file in it is chmod 0600 before
// the token is written, synced, then renamed over the old file.
func (s Store) Save(l Login) error {
	if s.Path == "" {
		return errors.New("no config directory for the login file (set XDG_CONFIG_HOME or HOME)")
	}
	if l.SavedAt.IsZero() {
		l.SavedAt = time.Now().UTC().Truncate(time.Second)
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("chmod %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".login-*.json")
	if err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(name)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	if err := os.Rename(name, s.Path); err != nil {
		return fmt.Errorf("save login: %w", err)
	}
	ok = true
	return nil
}

// Remove deletes the login file; removed is false when there was none.
func (s Store) Remove() (removed bool, err error) {
	if s.Path == "" {
		return false, nil
	}
	if err := os.Remove(s.Path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
