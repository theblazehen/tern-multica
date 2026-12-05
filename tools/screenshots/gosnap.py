"""tern-multica on the demo fixture, as a Scenario (see shoot.py).

    from gosnap import GoScenario
    sc = GoScenario("issues", size=(1280, 800))
    sc.app("--view", "list", "--pin", "NW-42")   # bin/tern-multica --source fixture:fixtures/demo --window demo ...
    sc.key("j").shot("rest")
    sc.run()

The pane command is `<TM_BIN> --source fixture:fixtures/demo --window demo [args]`, run from the
repository root. TM_BIN defaults to bin/tern-multica (build it with `go build -o bin/ ./cmd/tern-multica`).
The demo source never talks to a server and keeps every write in memory.
"""
from __future__ import annotations

import os
import shlex

from shoot import OUT, ROOT, Scenario

BIN = os.environ.get("TM_BIN", "bin/tern-multica")
SOURCE = "fixture:fixtures/demo"


class GoScenario(Scenario):
    def cmd(self, *args: str) -> str:
        return " ".join(shlex.quote(a) for a in (BIN, "--source", SOURCE, "--window", "demo", *args))

    def app(self, *args: str, settle_ms: int = 2500) -> "GoScenario":
        """Start tern-multica in the focused pane."""
        self.run_in_pane(self.cmd(*args), settle_ms)
        return self

    def beside_agent(self, *args: str) -> "GoScenario":
        """The mock agent on the left, tern-multica in the right half of the window."""
        self.agent().raw("split right").raw("ready")
        return self.app(*args).sync(800)

    def under_agent(self, *args: str, shrink: int = 3) -> "GoScenario":
        """The mock agent on top, tern-multica in a strip below, made shorter by `shrink` resize steps."""
        self.agent().raw("split down").raw("ready").app(*args)
        self.focus("up")
        for _ in range(shrink):
            self.raw("resize-pane down")
        return self.focus("down").sync(800)


__all__ = ["BIN", "GoScenario", "OUT", "ROOT", "SOURCE"]
