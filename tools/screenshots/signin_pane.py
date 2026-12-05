#!/usr/bin/env python3
"""The pane command of the sign-in scenes: tern-multica with no saved sign-in, against a local fakeserver.

    python3 tools/screenshots/signin_pane.py [--workspaces N] [--browser-delay S]

Starts bin/fakeserver (the demo fixture, -workspaces N, only minted tokens accepted) on a free port, gives
tern-multica a throwaway HOME and XDG_CONFIG_HOME (so it is not signed in), and sets $BROWSER to this script's
`browse` mode: S seconds after "Sign in with browser" it loads the sign-in link and follows the redirects,
like a person signing in. tern-multica then continues into the workspace in the same pane. Build first:
`go build -o bin/ ./cmd/tern-multica ./tools/fakeserver`. Nothing talks to a real server.
"""
from __future__ import annotations

import argparse
import os
import shlex
import signal
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
BIN = os.environ.get("TM_BIN", "bin/tern-multica")


def browse(delay: float, url: str) -> None:
    """The stand-in browser: wait, then load the URL following redirects (the fake web app sends it back)."""
    time.sleep(delay)
    with urllib.request.urlopen(url, timeout=30) as resp:
        resp.read()


def free_port() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def main() -> None:
    if len(sys.argv) > 1 and sys.argv[1] == "browse":
        browse(float(sys.argv[2]), sys.argv[3])
        return
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--workspaces", type=int, default=1)
    ap.add_argument("--browser-delay", type=float, default=3.0)
    a = ap.parse_args()
    port = free_port()
    url = f"http://127.0.0.1:{port}"
    fake = subprocess.Popen(
        [str(ROOT / "bin" / "fakeserver"), "-fixture", "fixtures/demo", "-addr", f"127.0.0.1:{port}",
         "-token", "mul_screenshots_only", "-workspaces", str(a.workspaces)],
        cwd=ROOT, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def stop(*_: object) -> None:
        fake.kill()
        sys.exit(0)

    for sig in (signal.SIGHUP, signal.SIGTERM):
        signal.signal(sig, stop)
    for _ in range(100):  # wait for the listener
        try:
            socket.create_connection(("127.0.0.1", port), timeout=0.1).close()
            break
        except OSError:
            time.sleep(0.05)
    home = tempfile.mkdtemp(prefix="tm-signin-")
    keep = {k: v for k, v in os.environ.items() if not k.startswith("MULTICA_") and k not in ("FRONTEND_ORIGIN", "SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY")}
    env = dict(keep, HOME=home, XDG_CONFIG_HOME=os.path.join(home, "cfg"), XDG_STATE_HOME=os.path.join(home, "state"),
               BROWSER=f"{shlex.quote(sys.executable)} {shlex.quote(str(Path(__file__).resolve()))} browse {a.browser_delay} %s")
    try:
        subprocess.run([BIN, "--server-url", url, "--app-url", url, "--window", "demo"], cwd=ROOT, env=env)
    finally:
        fake.kill()


if __name__ == "__main__":
    main()
