package auth

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Opener opens a URL in a browser.
type Opener func(url string) error

// ErrNoBrowser means there is no way to open a browser here (no $BROWSER and no display on Linux).
var ErrNoBrowser = errors.New("no browser available here")

// OpenBrowser opens url like the multica CLI's openBrowser (xdg-open on Linux, open on macOS, rundll32 on
// Windows), but honours $BROWSER first: a list of commands separated by the path list separator, where %s
// stands for the URL (else the URL is appended); the first that starts wins. On Linux without $DISPLAY or
// $WAYLAND_DISPLAY (SSH, a container) it does not try xdg-open, which could start a text browser in the
// pane, and returns ErrNoBrowser instead.
func OpenBrowser(url string) error {
	if b := strings.TrimSpace(os.Getenv("BROWSER")); b != "" {
		var last error
		for _, entry := range strings.Split(b, string(os.PathListSeparator)) {
			args := strings.Fields(entry)
			if len(args) == 0 {
				continue
			}
			subst := false
			for i, a := range args {
				if strings.Contains(a, "%s") {
					args[i], subst = strings.ReplaceAll(a, "%s", url), true
				}
			}
			if !subst {
				args = append(args, url)
			}
			if last = start(args[0], args[1:]...); last == nil {
				return nil
			}
		}
		return fmt.Errorf("$BROWSER: %w", last)
	}
	switch runtime.GOOS {
	case "darwin":
		return start("open", url)
	case "windows":
		return start("rundll32", "url.dll,FileProtocolHandler", url)
	case "linux", "freebsd", "openbsd", "netbsd":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return ErrNoBrowser
		}
		return start("xdg-open", url)
	}
	return fmt.Errorf("%w (unsupported platform %s)", ErrNoBrowser, runtime.GOOS)
}

// start runs a command detached from our terminal (no stdin/stdout/stderr) and reaps it in the background.
func start(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
