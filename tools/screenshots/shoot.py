#!/usr/bin/env python3
"""Headless Tern driver: build a scenario, play it in `tern serve`, collect PNGs.

    from shoot import Scenario
    sc = Scenario("beside-agent", size=(865, 1440))   # window size in CSS px
    sc.agent()                                         # the mock coding agent in the first pane
    sc.raw("split right").raw("ready")                 # a second pane to its right
    sc.run_in_pane("htop")                             # any command in the focused pane
    sc.key("j", "j").shot("rest")                      # drive it like a keyboard, then capture
    sc.run(Path("out/screenshots"))                    # -> out/screenshots/beside-agent/rest.png (+ rest-dark.png)

Why `tern serve` + `tern ctl` and not `tern shot SCENARIO`: `tern shot` advances only simulated time,
so a program that reacts to a key press in real time would be captured one frame late. This driver
sends the scenario one line at a time over the control socket and sleeps real time after keys and
launches (the `#real MS` pseudo-lines), so every shot shows the settled screen.

Each theme is a separate `tern serve` process with its own throwaway config dir, so nothing touches
your own Tern settings. Rendering is offscreen on the CPU (`STENCIL_GPU=cpu`), no display needed.

Environment:
  TERN_BIN    the tern executable (default: `tern` on PATH)
  MOCK_AGENT  command that starts the mock agent pane
              (default: `uv run --quiet --script tools/screenshots/mock_agent.py`)
"""
from __future__ import annotations

import os
import shlex
import shutil
import subprocess
import tempfile
import threading
import time
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parent.parent  # the repository root
OUT = ROOT / "out" / "screenshots"


def tern_bin() -> str:
    path = os.environ.get("TERN_BIN") or shutil.which("tern")
    if not path:
        raise SystemExit("tern not found: install Tern or set TERN_BIN=/path/to/tern")
    return path


def mock_agent_cmd() -> str:
    return os.environ.get("MOCK_AGENT") or "uv run --quiet --script tools/screenshots/mock_agent.py"


def _quote_scenario(text: str) -> str:
    return '"' + text.replace("\\", "\\\\").replace('"', '\\"') + '"'


class Scenario:
    """One Tern window: a list of scenario lines played once per theme.

    size   window size in CSS px; scale is the device pixel ratio of the PNGs (1.5 = 1.5x pixels)
    theme  "light", "dark" or "both" (dark shots get a `-dark` suffix)
    """

    def __init__(self, name: str, size: tuple[int, int] = (865, 1440), scale: float = 1.5,
                 theme: str = "both", layout: str = "studio") -> None:
        self.name, self.size, self.scale, self.theme = name, size, scale, theme
        self.lines: list[str] = [f"size {size[0]} {size[1]} {scale}", f"layout {layout}", "ready"]
        self.shots: list[str] = []

    # -- building ---------------------------------------------------------
    def raw(self, line: str) -> "Scenario":
        """Any scenario or Tern world command (`split right`, `focus up`, `resize-pane down`, `click SEL`)."""
        self.lines.append(line)
        return self

    def run_in_pane(self, command: str, settle_ms: int = 2500) -> "Scenario":
        """Start a shell command in the focused pane and give it real time to draw."""
        self.lines.append(f"run {_quote_scenario(command)}")
        return self.sync(settle_ms).raw(f"wait {min(settle_ms, 300)}")

    def agent(self, *args: str) -> "Scenario":
        """The mock coding agent (mock_agent.py) in the focused pane."""
        return self.run_in_pane(" ".join([mock_agent_cmd(), *map(shlex.quote, args)]), 3000)

    def key(self, *combos: str, settle_ms: int = 450) -> "Scenario":
        """Press keys in the focused pane, with real time after each to react and re-render."""
        for c in combos:
            self.lines.append(f"key {c}")
            self.sync(min(settle_ms, 400))
        return self.sync(settle_ms).raw(f"wait {min(settle_ms, 300)}")

    def type(self, text: str, settle_ms: int = 450) -> "Scenario":
        self.lines.append(f"type {_quote_scenario(text)}")
        return self.sync(settle_ms).raw(f"wait {min(settle_ms, 300)}")

    def wait(self, ms: int) -> "Scenario":
        """Simulated time (animations, timers) and the same real time, capped at 5 s."""
        return self.sync(min(ms, 5000)).raw(f"wait {ms}")

    def sync(self, real_ms: int = 1500) -> "Scenario":
        """Real time only: let a program fetch and render."""
        self.lines.append(f"#real {real_ms}")
        return self

    def focus(self, where: str) -> "Scenario":
        return self.raw(f"focus {where}")

    def shot(self, name: str) -> "Scenario":
        self.lines.append(f"shot {name}")
        self.shots.append(name)
        return self

    def text(self) -> str:
        """The scenario as `tern shot` would read it (real-time pauses dropped)."""
        return "\n".join(l for l in self.lines if not l.startswith("#real")) + "\n"

    def _drive(self, theme: str, sock: Path, env: dict, shots_dir: Path) -> None:
        tern = tern_bin()
        # Panes start in the repository root, so pane commands use repo-relative paths.
        serve = subprocess.Popen([tern, "serve", "--control", str(sock), "--out", str(shots_dir)], env=env,
                                 cwd=ROOT, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            for _ in range(150):
                if sock.exists():
                    break
                time.sleep(0.1)
            else:
                raise SystemExit("tern serve did not open its control socket")

            def ctl(line: str, timeout: float = 60) -> None:
                p = subprocess.run([tern, "ctl", "--control", str(sock), line], env=env, capture_output=True,
                                   text=True, timeout=timeout)
                if p.returncode != 0 or '"ok":false' in p.stdout.replace(" ", ""):
                    raise SystemExit(f"[{theme}] `{line}` failed: {(p.stdout + p.stderr).strip()[:400]}")

            ctl(f"appearance {theme}")
            for line in self.lines:
                if line.startswith("#real"):
                    time.sleep(int(line.split()[1]) / 1000)
                    continue
                if line.startswith("shot ") and theme == "dark":
                    line += "-dark"
                ctl(line)
            ctl("quit", 30)
        finally:
            try:
                serve.wait(timeout=20)
            except subprocess.TimeoutExpired:
                serve.kill()

    def run(self, out: Path | None = None) -> Path:
        """Play the scenario (themes in parallel) and move the PNGs into OUT/<name>/."""
        dest = Path(out or OUT) / self.name
        dest.mkdir(parents=True, exist_ok=True)
        themes = ["light", "dark"] if self.theme == "both" else [self.theme]
        tmp = Path(tempfile.mkdtemp(prefix="tm-shot-"))
        errors: list[BaseException] = []

        def worker(theme: str) -> None:
            try:
                base = tmp / theme
                for d in ("cfg", "xdg", "state", "shots"):
                    (base / d).mkdir(parents=True)
                env = dict(os.environ, STENCIL_GPU="cpu", TERN_CONFIG_DIR=str(base / "cfg"),
                           XDG_RUNTIME_DIR=str(base / "xdg"), XDG_STATE_HOME=str(base / "state"))
                self._drive(theme, base / "ctl.sock", env, base / "shots")
                for f in (base / "shots").rglob("*.png"):
                    shutil.move(str(f), dest / f.name)
            except BaseException as e:  # noqa: BLE001 - reported below
                errors.append(e)

        try:
            threads = [threading.Thread(target=worker, args=(t,)) for t in themes]
            for t in threads:
                t.start()
            for t in threads:
                t.join()
            if errors:
                (dest / "scenario.failed.txt").write_text(self.text())
                raise SystemExit(f"scenario {self.name} failed: {errors[0]}")
            (dest / "scenario.txt").write_text(self.text())
            print(f"{self.name}: {len(self.shots)} shot(s) x {len(themes)} theme(s) -> {dest}")
            return dest
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
