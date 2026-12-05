#!/usr/bin/env -S uv run --quiet --script
# The PyPI tern-sdk 0.2.0 predates `open(chat=True)`, so this pins the SDK revision go.mod uses.
# /// script
# requires-python = ">=3.11"
# dependencies = ["tern-sdk @ git+https://github.com/stencil-hq/tern-sdk@ee7f1fd6c7f55243327909ac8ad8fbbe02f22fab#subdirectory=python"]
# ///
"""A stand-in coding agent pane for the screenshots.

It is not an agent: it draws a fixed, made-up chat transcript and a composer through Tern's TSP so
tern-multica has a neighbour in the "beside your agent" screenshots. Everything in it is fictional
(the Northwind demo workspace, the agent Atlas, ~/code/northwind-web, the model name).

    uv run --script tools/screenshots/mock_agent.py [--issue NW-42] [--cwd ~/code/northwind-web]

Quit with ctrl+c or ctrl+d.
"""
from __future__ import annotations

import argparse

import tern_sdk
from tern_sdk import Key, ui


def transcript(issue: str):
    return [
        ui.message(
            ui.md(f"Take {issue}: ship the v2 onboarding flow. The designs are linked in the ticket; "
                  "keep the old flow behind the `onboarding_v1` flag until QA signs off."),
            side="end", variant="flat", author="Maya", time="13:41", key="u1"),
        ui.message(
            ui.md("On it. I'll read the ticket and the current onboarding code first, then build the new "
                  "steps behind a flag and add tests for each step."),
            variant="auto", author="Atlas", time="13:41", key="a1"),
        ui.trace(
            [{"id": "t1", "title": "Read", "target": "src/onboarding/OnboardingFlow.tsx", "status": "done"},
             {"id": "t2", "title": "Grep", "target": "onboarding_v1", "status": "done"},
             {"id": "t3", "title": "Edit", "target": "src/onboarding/steps/Workspace.tsx", "status": "done"},
             {"id": "t4", "title": "Write", "target": "src/onboarding/steps/Invite.tsx", "status": "done"},
             {"id": "t5", "title": "Bash", "target": "npm test -- onboarding", "status": "done"},
             {"id": "t6", "title": "Bash", "target": "gh pr create --fill", "status": "running"}],
            variant="rail", title="Working", key="tr"),
        ui.md("All 38 onboarding tests pass. The new flow has three steps (workspace, invite, first "
              "project) and the old one stays behind the flag. Opening the pull request now.", key="a2"),
    ]


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--issue", default="NW-42")
    ap.add_argument("--cwd", default="~/code/northwind-web")
    a = ap.parse_args()
    session = tern_sdk.connect(app="mock-agent")
    if session is None:
        print("mock agent: not in a Tern pane (no TSP)")
        return
    with session, session.open(mode="inline", title=f"Atlas · {a.issue}", font="sans", chat=True,
                               closable=True) as s:
        dock = ui.col(
            ui.editor(placeholder="Message Atlas…", key="ed"),
            ui.status(ui.seg(a.cwd, icon="folder"), ui.seg("agent-model", side="right"),
                      ui.seg("ctx 24%", side="right"), key="bar"),
            key="dock")
        s.render({"main": transcript(a.issue), "dock": [dock]})
        while not s.closed:
            item = session.poll(1.0)
            if isinstance(item, Key) and item.ctrl and item.name in ("c", "d"):
                break


if __name__ == "__main__":
    main()
