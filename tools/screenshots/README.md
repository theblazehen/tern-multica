# Screenshots

The images in the project README and [`docs/images/`](../../docs/images) are shot by these scripts from the
synthetic demo workspace in [`fixtures/demo`](../../fixtures/demo) (Northwind, ticket NW-42 pinned). Nothing
talks to a Multica server, and the coding agent beside the app is a stand-in that draws a made-up transcript.
The sign-in scenes run the app signed out against [`tools/fakeserver`](../fakeserver), which serves the same
fixture and plays the web app's sign-in, with a stand-in browser.

| File | What it does |
| --- | --- |
| [`shoot.py`](shoot.py) | Headless Tern driver: a `Scenario` is a list of Tern scenario commands played in `tern serve` over its control socket, once per theme. |
| [`gosnap.py`](gosnap.py) | `GoScenario`: a `Scenario` that starts `bin/tern-multica --source fixture:fixtures/demo` in a pane, alone, beside or under the mock agent. |
| [`scenes.py`](scenes.py) | The README scenes, one function each. |
| [`publish.py`](publish.py) | Resizes the PNGs, compresses them to WebP in `docs/images/` and assembles the animated tour. |
| [`mock_agent.py`](mock_agent.py) | The fake coding agent pane (a fixed chat transcript and a composer, drawn through TSP). |
| [`signin_pane.py`](signin_pane.py) | The sign-in scenes' pane command: starts `bin/fakeserver`, runs tern-multica with a throwaway config directory (signed out) and sets `$BROWSER` to a stand-in that loads the sign-in link after a delay. |

## Requirements

- **Tern** with its developer tooling (`tern serve`, `tern ctl`; checked with Tern 0.9.26). It renders
  offscreen on the CPU (`STENCIL_GPU=cpu`), so no display or GPU is needed, and it runs with a throwaway config
  directory, so your own Tern settings are not touched. Set `TERN_BIN=/path/to/tern` if `tern` is not on `PATH`.
- **Go**, to build the app.
- **[uv](https://docs.astral.sh/uv/)**, for the mock agent: it is a [PEP 723](https://peps.python.org/pep-0723/)
  script that pulls the Python `tern-sdk` on first use. Set `MOCK_AGENT` to start it some other way.
- **Python 3.11+** for the scripts themselves (standard library only).
- **ImageMagick 7** (`magick`) for `publish.py`.

## Running

From the repository root:

```sh
go build -o bin/ ./cmd/tern-multica ./tools/fakeserver
python3 tools/screenshots/scenes.py              # every scene, light and dark, into out/screenshots/
python3 tools/screenshots/scenes.py board inbox  # just these
python3 tools/screenshots/publish.py             # out/screenshots/*.png -> docs/images/*.webp
```

`mise run screenshots` does all three. `scenes.py --help` lists the scenes; `--jobs N` shoots N scenes side
by side (each runs two Tern processes, one per theme; the whole set takes under a minute on a 24-core machine).
`TM_BIN` points the scenes at another tern-multica binary.

Each scene writes `out/screenshots/<scene>/<shot>.png` and `<shot>-dark.png`, plus `scenario.txt`, the
scenario as `tern shot` would play it. `publish.py` turns every entry of its `IMAGES` table into
`docs/images/<name>-light.webp` and `<name>-dark.webp` and the `tour` frames into an animated `tour.webp`.
Look at every image before committing it.

## Sizes and modes

Sizes are Tern window sizes in CSS pixels; the PNGs are 1.5x that (`scale`). Headless Tern lays out about
8 px per terminal column, and the app picks its mode from the pane's columns (`< 70` compact, `70–129`
companion, `≥ 130` management), so the sizes mirror real setups:

| Size | Mode | Used for |
| --- | --- | --- |
| 1280 x 800 | management | a laptop screen: most of the gallery |
| 1600 x 1000 at 1.2x | management | the board and frontier, where more columns fit |
| 2560 x 1440 at 1x | management | a whole monitor |
| 865 x 1440 | companion | a tall Tern window beside a browser |
| 865 x 1440, split right | compact (~430 px) | a column beside the agent |
| 865 x 1240, split down | companion strip (~470 px) | a strip under the agent |

## Writing a scene

```python
@scene
def my_scene():
    sc = GoScenario("my-scene", size=(1280, 800))      # theme="light" | "dark" | "both" (default)
    sc.app("--view", "board", "--pin", "NW-42")          # tern-multica flags after the fixture source
    sc.key("l", "Enter").sync(800)                       # keys get real time to react; sync() waits more
    sc.raw("click [data-role='mail.card.tight']")        # any Tern scenario command
    return sc.shot("my-scene")                           # -> out/screenshots/my-scene/my-scene(-dark).png
```

Keys use Tern's names (`Enter`, `Escape`, `Shift+Tab`, `j`). `beside_agent(...)` and `under_agent(...)` put the
mock agent in the first pane. `tern help dev` lists every scenario command.
