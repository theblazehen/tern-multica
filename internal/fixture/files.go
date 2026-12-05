// Package fixture records live Multica GET responses to disk and replays them through an
// http.RoundTripper that also applies write requests as in-memory mutations (lists, details and
// a fake realtime bus stay coherent), so --source fixture:<dir> behaves like a small server.
package fixture

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Meta is fixtures/<name>/meta.json.
type Meta struct {
	Name        string    `json:"name"`
	RecordedAt  time.Time `json:"recorded_at"`
	Server      string    `json:"server"` // host only
	WorkspaceID string    `json:"workspace_id"`
	TokenKind   string    `json:"token_kind"` // mul|mat|jwt: which routes were readable
	// Synthetic marks a fixture containing authored data; Banner is the text the UI shows.
	Synthetic bool   `json:"synthetic"`
	Banner    string `json:"banner,omitempty"`
	// Now freezes the replay clock (for deterministic screenshots); zero = wall clock.
	Now time.Time `json:"now,omitzero"`
	// Notes lists what could not be recorded and why.
	Notes []string `json:"notes,omitempty"`
}

// errorEnvelope stores a recorded non-2xx response.
type errorEnvelope struct {
	Status int             `json:"__status"`
	Body   json.RawMessage `json:"body"`
}

// Key maps a request (path + query) onto a fixture file path relative to the fixture dir:
// "/api/issues/X/comments" → "api/issues/X/comments.json", a query adds "@<sorted query>".
func Key(path string, q url.Values) string {
	p := strings.Trim(path, "/")
	if p == "" {
		p = "_root"
	}
	if len(q) > 0 {
		p += "@" + q.Encode()
	}
	return p + ".json"
}

// errorKey is the sidecar for a recorded error response.
func errorKey(key string) string { return strings.TrimSuffix(key, ".json") + ".error.json" }

// writeFile writes body under dir/key, creating directories.
func writeFile(dir, key string, body []byte) error {
	full := filepath.Join(dir, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, body, 0o644)
}

// loadDir reads every *.json file under dir into key → bytes (keys use forward slashes).
func loadDir(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(p, ".json") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = b
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("fixture dir %s does not exist", dir)
	}
	return files, err
}

// ReadMeta loads dir/meta.json (zero Meta when absent).
func ReadMeta(dir string) (Meta, error) {
	var m Meta
	b, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(b, &m)
}
