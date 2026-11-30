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
`apt install ffmpeg`, ...) and Go 1.26 or newer to build. To play YouTube links
you also need [`yt-dlp`](https://github.com/yt-dlp/yt-dlp) (see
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
govideo2terminal [flags] <video file or URL>
```

```
govideo2terminal movie.mp4                       # fit the terminal, source frame rate
govideo2terminal -mode ascii -cols 100 clip.mkv  # works on any terminal
govideo2terminal -start 90 -loop clip.mp4        # begin at 1:30, repeat forever
govideo2terminal https://example.com/video.mp4   # anything ffmpeg can open
govideo2terminal 'https://www.youtube.com/watch?v=VIDEO_ID'  # needs yt-dlp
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
| `-ytdlp` | Path to `yt-dlp`, if it is not on `PATH` |
| `-resolve` | Find the video with `yt-dlp` even when the link is not YouTube |
| `-max-height` | Tallest video, in pixels, to fetch through `yt-dlp` (default 480) |
| `-user-agent` | `User-Agent` for web requests (default: `govideo2terminal/<version> (+repo URL)`) |
| `-version` | Print the version |

When stdout is not a terminal (a pipe or a file) there is no screen to measure,
so pass `-cols` and `-rows`. The frames are written out as they would be drawn.

## YouTube and other sites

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
  current: YouTube changes often, and an old `yt-dlp` stops working. Here a build
  from August 2025 failed with "The page needs to be reloaded"; 2026.11.23 worked.
- A terminal shows a few dozen rows, so the video-only stream is capped at 480 pixels
  tall (`-max-height`). More pixels cost bandwidth and decoding for no visible gain.
- Recent `yt-dlp` can need a JavaScript runtime (Deno, Node or Bun) for YouTube;
  see its documentation. It was tested here with Node, passed through a one-line
  wrapper given to `-ytdlp`:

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

## Videos to try

Open-licence films that play well here. The Blender Foundation's open movies are
licensed [CC BY 3.0](https://creativecommons.org/licenses/by/3.0/): credit them if
you reuse them. Each of these was played with govideo2terminal.

| Video | Where | Notes |
|---|---|---|
| Sintel, trailer | `https://download.blender.org/durian/trailer/sintel_trailer-480p.mp4` | 480p MP4, 4 MB. The smallest of the set |
| Tears of Steel | `https://download.blender.org/demo/movies/ToS/tears_of_steel_720p.mov` | 720p, 372 MB. Streamed: only the part you watch is fetched |
| Big Buck Bunny | `https://upload.wikimedia.org/wikipedia/commons/transcoded/c/c0/Big_Buck_Bunny_4K.webm/Big_Buck_Bunny_4K.webm.480p.vp9.webm` | 480p VP9 from Wikimedia Commons |
| Sintel | `https://upload.wikimedia.org/wikipedia/commons/transcoded/f/f1/Sintel_movie_4K.webm/Sintel_movie_4K.webm.480p.vp9.webm` | 480p VP9 from Wikimedia Commons |
| Big Buck Bunny | `https://www.youtube.com/watch?v=YE7VzlLtp-4` | On YouTube, the Blender channel's upload. Needs `yt-dlp` |
| Sintel | `https://www.youtube.com/watch?v=eRsGyueVLvQ` | On YouTube, "Sintel - Open Movie by Blender Foundation" |

```
govideo2terminal https://download.blender.org/durian/trailer/sintel_trailer-480p.mp4
```

Wikimedia rate-limits fast clients with `429 Too Many Requests`. govideo2terminal
introduces itself with its own `User-Agent` for that reason (`-user-agent` changes
it), but starting at a position (`-start`) in some formats takes many requests.
If you see a 429, wait a minute, or use the Blender links.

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

0. For a YouTube link, `yt-dlp` finds the direct stream and the request headers
   it needs.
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
- Links other than YouTube are only sent through `yt-dlp` when you pass
  `-resolve`. Other sites were not tested.

## Development

```
go vet ./...
go test ./...
```

The end-to-end tests make a short clip with ffmpeg and play it through every
mode, from a file and over HTTP from a local server. The YouTube path is tested
with a stand-in `yt-dlp` script, so no network is needed. They are skipped when
`ffmpeg` is not installed.

| Package | Job |
|---|---|
| `internal/render` | Frame in, terminal bytes out. One `Renderer` per mode |
| `internal/ffmpeg` | `ffprobe` and `ffmpeg` as a frame source |
| `internal/player` | Pacing, frame dropping, screen setup and teardown |
| `internal/resolve` | `yt-dlp` as a way from a web page link to a stream |

## License

[MIT](LICENSE). It depends on `golang.org/x/term` (BSD-3-Clause).
