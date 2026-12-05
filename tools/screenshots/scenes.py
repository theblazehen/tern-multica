#!/usr/bin/env python3
"""The README screenshots: one function per scenario. Run from the repository root:

    go build -o bin/ ./cmd/tern-multica
    python3 tools/screenshots/scenes.py [--out DIR] [--jobs N] [name ...]

Writes DIR/<scenario>/<shot>.png and <shot>-dark.png (DIR defaults to out/screenshots). With no names,
every scenario runs. tools/screenshots/README.md explains the sizes and how the PNGs become
docs/images/.

Sizes are Tern window sizes in CSS px. Headless Tern renders about 8 px per terminal column, so the
pane width picks the mode as it would on a desktop: 1280 px is management, 865 px companion, and half
of 865 px (beside the agent) compact.
"""
from __future__ import annotations

import argparse
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

sys.dont_write_bytecode = True  # no __pycache__ in the source tree
sys.path.insert(0, str(Path(__file__).resolve().parent))
from gosnap import OUT, GoScenario  # noqa: E402
from shoot import ROOT, mock_agent_cmd  # noqa: E402

PIN = ("--pin", "NW-42")  # the demo's pinned ticket: "Ship the v2 onboarding flow"
LAPTOP = (1280, 800)
WIDE = (2560, 1440)
WINDOW = (865, 1440)  # a tall Tern window beside a browser on a 2560x1440 monitor
SCENES: dict = {}


def scene(fn):
    SCENES[fn.__name__.replace("_", "-")] = fn
    return fn


# -- management: folders | list | reading pane ------------------------------------------------
@scene
def management_issues():
    """The hero: Issues with the pinned ticket selected and open in the reading pane."""
    sc = GoScenario("management-issues", size=LAPTOP)
    sc.app("--view", "list", "--issue", "NW-42", *PIN)
    return sc.shot("management-issues")


@scene
def management_wide():
    sc = GoScenario("management-wide", size=WIDE, scale=1.0)
    sc.app("--view", "list", "--issue", "NW-42", *PIN)
    return sc.shot("management-wide")


@scene
def home():
    sc = GoScenario("home", size=LAPTOP)
    sc.app("--view", "home", *PIN)
    return sc.shot("home")


@scene
def board():
    # A bigger window at a smaller scale: every status column fits, same PNG size as the others.
    sc = GoScenario("board", size=(1600, 1000), scale=1.2)
    sc.app("--view", "board", *PIN)
    return sc.shot("board")


@scene
def inbox():
    sc = GoScenario("inbox", size=LAPTOP)
    sc.app("--view", "inbox", *PIN)
    return sc.key("j").sync(600).shot("inbox")


@scene
def chat():
    sc = GoScenario("chat", size=LAPTOP)
    sc.app("--view", "chat", *PIN)
    return sc.key("Enter").sync(800).shot("chat")


@scene
def autopilots():
    sc = GoScenario("autopilots", size=LAPTOP)
    sc.app("--view", "autopilots", *PIN)
    return sc.key("j").key("Enter").sync(800).shot("autopilots")


@scene
def gantt():
    sc = GoScenario("gantt", size=LAPTOP)
    sc.app("--view", "gantt", *PIN)
    return sc.shot("gantt")


@scene
def frontier():
    # Tall enough for the whole first depth column.
    sc = GoScenario("frontier", size=(1600, 1150), scale=1.2)
    sc.app("--view", "frontier", *PIN)
    return sc.shot("frontier")


@scene
def projects():
    sc = GoScenario("projects", size=LAPTOP)
    sc.app("--view", "projects", *PIN)
    return sc.key("Enter").sync(800).shot("projects")


@scene
def run_confirm():
    """Assigning an agent to a Todo issue would start a run: the app asks first."""
    sc = GoScenario("run-confirm", size=LAPTOP)
    sc.app("--view", "list", "--issue", "NW-239", *PIN)
    sc.key("a").sync(600).type("Atlas").sync(600)
    return sc.key("Enter").sync(800).shot("run-confirm")


@scene
def filters():
    """The filter sheet over Issues, on the Status dimension with its facet counts."""
    sc = GoScenario("filters", size=LAPTOP)
    sc.app("--view", "list", "--issue", "NW-42", *PIN)
    return sc.key("f").sync(600).key("Enter").sync(600).shot("filters")


# -- companion and compact, beside or under the agent --------------------------------------------
@scene
def issue_detail():
    """This window: the pinned ticket's card and the full issue panel (companion)."""
    sc = GoScenario("issue-detail", size=WINDOW)
    sc.app("--view", "window", *PIN)
    return sc.shot("issue-detail")


@scene
def companion():
    """Companion: the issue list with the cursor issue peeked below it (the peek is on by default)."""
    sc = GoScenario("companion", size=WINDOW)
    sc.app("--view", "list", "--issue", "NW-191", *PIN)
    return sc.sync(800).shot("companion")


@scene
def compact():
    """Compact: a ~430 px column beside the coding agent."""
    sc = GoScenario("compact", size=WINDOW)
    sc.beside_agent("--view", "window", *PIN)
    return sc.shot("compact")


@scene
def strip():
    """Companion as a strip (~470 px) under the coding agent."""
    sc = GoScenario("strip", size=(865, 1240))
    sc.under_agent("--view", "window", *PIN, shrink=2)
    return sc.shot("strip")


# -- sign-in: signed out, against tools/fakeserver (signin_pane.py) ---------------------------------
SIGNIN = (865, 860)


@scene
def signin():
    """The sign-in page a signed-out pane opens on, companion width."""
    sc = GoScenario("signin", size=SIGNIN)
    sc.signin()
    return sc.shot("signin")


@scene
def signin_compact():
    """The same page in a ~430 px column beside the coding agent."""
    sc = GoScenario("signin-compact", size=SIGNIN)
    sc.beside_agent(signin=True)
    return sc.shot("signin-compact")


@scene
def signin_flow():
    """Sign in with browser: the waiting page with the link, the workspace choice (three workspaces), then the
    app in the same pane. The stand-in browser comes back 4 s after the link opens."""
    sc = GoScenario("signin-flow", size=SIGNIN)
    sc.signin("--workspaces", "3", "--browser-delay", "4")
    sc.key("Enter", settle_ms=1200).shot("signin-waiting")
    sc.sync(4500).shot("signin-workspace")
    return sc.key("Enter").sync(2500).shot("signin-done")


# -- the animated tour: pin a ticket, navigate, peek on the board, open the detail ----------------
@scene
def tour():
    sc = GoScenario("tour", size=LAPTOP, theme="light")
    sc.app("--view", "list", "--issue", "NW-42")
    sc.shot("01-issues")
    sc.key("b").sync(600).shot("02-pinned")
    sc.key("]", "]").sync(800).shot("03-board")
    sc.key("l", "l").key("Enter").sync(800).shot("04-peek")
    # The ticket card in the folder rail opens This window (its role is .tight at laptop height).
    sc.key("Escape").raw("click [data-role='mail.card.tight']").sync(1000).shot("05-window")
    return sc


def warm_mock_agent() -> None:
    """Install the mock agent's dependencies once, so the first pane does not wait for uv."""
    cmd = mock_agent_cmd().split() + ["--help"]
    subprocess.run(cmd, cwd=ROOT, check=True, stdout=subprocess.DEVNULL)


def main() -> None:
    ap = argparse.ArgumentParser(description="Shoot the README screenshots from the demo fixture.")
    ap.add_argument("names", nargs="*", help=f"scenarios (default: all): {', '.join(SCENES)}")
    ap.add_argument("--out", type=Path, default=OUT, help="output directory (default: out/screenshots)")
    ap.add_argument("--jobs", type=int, default=2, help="scenarios shot side by side (each runs 2 Terns)")
    a = ap.parse_args()
    unknown = [n for n in a.names if n not in SCENES]
    if unknown:
        ap.error(f"unknown scenario(s): {', '.join(unknown)}")
    picked = [SCENES[n]() for n in (a.names or SCENES)]
    if any(any(l.startswith("split ") for l in sc.lines) for sc in picked):
        warm_mock_agent()
    with ThreadPoolExecutor(a.jobs) as ex:
        list(ex.map(lambda sc: sc.run(a.out), picked))


if __name__ == "__main__":
    main()
