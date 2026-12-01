# Demos

The pictures in the main README, [`docs/media/`](../docs/media), are not mock-ups.
Each one is the real `govideo2terminal` running in a real (pseudo-)terminal with
keys pressed on a schedule, recorded byte for byte and drawn frame by frame.

| Picture | Scene | What it shows |
|---|---|---|
| `demo.gif` | `demo` | `govideo2terminal demo`: one command, a film, the status line |
| `controls.gif` | `controls` | Keys while a film plays: full screen, smaller, three fits, two modes |
| `examples.gif` | `examples` | `govideo2terminal -examples`, the films that can be played by name |
| `youtube.gif` | `youtube` | A YouTube link, then its quality raised and lowered with `]` and `[` |

## Make them again

```
demos/make.sh demo            # record and render docs/media/demo.gif
demos/make.sh record controls # record only
demos/make.sh render controls # render only, from demos/recordings/controls.jsonl
```

`govideo2terminal` and `ffmpeg` must be on your `PATH`. Rendering needs Python 3,
[Pillow](https://pypi.org/project/pillow/), ffmpeg and a monospace TrueType font
(DejaVu Sans Mono is found automatically on most Linux systems; `--font` names
another). Nothing else: the terminal emulator is in `render.py`.

Decoding video and drawing a few hundred frames is real work. Do it on a build
machine, not a laptop; only recording the `youtube` scene has to happen on a home
connection, because YouTube refuses cloud servers. A recording can be copied
anywhere and rendered there.

## How it works

- `record.py` starts the program under a pseudo-terminal of the size in
  `scenes.json`, "types" the command after a prompt, sends the scene's keys at their
  times, sends `q` at the end, and writes every byte the program wrote, with its
  time, to `demos/recordings/<scene>.jsonl`.
- `render.py` replays those bytes through a small terminal emulator that knows what
  this program writes (colours, cursor moves, the alternate screen), draws one image
  per frame with Pillow (a half block is two coloured rectangles), shortens any wait
  longer than `max_gap`, and has ffmpeg make the GIF.
- `scenes.json` says what each scene runs, when its keys are pressed and how it is
  rendered. Edit it to make a new scene.

The raw recordings are tens of megabytes (every frame is truecolor), so they are
not kept in git; they are recreated by `make.sh record`.
