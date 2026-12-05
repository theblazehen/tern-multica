package kit

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"

	"github.com/theblazehen/tern-multica/internal/api"
)

func TestExplain(t *testing.T) {
	apiErr := func(status int, msg string) error {
		return fmt.Errorf("load: %w", &api.Error{Method: "GET", Path: "/api/issues", Status: status, Message: msg})
	}
	refused := &url.Error{Op: "Get", URL: "http://127.0.0.1:9/api/issues", Err: &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}}
	dns := &url.Error{Op: "Get", URL: "https://multica.nope.invalid/api/me", Err: &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "multica.nope.invalid"}}}
	for _, c := range []struct {
		name  string
		err   error
		kind  ProblemKind
		title string
	}{
		{"401", apiErr(401, "invalid token"), ProblemAuth, "Multica rejected the token"},
		{"wrong workspace 404", apiErr(404, "workspace not found"), ProblemWorkspace, "Workspace not available"},
		{"not a member 403", apiErr(403, "not a member of this workspace"), ProblemWorkspace, "Workspace not available"},
		{"plain 403", apiErr(403, "forbidden"), ProblemForbidden, "Not allowed with this token"},
		{"deleted issue", apiErr(404, "issue not found"), ProblemNotFound, "Not found"},
		{"429", apiErr(429, "slow down"), ProblemRateLimited, "Multica is rate limiting requests"},
		{"503", apiErr(503, "down"), ProblemServer, "Multica had a server error"},
		{"deadline", fmt.Errorf("x: %w", context.DeadlineExceeded), ProblemTimeout, "Multica did not answer in time"},
		{"refused", refused, ProblemUnreachable, "Can’t reach 127.0.0.1:9"},
		{"dns", dns, ProblemUnreachable, "Can’t reach multica.nope.invalid"},
		{"other", errors.New("boom"), ProblemOther, "Something went wrong"},
	} {
		p := Explain(c.err)
		if p.Kind != c.kind || p.Title != c.title || p.Fix == "" {
			t.Errorf("%s: got %+v", c.name, p)
		}
	}
	if p := Explain(dns); p.Fix != "Can’t connect: the name does not resolve. Check MULTICA_SERVER_URL (or --server-url) and your network. Retrying automatically." {
		t.Errorf("dns fix %q", p.Fix)
	}
	if p := Explain(apiErr(401, "invalid token")); !strings.Contains(p.Fix, "tern-multica login") {
		t.Errorf("401 fix: %q", p.Fix)
	}
}
