package app_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/theblazehen/tern-multica/internal/api"
	"github.com/theblazehen/tern-multica/internal/app"
	"github.com/theblazehen/tern-multica/internal/store"
)

// TestPlainWaitsForData: --plain must print the loaded view, not the loading states of its first frame.
func TestPlainWaitsForData(t *testing.T) {
	src, err := api.ParseSource("fixture:../../fixtures/demo")
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), store.Options{Source: src, StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	out := app.PlainForTest(st, app.Options{Shell: "adaptive", View: "list", Plain: true})
	if strings.Contains(out, "Loading") {
		t.Errorf("plain output still loading:\n%s", out)
	}
	if !regexp.MustCompile(`\bNW-\d+\b`).MatchString(out) {
		t.Errorf("plain output has no issue row:\n%s", out)
	}
}
