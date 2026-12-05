package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

// Sentinel errors; match with errors.Is(err, api.ErrNotFound) etc.
var (
	ErrUnauthorized = errors.New("multica: unauthorized (token missing, expired or revoked)")
	ErrForbidden    = errors.New("multica: forbidden")
	ErrNotFound     = errors.New("multica: not found")
	ErrRateLimited  = errors.New("multica: rate limited")
	ErrConflict     = errors.New("multica: conflict")
	ErrBadRequest   = errors.New("multica: bad request")
	ErrServer       = errors.New("multica: server error")
)

// Error is a non-2xx response. The server's error body is {"error": "...", "code"?: "..."}.
type Error struct {
	Method     string
	Path       string
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration // parsed Retry-After (429/503), zero if absent
	Body       []byte        // raw response body (some errors carry data, e.g. the duplicate issue)
}

func (e *Error) Error() string {
	msg := e.Message
	if msg == "" {
		msg = http.StatusText(e.Status)
	}
	if e.Code != "" {
		msg = e.Code + ": " + msg
	}
	return fmt.Sprintf("multica %s %s: %d %s", e.Method, e.Path, e.Status, msg)
}

// Is maps the status to the sentinel errors.
func (e *Error) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.Status == http.StatusUnauthorized
	case ErrForbidden:
		return e.Status == http.StatusForbidden
	case ErrNotFound:
		return e.Status == http.StatusNotFound
	case ErrRateLimited:
		return e.Status == http.StatusTooManyRequests
	case ErrConflict:
		return e.Status == http.StatusConflict
	case ErrBadRequest:
		return e.Status == http.StatusBadRequest || e.Status == http.StatusUnprocessableEntity
	case ErrServer:
		return e.Status >= 500
	}
	return false
}

// IsHumanOnly reports a 403 caused by the server's human-trigger guard (inbox, chat and other
// routes that an agent task token cannot use): show "needs a personal access token" instead of
// a generic error.
func IsHumanOnly(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusForbidden &&
		(strings.Contains(e.Message, "human trigger") || strings.Contains(e.Message, "human"))
}

func newError(method, path string, resp *http.Response, body []byte) *Error {
	e := &Error{Method: method, Path: path, Status: resp.StatusCode, Body: body}
	var b struct {
		Error   string `json:"error"`
		Message string `json:"message"`
		Code    string `json:"code"`
	}
	if json.Unmarshal(body, &b) == nil {
		e.Message, e.Code = b.Error, b.Code
		if e.Message == "" {
			e.Message = b.Message
		}
	} else {
		e.Message = strings.TrimSpace(string(body))
		if len(e.Message) > 200 {
			e.Message = e.Message[:200]
		}
	}
	e.RetryAfter = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	return e
}

// parseRetryAfter accepts delta-seconds or an HTTP date.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

// DuplicateIssue extracts the existing issue from CreateIssue's 409 active_duplicate_issue error
// ({code, error, issue}); pass allow_duplicate to create anyway.
func DuplicateIssue(err error) (domain.Issue, bool) {
	var e *Error
	if !errors.As(err, &e) || e.Status != http.StatusConflict || e.Code != "active_duplicate_issue" {
		return domain.Issue{}, false
	}
	var b struct {
		Issue *domain.Issue `json:"issue"`
	}
	if json.Unmarshal(e.Body, &b) != nil || b.Issue == nil {
		return domain.Issue{}, false
	}
	return *b.Issue, true
}
