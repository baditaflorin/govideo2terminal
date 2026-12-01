# goVideo2Terminal

Play a video in your terminal. One small Go program on top of FFmpeg, MIT licensed.

![A film playing in the terminal, with the status line below the picture](docs/media/demo.gif)

```
go install github.com/baditaflorin/govideo2terminal@latest
govideo2terminal demo
```

That is all: `demo` is a short open-licence film that it fetches itself, so there
is no URL to find or copy. You only need [FFmpeg](https://ffmpeg.org/download.html)
on your `PATH` (`brew install ffmpeg`, `apt install ffmpeg`, ...).

While it plays, keys change how it looks: [full screen, the picture's size and
fit, the way it is drawn, the quality of a YouTube video, pause and seek](#controls).

## Films to play by name

![govideo2terminal -examples, the list of films that can be played by name](docs/media/examples.gif)

```
govideo2terminal -examples        # the list, with what each one needs
```

Each one starts on a good scene, not at the black or foggy opening.

| Run this | What you get |
|---|---|
| `govideo2terminal demo` | Sintel, trailer. 4 MB. Needs only ffmpeg |
| `govideo2terminal tears-of-steel` | Tears of Steel, 720p. Streams a 372 MB file and fetches only what you watch |
| `govideo2terminal big-buck-bunny` | Big Buck Bunny, 480p from Wikimedia Commons |
| `govideo2terminal sintel` | Sintel, 480p from Wikimedia Commons |
| `govideo2terminal big-buck-bunny-youtube` | Big Buck Bunny on YouTube. Needs `yt-dlp`; quality can be changed while it plays |
| `govideo2terminal sintel-youtube` | Sintel on YouTube. Needs `yt-dlp` |

They are the Blender Foundation's open movies, licensed
[CC BY 3.0](https://creativecommons.org/licenses/by/3.0/). govideo2terminal
prints each film's credit when it ends; credit them if you reuse them. Any flag
works with any name:

```
govideo2terminal -fullscreen tears-of-steel
govideo2terminal -mode ascii -scale 50 sintel-trailer
govideo2terminal -max-height 720 big-buck-bunny-youtube
```

A file, a link and a YouTube link work the same way:

```
govideo2terminal movie.mp4
govideo2terminal https://download.blender.org/durian/trailer/sintel_trailer-480p.mp4
govideo2terminal 'https://www.youtube.com/watch?v=YE7VzlLtp-4'
```

(A file with the same name as an example wins over the example.)

## Controls

![Pressing keys while a film plays: full screen, smaller, another fit, another mode](docs/media/controls.gif)

| Key | Does |
|---|---|
| `space` or `p` | Pause and resume |
| `f` | Full screen: hide the status line, use the whole terminal |
| `+` / `-` | A bigger or smaller picture: 25%, 33%, 50%, 67%, 75%, 100% of the terminal |
| `z` | Change the fit: **fit** (the whole picture), **fill** (cover the space, crop the edges), **stretch** (cover it, distort) |
| `m` | Change the mode: 24-bit colour, 256 colours, ASCII (and the graphics mode you started with, if any) |
| `]` / `[` | Raise or lower the quality of a YouTube video: 144, 240, 360, 480, 720, 1080 pixels tall |
| `←` / `→` | Jump back or forward ten seconds |
| `q`, `Esc` or `Ctrl-C` | Quit. The terminal is put back the way it was |

A status line on the bottom row shows the title, the time, the mode, the picture's
size and fit, the video's height, and the keys. A short message there confirms
each change. Full screen (`f`) hides the line and gives its row to the picture; it
comes back for a moment after any key, and while paused.

Every key has a flag, so you can start the way you like:

| Flag | Same as |
|---|---|
| `-fullscreen` | `f` |
| `-scale 50` | `+` and `-`, in percent (1 to 100) |
| `-fit fill` | `z`: `fit`, `fill` or `stretch` |
| `-mode ascii` | `m`: `auto`, `truecolor`, `ansi256`, `ascii`, `iterm2`, `kitty` |
| `-max-height 720` | `]` and `[`, for YouTube and other web page links |
| `-start 90` | The arrows: begin 90 seconds in |

**The terminal window.** govideo2terminal follows the window: put your terminal
into its own full-screen mode (⌃⌘F in macOS Terminal and iTerm2, F11 in many
Linux terminals), or drag its edge, and the picture is redrawn to fit once the
size settles. `f` is different: it is about the picture, not the window.

**What each change costs.** Changing the size, the fit or the draw mode between
colour and ASCII starts ffmpeg again at the same position, which takes a moment.
Changing between 24-bit and 256 colours is instant. Changing YouTube quality asks
`yt-dlp` for the stream again, which takes a few seconds; if that fails, the old
quality keeps playing and the status line says why. A file or plain link has one
quality, so `[` and `]` say so.

## Install

You need `ffmpeg` and `ffprobe` on your `PATH` and Go 1.26 or newer to build. To
play YouTube links you also need [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) (see
[YouTube and other sites](#youtube-and-other-sites)).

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
govideo2terminal [flags] <video file, URL, or example name>
```

| Flag | Meaning |
|---|---|
| `-examples` | List the films that can be played by name |
| `-mode` | `auto` (default), `truecolor`, `ansi256`, `ascii`, `iterm2`, `kitty` |
| `-fullscreen` | Hide the status line and use the whole terminal |
| `-scale` | How much of the terminal the picture may use, in percent (default 100) |
| `-fit` | `fit` (default), `fill` or `stretch` |
| `-cols`, `-rows` | Size in character cells. Default: the terminal's size. The status line takes a row |
| `-fps` | Frames per second. Default: the video's own, at most 30 |
| `-start` | Start this many seconds into the video |
| `-loop` | Start over when the video ends |
| `-frames` | Stop after this many frames |
| `-stats` | Print shown and dropped frame counts to stderr when done |
| `-ffmpeg`, `-ffprobe` | Paths to the programs, if they are not on `PATH` |
| `-ytdlp` | Path to `yt-dlp`, if it is not on `PATH` |
| `-resolve` | Find the video with `yt-dlp` even when the link is not YouTube |
| `-max-height` | Tallest video, in pixels, to fetch through `yt-dlp` (default 480) |
| `-user-agent` | `User-Agent` for web requests (default: `govideo2terminal/<version> (+repo URL)`) |
| `-version` | Print the version |

When stdout is not a terminal (a pipe or a file) there is no screen to measure,
so pass `-cols` and `-rows`. The frames are written out as they would be drawn,
with no status line, no centring and no keys.

## YouTube and other sites

![A YouTube video playing, with its quality changed from the keyboard](docs/media/youtube.gif)

ffmpeg cannot open a YouTube page, so for a YouTube link govideo2terminal asks
[`yt-dlp`](https://github.com/yt-dlp/yt-dlp) for the video stream and plays
that:

```
govideo2terminal 'https://www.youtube.com/watch?v=VIDEO_ID'
govideo2terminal youtu.be/VIDEO_ID
govideo2terminal -max-height 720 'https://www.youtube.com/watch?v=VIDEO_ID'
govideo2terminal -resolve https://vimeo.com/VIDEO_ID   # any site yt-dlp supports
```

- Install `yt-dlp` (`brew install yt-dlp`, `pipx install yt-dlp`) and keep it
  current: YouTube changes often, and an old `yt-dlp` stops working. A build from
  August 2025 failed with "The page needs to be reloaded"; 2026.11.23 worked.
  govideo2terminal recognises that failure and tells you to update
  (`brew upgrade yt-dlp`, `pipx upgrade yt-dlp` or `yt-dlp -U`), with the version you have.
- A terminal shows a few dozen rows, so the video-only stream is capped at 480 pixels
  tall (`-max-height`). More pixels cost bandwidth and decoding for no visible gain.
  Raise it while playing with `]`.
- Recent `yt-dlp` can need a JavaScript runtime (Deno, Node or Bun) for YouTube;
  see its documentation. The Homebrew build installs Deno itself. It was also
  tested with Node, passed through a one-line wrapper given to `-ytdlp`:

  ```sh
  #!/bin/sh
  exec yt-dlp --js-runtimes node "$@"
  ```
- YouTube may answer "Sign in to confirm you're not a bot". That is common from
  servers, VPNs and shared networks (it happened from a cloud build server here,
  not from a laptop on an ordinary connection). Give `yt-dlp` your browser's cookies by putting
  `--cookies-from-browser <browser>` in its config file; govideo2terminal runs
  `yt-dlp` with your configuration.
- YouTube refuses a stream URL for its first second or two. govideo2terminal
  retries for up to about 7 seconds before it reports the refusal, so playback can
  start a couple of seconds after the command.
- The stream URL is signed for your connection and contains your IP address, so
  error messages about it show `<stream URL>` instead.
- Streams found this way are fetched over `http` and `https` only, and ffmpeg is
  limited to those protocols for them.
- Please respect the terms of the sites you play from.

Wikimedia rate-limits fast clients with `429 Too Many Requests`. govideo2terminal
introduces itself with its own `User-Agent` for that reason (`-user-agent` changes
it), but starting at a position (`-start`) in some formats takes many requests.
If you see a 429, wait a minute, or use the Blender-hosted films.

## Modes

Press `m` while a film plays to step through them (the [controls picture](#controls)
shows it).

| Mode | Draws | Chosen by `auto` when |
|---|---|---|
| `truecolor` | Half blocks (`▀`), 24-bit colour: two pixels per character cell | `COLORTERM` says `truecolor`/`24bit`, or the terminal is a known one (iTerm2, kitty, WezTerm, Ghostty, Alacritty, VS Code) |
| `ansi256` | Half blocks, xterm 256-colour palette | Any other terminal with colour. macOS Terminal.app lands here: it has no 24-bit colour |
| `ascii` | A dark-to-light character ramp, no colour | `TERM` is `dumb` or unset |
| `iterm2` | Each frame as an inline image (iTerm2 image protocol) | Never: opt in with `-mode iterm2` |
| `kitty` | Each frame as an image (kitty graphics protocol) | Never: opt in with `-mode kitty` |

If the colours look wrong, say which mode you want: over SSH `COLORTERM` is
often not forwarded, so `auto` can pick `ansi256` on a terminal that does
24-bit colour. Try `-mode truecolor`, or press `m`.

The two image modes give a sharper picture but send far more data per frame, so
they suit a local terminal better than a slow link. They may not work inside
tmux or screen. Their output is covered by tests that check the bytes sent (a
valid JPEG of the right size; chunks that decompress back to the frame), but it
has not yet been checked in a real iTerm2 or kitty window. If something looks
off, please open an issue.

## How it works

0. For a YouTube link, `yt-dlp` finds the direct stream and the request headers
   it needs.
1. `ffprobe` reports the video's size, frame rate and rotation.
2. The picture is fitted to your terminal, assuming a character cell is twice as
   tall as it is wide, so the aspect ratio holds, and centred.
3. `ffmpeg` scales and converts the video to raw RGB at that size and rate, and
   streams it into a pipe.
4. Each frame is written in one piece (inside a synchronized-update sequence, so
   terminals that support it do not flicker) at the moment it is due. A frame
   more than one interval late is dropped, so a slow terminal skips frames
   instead of falling behind.
5. One loop handles frames, key presses and window resizes. A change that alters
   what ffmpeg must produce stops it and starts it again at the current position.

## Limits

- No audio: video only.
- Input is a file or URL, not stdin.
- Links other than YouTube are only sent through `yt-dlp` when you pass
  `-resolve`. Other sites were not tested.
- Changing size, fit or mode restarts ffmpeg, so the picture pauses for a moment.

## Development

```
go vet ./...
go test ./...
```

The end-to-end tests make a short clip with ffmpeg and play it through every
mode, from a file and over HTTP from a local server. The YouTube path is tested
with a stand-in `yt-dlp` script, so no network is needed, and the player's keys
are tested against a fake ffmpeg. They are skipped when `ffmpeg` is not installed.

| Package | Job |
|---|---|
| `internal/render` | Frame in, terminal bytes out. One `Renderer` per mode, plus the layout and fit maths |
| `internal/ffmpeg` | `ffprobe` and `ffmpeg` as a frame source |
| `internal/player` | Pacing, frame dropping, keys, the status line, screen setup and teardown |
| `internal/resolve` | `yt-dlp` as a way from a web page link to a stream |
| `internal/examples` | The films that can be played by name |

The pictures above are made by the scripts in [`demos/`](demos), which record
the real program in a terminal and draw the result: see
[`demos/README.md`](demos/README.md) to make them again.

## License

[MIT](LICENSE). It depends on `golang.org/x/term` (BSD-3-Clause).
