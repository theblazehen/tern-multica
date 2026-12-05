// Package domain holds the Multica API types with JSON tags matching the server
// (server/internal/handler/*.go response structs). Decoding ignores unknown fields, so server
// additions never break the client. Nullable server fields are pointers or zero-able Time.
package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// Time is a server timestamp or date. It decodes RFC 3339 (with or without fractional seconds),
// plain dates ("2026-12-05") and null; the zero value encodes as null.
type Time struct {
	time.Time
	date bool // decoded from a bare YYYY-MM-DD (re-encodes the same way)
}

// Date builds a date-only Time (due/start dates).
func Date(year int, month time.Month, day int) Time {
	return Time{Time: time.Date(year, month, day, 0, 0, 0, 0, time.UTC), date: true}
}

// DateOnly reports whether the value is a bare date (due/start dates).
func (t Time) DateOnly() bool { return t.date && !t.IsZero() }

var timeLayouts = []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", "2006-01-02"}

// ParseTime parses any of the server's timestamp/date encodings.
func ParseTime(s string) (Time, error) {
	if s == "" {
		return Time{}, nil
	}
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return Time{Time: t, date: l == "2006-01-02"}, nil
		}
	}
	return Time{}, fmt.Errorf("domain: unrecognised time %q", s)
}

func (t *Time) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*t = Time{}
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	p, err := ParseTime(s)
	if err != nil {
		return err
	}
	*t = p
	return nil
}

func (t Time) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}
	if t.DateOnly() {
		return json.Marshal(t.Format("2006-01-02"))
	}
	return json.Marshal(t.UTC().Format(time.RFC3339Nano))
}

// Ptr returns nil for the zero time, else a pointer to t.
func (t Time) Ptr() *Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
