package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// fakeSession is the browser session token the fake web app hands to the CLI callback (a real server
// sends a JWT; any opaque string works for the flow). It opens POST /api/tokens and, like a session, the API.
const fakeSession = "fakeserver-browser-session"

// accepts reports whether a bearer token may use the API: the -token value (any non-empty token when it is
// unset), a token minted by POST /api/tokens, or the session token.
func (s *server) accepts(tok string) bool {
	if tok == "" {
		return false
	}
	s.mu.Lock()
	minted := s.minted[tok]
	s.mu.Unlock()
	return s.token == "" || tok == s.token || minted || tok == fakeSession
}

// login is the web app's /login?cli_callback=…&cli_state=… for the CLI: a signed-in browser is sent back to
// the callback with the session token. The callback is checked like validateCliCallback in the web app.
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	cb, state := r.URL.Query().Get("cli_callback"), r.URL.Query().Get("cli_state")
	if !validCallback(cb, s.allowPrivate) {
		log.Printf("login: refused callback %q", cb)
		http.Error(w, "invalid cli_callback: the callback must be http:// on a loopback host (or an RFC 1918 IPv4 address when private callbacks are allowed)", http.StatusBadRequest)
		return
	}
	sep := "?"
	if strings.Contains(cb, "?") {
		sep = "&"
	}
	log.Printf("login: redirecting the browser to the CLI callback")
	http.Redirect(w, r, cb+sep+"token="+url.QueryEscape(fakeSession)+"&state="+url.QueryEscape(state), http.StatusFound)
}

// validCallback mirrors packages/views/auth/cli-callback.ts validateCliCallback.
func validCallback(raw string, allowPrivate bool) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Host == "" {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return allowPrivate && rfc1918(u.Hostname())
}

func rfc1918(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) != 4 {
		return false
	}
	var o [4]int
	for i, p := range parts {
		if p == "" || len(p) > 3 || (len(p) > 1 && p[0] == '0') {
			return false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n > 255 {
			return false
		}
		o[i] = n
	}
	return o[0] == 10 || (o[0] == 172 && o[1] >= 16 && o[1] <= 31) || (o[0] == 192 && o[1] == 168)
}

// tokens is POST /api/tokens: only a browser session (the fake session token) may mint a personal access token.
func (s *server) tokens(w http.ResponseWriter, r *http.Request, bearer string) int {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return http.StatusMethodNotAllowed
	}
	if bearer != fakeSession {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid token"})
		return http.StatusUnauthorized
	}
	var req struct {
		Name          string `json:"name"`
		ExpiresInDays *int   `json:"expires_in_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return http.StatusBadRequest
	}
	if req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name is required"})
		return http.StatusBadRequest
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	tok := "mul_" + hex.EncodeToString(b)
	s.mu.Lock()
	s.minted[tok] = true
	s.mu.Unlock()
	now := time.Now().UTC()
	var expires *string
	if req.ExpiresInDays != nil && *req.ExpiresInDays > 0 {
		e := now.Add(time.Duration(*req.ExpiresInDays) * 24 * time.Hour).Format(time.RFC3339)
		expires = &e
	}
	log.Printf("tokens: minted a personal access token %q (%v days)", req.Name, req.ExpiresInDays != nil)
	writeJSON(w, http.StatusCreated, map[string]any{"id": "pat-" + hex.EncodeToString(b[:4]), "name": req.Name, "token_prefix": tok[:12],
		"expires_at": expires, "last_used_at": nil, "created_at": now.Format(time.RFC3339), "token": tok})
	return http.StatusCreated
}

// listWorkspaces is GET /api/workspaces with -workspaces other than 1: the fixture's workspace first, then
// made-up ones.
func (s *server) listWorkspaces(w http.ResponseWriter) int {
	var list []map[string]any
	if b, err := s.replay(http.MethodGet, "/api/workspaces", nil); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	extra := []map[string]any{
		{"id": "5d2b8f0e-3c41-4a8e-9f61-2b7c0d9e4a13", "name": "Northwind Design", "slug": "northwind-design", "issue_prefix": "ND", "description": nil, "context": nil, "settings": map[string]any{}, "repos": []any{}, "avatar_url": nil, "created_at": "2026-08-05T14:00:00Z", "updated_at": "2026-08-05T14:00:00Z"},
		{"id": "8e7a1c52-9b0d-4f3e-a6c4-1d5e2f8b7c90", "name": "Northwind Ops", "slug": "northwind-ops", "issue_prefix": "OPS", "description": nil, "context": nil, "settings": map[string]any{}, "repos": []any{}, "avatar_url": nil, "created_at": "2026-08-05T14:00:00Z", "updated_at": "2026-08-05T14:00:00Z"},
	}
	list = append(list, extra...)
	if s.workspaces < len(list) {
		list = list[:s.workspaces]
	}
	if list == nil {
		list = []map[string]any{}
	}
	writeJSON(w, http.StatusOK, list)
	return http.StatusOK
}
