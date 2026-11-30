# goVideo2Terminal

Play a video in your terminal. One small Go program on top of FFmpeg, MIT licensed.

```
govideo2terminal movie.mp4
```

FFmpeg decodes and scales the video; goVideo2Terminal draws each frame as
coloured half-block characters, as plain ASCII, or as an inline image if your
terminal can show one.

## Install

You need `ffmpeg` and `ffprobe` on your `PATH` (`brew install ffmpeg`,
`apt install ffmpeg`, ...) and Go 1.26 or newer to build:

```
go install github.com/baditaflorin/govideo2terminal@latest
```

Or from a checkout:

```
go build -o govideo2terminal .
```

Made for macOS and Linux. The test suite has run on Linux; the macOS build
compiles and vets cleanly but the suite has not been run on a Mac. Windows
compiles but has not been tried.

## Usage

```
govideo2terminal [flags] <video file or URL>
```

```
govideo2terminal movie.mp4                       # fit the terminal, source frame rate
govideo2terminal -mode ascii -cols 100 clip.mkv  # works on any terminal
govideo2terminal -start 90 -loop clip.mp4        # begin at 1:30, repeat forever
govideo2terminal https://example.com/video.mp4   # anything ffmpeg can open
govideo2terminal -mode kitty movie.mp4           # real pixels, see "Modes"
```

Press Ctrl-C to quit. The terminal is put back the way it was.

| Flag | Meaning |
|---|---|
| `-mode` | `auto` (default), `truecolor`, `ansi256`, `ascii`, `iterm2`, `kitty` |
| `-cols`, `-rows` | Size in character cells. Default: the terminal's size, minus one row |
| `-fps` | Frames per second. Default: the video's own, at most 30 |
| `-start` | Start this many seconds into the video |
| `-loop` | Start over when the video ends |
| `-frames` | Stop after this many frames |
| `-stats` | Print shown and dropped frame counts to stderr when done |
| `-ffmpeg`, `-ffprobe` | Paths to the programs, if they are not on `PATH` |
| `-version` | Print the version |

When stdout is not a terminal (a pipe or a file) there is no screen to measure,
so pass `-cols` and `-rows`. The frames are written out as they would be drawn.

## Modes

| Mode | Draws | Chosen by `auto` when |
|---|---|---|
| `truecolor` | Half blocks (`▀`), 24-bit colour: two pixels per character cell | `COLORTERM` says `truecolor`/`24bit`, or the terminal is a known one (iTerm2, kitty, WezTerm, Ghostty, Alacritty, VS Code) |
| `ansi256` | Half blocks, xterm 256-colour palette | Any other terminal with colour. macOS Terminal.app lands here: it has no 24-bit colour |
| `ascii` | A dark-to-light character ramp, no colour | `TERM` is `dumb` or unset |
| `iterm2` | Each frame as an inline image (iTerm2 image protocol) | Never: opt in with `-mode iterm2` |
| `kitty` | Each frame as an image (kitty graphics protocol) | Never: opt in with `-mode kitty` |

If the colours look wrong, say which mode you want: over SSH `COLORTERM` is
often not forwarded, so `auto` can pick `ansi256` on a terminal that does
24-bit colour. Try `-mode truecolor`.

The two image modes give a sharper picture but send far more data per frame, so
they suit a local terminal better than a slow link. They may not work inside
tmux or screen. Their output is covered by tests that check the bytes sent (a
valid JPEG of the right size; chunks that decompress back to the frame), but it
has not yet been checked in a real iTerm2 or kitty window. If something looks
off, please open an issue.

## How it works

1. `ffprobe` reports the video's size, frame rate and rotation.
2. The picture is fitted to your terminal, assuming a character cell is twice as
   tall as it is wide, so the aspect ratio holds.
3. `ffmpeg` scales and converts the video to raw RGB at that size and rate, and
   streams it into a pipe.
4. Each frame is written in one piece (inside a synchronized-update sequence, so
   terminals that support it do not flicker) at the moment it is due. A frame
   more than one interval late is dropped, so a slow terminal skips frames
   instead of falling behind.

## Limits

- No audio: video only.
- No keyboard controls beyond Ctrl-C.
- The size is measured once, at the start. Resizing the window mid-playback is
  not followed.
- Input is a file or URL, not stdin.

## Development

```
go vet ./...
go test ./...
```

The end-to-end tests make a short clip with ffmpeg and play it through every
mode. They are skipped when `ffmpeg` is not installed.

| Package | Job |
|---|---|
| `internal/render` | Frame in, terminal bytes out. One `Renderer` per mode |
| `internal/ffmpeg` | `ffprobe` and `ffmpeg` as a frame source |
| `internal/player` | Pacing, frame dropping, screen setup and teardown |

## License

[MIT](LICENSE). It depends on `golang.org/x/term` (BSD-3-Clause).
