#!/usr/bin/env python3
"""Turn the shot PNGs into the images the README uses: resized, WebP-compressed, in docs/images/.

    python3 tools/screenshots/publish.py [--src out/screenshots] [--dest docs/images]

Needs ImageMagick 7 (`magick`). Every entry in IMAGES becomes <name>-light.webp and <name>-dark.webp;
the tour frames become one animated tour.webp. Run scenes.py first.
"""
from __future__ import annotations

import argparse
import shutil
import subprocess
import sys
from pathlib import Path

sys.dont_write_bytecode = True  # no __pycache__ in the source tree
sys.path.insert(0, str(Path(__file__).resolve().parent))
from shoot import OUT, ROOT  # noqa: E402

QUALITY = "82"
# (scenario/shot, published name, width in px)
IMAGES = [
    ("management-issues/management-issues", "management-issues", 1600),
    ("management-wide/management-wide", "management-wide", 1920),
    ("home/home", "home", 1440),
    ("board/board", "board", 1440),
    ("inbox/inbox", "inbox", 1440),
    ("chat/chat", "chat", 1440),
    ("autopilots/autopilots", "autopilots", 1440),
    ("gantt/gantt", "gantt", 1440),
    ("frontier/frontier", "frontier", 1440),
    ("projects/projects", "projects", 1440),
    ("run-confirm/run-confirm", "run-confirm", 1440),
    ("filters/filters", "filters", 1440),
    ("issue-detail/issue-detail", "issue-detail", 960),
    ("companion/companion", "companion", 960),
    ("compact/compact", "compact", 960),
    ("strip/strip", "strip", 960),
    ("signin/signin", "signin", 960),
    ("signin-flow/signin-waiting", "signin-waiting", 960),
    ("signin-flow/signin-workspace", "signin-workspace", 960),
]
TOUR = ("tour", "tour", 1280, 220)  # scenario, published name, width, frame delay in 1/100 s


def magick(*args: str) -> None:
    subprocess.run(["magick", *args], check=True)


def main() -> None:
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--src", type=Path, default=OUT)
    ap.add_argument("--dest", type=Path, default=ROOT / "docs" / "images")
    a = ap.parse_args()
    if not shutil.which("magick"):
        raise SystemExit("ImageMagick 7 (`magick`) is required")
    a.dest.mkdir(parents=True, exist_ok=True)
    for shot, name, width in IMAGES:
        for theme, suffix in (("light", ""), ("dark", "-dark")):
            src = a.src / f"{shot}{suffix}.png"
            if not src.exists():
                raise SystemExit(f"missing {src}: run scenes.py first")
            magick(str(src), "-resize", f"{width}x", "-strip", "-quality", QUALITY,
                   str(a.dest / f"{name}-{theme}.webp"))
    scenario, name, width, delay = TOUR
    frames = sorted((a.src / scenario).glob("[0-9]*.png"))
    if frames:
        # The last frame holds twice as long before the loop starts again.
        args = ["-delay", str(delay), *map(str, frames[:-1]), "-delay", str(delay * 2), str(frames[-1])]
        magick(*args, "-loop", "0", "-resize", f"{width}x", "-strip", "-quality", "75",
               str(a.dest / f"{name}.webp"))
    total = sum(p.stat().st_size for p in a.dest.glob("*.webp"))
    print(f"{a.dest}: {len(list(a.dest.glob('*.webp')))} images, {total / 1e6:.1f} MB")


if __name__ == "__main__":
    main()
