package kit

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/theblazehen/tern-multica/internal/api"
)

// ProblemKind classifies a failed request for people: what is wrong and who can fix it.
type ProblemKind int

const (
	ProblemOther       ProblemKind = iota
	ProblemAuth                    // 401: token missing, expired or revoked
	ProblemForbidden               // 403 that is not the human-only guard
	ProblemWorkspace               // the workspace id/slug is wrong or we are not a member
	ProblemNotFound                // 404 for one object: deleted, moved or a wrong id
	ProblemRateLimited             // 429
	ProblemServer                  // 5xx
	ProblemUnreachable             // DNS, refused, TLS, network down
	ProblemTimeout                 // no answer in time
)

// Problem is an error explained: a short title and the fix, in words.
type Problem struct {
	Kind  ProblemKind
	Title string
	Fix   string
}

// Explain turns a store/API error into words. Retrying kinds say so: the store refetches failed data
// with backoff (2 s doubling to 60 s, or the server's Retry-After).
func Explain(err error) Problem {
	if err == nil {
		return Problem{Kind: ProblemOther, Title: "Something went wrong", Fix: "Something went wrong."}
	}
	var ae *api.Error
	isAPI := errors.As(err, &ae)
	msg := ""
	if isAPI {
		msg = strings.ToLower(ae.Message)
	}
	switch {
	case errors.Is(err, api.ErrUnauthorized):
		return Problem{ProblemAuth, "Multica rejected the token",
			"The token is missing, expired or revoked. Create a personal access token in Multica (Settings → API tokens), set MULTICA_TOKEN or pass --token, and restart this pane. `tern-multica doctor` checks the setup."}
	case isAPI && (ae.Status == 403 || ae.Status == 404) && strings.Contains(msg, "workspace"):
		return Problem{ProblemWorkspace, "Workspace not available",
			"The server does not know this workspace or you are not a member. Check MULTICA_WORKSPACE_ID (or MULTICA_WORKSPACE_SLUG, --workspace-id) against the workspace in the Multica web app."}
	case errors.Is(err, api.ErrForbidden):
		return Problem{ProblemForbidden, "Not allowed with this token",
			"The server refused this for the signed-in token. A personal access token (mul_…) of a workspace member can see it."}
	case errors.Is(err, api.ErrNotFound):
		return Problem{ProblemNotFound, "Not found", "It may have been deleted or moved, or the id is wrong."}
	case errors.Is(err, api.ErrRateLimited):
		return Problem{ProblemRateLimited, "Multica is rate limiting requests", "Too many requests for now. Retrying automatically in a moment."}
	case errors.Is(err, api.ErrServer):
		return Problem{ProblemServer, "Multica had a server error", "The server failed to answer (" + statusText(ae) + "). Retrying automatically; if it persists, check the Multica status."}
	case errors.Is(err, context.DeadlineExceeded) || isTimeout(err):
		return Problem{ProblemTimeout, "Multica did not answer in time", "The server is slow or the network is congested. Retrying automatically."}
	}
	var ue *url.Error
	var dnsErr *net.DNSError
	var opErr *net.OpError
	isUE, isDNS, isOp := errors.As(err, &ue), errors.As(err, &dnsErr), errors.As(err, &opErr)
	if isUE || isDNS || isOp {
		host := ""
		if ue != nil {
			if u, perr := url.Parse(ue.URL); perr == nil {
				host = u.Host
			}
		}
		why := "the network is down or the address is wrong"
		switch {
		case dnsErr != nil:
			why = "the name does not resolve"
		case strings.Contains(err.Error(), "refused"):
			why = "the connection was refused"
		case strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "tls"):
			why = "the TLS handshake failed"
		}
		where := "the Multica server"
		if host != "" {
			where = host
		}
		return Problem{ProblemUnreachable, "Can’t reach " + where,
			"Can’t connect: " + why + ". Check MULTICA_SERVER_URL (or --server-url) and your network. Retrying automatically."}
	}
	return Problem{Kind: ProblemOther, Title: "Something went wrong", Fix: err.Error()}
}

func statusText(ae *api.Error) string {
	if ae == nil {
		return "5xx"
	}
	return "HTTP " + strconv.Itoa(ae.Status)
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
