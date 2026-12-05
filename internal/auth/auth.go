// Package auth signs tern-multica in to Multica the way `multica login` does (server/cmd/multica/cmd_auth.go
// in the multica repository): a one-shot HTTP listener on this machine receives the browser's session token
// (a JWT) from the web app's /login?cli_callback=…&cli_state=… page, which is exchanged at once for a
// personal access token (POST /api/tokens, 90 days) and checked with GET /api/me. The JWT is never stored
// or printed. It also holds the saved login (Store), token prefix rules and the workspace choice. It knows
// nothing about Tern or the UI, and it does not import internal/api (api reads the saved login).
package auth

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/theblazehen/tern-multica/internal/domain"
)

const (
	// CloudServerURL is the Multica cloud API, the multica CLI's defaultCloudServerURL.
	CloudServerURL = "https://api.multica.ai"
	// CloudAppURL is the Multica cloud web app, the multica CLI's defaultCloudAppURL.
	CloudAppURL = "https://multica.ai"
	// Timeout is how long a browser sign-in waits for the callback, as in the multica CLI.
	Timeout = 5 * time.Minute
	// TokenDays is the lifetime of the personal access token a browser sign-in mints, as in the multica CLI.
	TokenDays = 90
)

// TokenPrefixes are the token prefixes a pasted token may have (the multica CLI's loginTokenPrefixes).
var TokenPrefixes = []string{"mul_"}

// ValidateTokenPrefix accepts a personal access token (mul_…) and rejects anything else, like
// `multica login --token`.
func ValidateTokenPrefix(token string) error {
	for _, p := range TokenPrefixes {
		if strings.HasPrefix(token, p) {
			return nil
		}
	}
	return fmt.Errorf("invalid token format: must start with %s (a personal access token from Settings → API tokens)", strings.Join(TokenPrefixes, " or "))
}

// SameServer reports whether two server URLs name the same server (trailing slashes and case of the
// scheme and host ignored). A saved token is only ever sent to its own server.
func SameServer(a, b string) bool {
	norm := func(s string) string {
		s = strings.TrimRight(strings.TrimSpace(s), "/")
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			u.Scheme, u.Host = strings.ToLower(u.Scheme), strings.ToLower(u.Host)
			return u.String()
		}
		return s
	}
	return a != "" && b != "" && norm(a) == norm(b)
}

// SupportedCallbackHost mirrors the web app's validateCliCallback (packages/views/auth/cli-callback.ts) and the
// CLI's isSupportedCallbackHost: localhost and 127.0.0.1 always, an RFC 1918 IPv4 literal when the server sets
// ALLOW_PRIVATE_CLI_CALLBACK=true. Hostnames are never accepted.
func SupportedCallbackHost(host string) bool {
	if host == "localhost" || host == "127.0.0.1" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && !strings.Contains(host, ":") && ip.To4() != nil && ip.IsPrivate()
}

func callbackHostError(host string) error {
	return fmt.Errorf("cannot use %q as the login callback host: the web app accepts loopback hosts (localhost, 127.0.0.1) by default, or RFC 1918 IPv4 addresses when the server sets ALLOW_PRIVATE_CLI_CALLBACK=true. If the browser runs on this machine, retry with --callback-host 127.0.0.1; otherwise enable ALLOW_PRIVATE_CLI_CALLBACK=true on the server and use --callback-host <this-machine-LAN-IP>, or sign in with tern-multica login --token", host)
}

// ResolveCallbackBinding picks the host for the cli_callback URL and the address to listen on, exactly as
// the multica CLI's resolveCallbackBinding: an explicit --callback-host wins (listening on all interfaces);
// a public app URL means loopback; an app URL on a private IP means loopback when this machine is that
// host, else this machine's outbound LAN address (detectOutbound reports it; nil means unknown).
func ResolveCallbackBinding(flagHost, serverURL, appURL string, detectOutbound func(string) net.IP) (callbackHost, bindAddr string, err error) {
	if h := strings.TrimSpace(flagHost); h != "" {
		if !SupportedCallbackHost(h) {
			return "", "", callbackHostError(h)
		}
		return h, "0.0.0.0", nil
	}
	appIP := urlPrivateIP(appURL)
	if appIP == nil {
		return "localhost", "127.0.0.1", nil
	}
	cliIP := detectOutbound(serverURL)
	if cliIP == nil {
		return appIP.String(), "0.0.0.0", nil
	}
	if cliIP.Equal(appIP) {
		return "localhost", "127.0.0.1", nil
	}
	if !SupportedCallbackHost(cliIP.String()) {
		return "", "", callbackHostError(cliIP.String())
	}
	return cliIP.String(), "0.0.0.0", nil
}

func urlPrivateIP(rawURL string) net.IP {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
		return nil
	}
	return ip
}

// DetectOutboundIP is the local IPv4 address the OS would use to reach serverURL, or nil. The UDP dial sends
// no packet; it only makes the kernel choose a source address.
func DetectOutboundIP(serverURL string) net.IP {
	u, err := url.Parse(serverURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	conn, err := net.Dial("udp4", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil
	}
	defer conn.Close()
	local, ok := conn.LocalAddr().(*net.UDPAddr)
	if !ok || local.IP == nil {
		return nil
	}
	if v4 := local.IP.To4(); v4 != nil {
		return v4
	}
	return local.IP
}

// IsLoopback reports whether a callback host is this machine only (localhost, 127.0.0.0/8, ::1).
func IsLoopback(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// InSSH reports an SSH session (SSH_CONNECTION, SSH_CLIENT or SSH_TTY set), like the CLI's runningInSSHSession.
func InSSH(getenv func(string) string) bool {
	for _, k := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if strings.TrimSpace(getenv(k)) != "" {
			return true
		}
	}
	return false
}

// TunnelHint is the port-forward command that lets a browser on your own computer reach a loopback callback
// on a remote machine.
func TunnelHint(port int) string {
	return fmt.Sprintf("ssh -L %d:127.0.0.1:%d <user>@<remote-host>", port, port)
}

// LANWarning explains a callback on this machine's LAN address (the CLI's wording, for tern-multica).
func LANWarning(host string) string {
	return fmt.Sprintf("The browser will send your login to this machine's LAN address (%s). The web app accepts that only when the server sets ALLOW_PRIVATE_CLI_CALLBACK=true. If the browser says the callback address is not allowed, cancel and either run tern-multica login --callback-host 127.0.0.1 through an SSH port forward, or sign in with tern-multica login --token.", host)
}

// Instructions is the text `tern-multica login` prints after opening (or not opening) the browser, after
// the CLI's browserLoginInstructions: the URL, the SSH tunnel hint for a loopback callback in an SSH
// session, the LAN warning for a non-loopback callback. opened says a browser was asked to open the URL.
func Instructions(loginURL, callbackHost string, port int, remoteSSH, opened bool) string {
	var b strings.Builder
	if opened {
		fmt.Fprintf(&b, "If the browser didn't open, visit:\n  %s\n", loginURL)
	} else {
		fmt.Fprintf(&b, "Open this link in a browser to sign in to Multica:\n  %s\n", loginURL)
	}
	if remoteSSH && IsLoopback(callbackHost) {
		fmt.Fprintf(&b, "\nRemote SSH session detected. Before opening that URL on your local computer, forward the callback port in another terminal:\n  %s\nThen open the URL above in your local browser.\n", TunnelHint(port))
	}
	if !IsLoopback(callbackHost) {
		fmt.Fprintf(&b, "\n%s\n", LANWarning(callbackHost))
	}
	fmt.Fprintln(&b, "\nWaiting for authentication...")
	return b.String()
}

// ErrNoWorkspaces means the account belongs to no workspace yet.
var ErrNoWorkspaces = errors.New("this account has no Multica workspace yet")

// ChooseWorkspace applies the workspace rules after a sign-in: a requested id or slug must be in the list;
// exactly one workspace is picked by itself; several need a question (ask); none is ErrNoWorkspaces.
func ChooseWorkspace(list []domain.Workspace, id, slug string) (ws domain.Workspace, ask bool, err error) {
	if id != "" || slug != "" {
		for _, w := range list {
			if (id != "" && w.ID == id) || (slug != "" && (w.Slug == slug || w.ID == slug)) {
				return w, false, nil
			}
		}
		want := id
		if want == "" {
			want = slug
		}
		return domain.Workspace{}, false, fmt.Errorf("you are not a member of a workspace %q (you have %d)", want, len(list))
	}
	switch len(list) {
	case 0:
		return domain.Workspace{}, false, ErrNoWorkspaces
	case 1:
		return list[0], false, nil
	}
	return domain.Workspace{}, true, nil
}

// NewWorkspaceURL is the web app's page for creating a workspace (/workspaces/new).
func NewWorkspaceURL(appURL string) string {
	if appURL == "" {
		return "the Multica web app"
	}
	return strings.TrimRight(appURL, "/") + "/workspaces/new"
}
