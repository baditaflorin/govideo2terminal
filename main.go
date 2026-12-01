// Command govideo2terminal plays a video in the terminal.
//
// It decodes with ffmpeg and draws each frame as coloured half-block
// characters, plain ASCII, or an inline image (iTerm2 and kitty protocols).
// While it plays, keys change the size, the fit, the mode and, for YouTube,
// the quality.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"

	"golang.org/x/term"

	"github.com/baditaflorin/govideo2terminal/internal/examples"
	"github.com/baditaflorin/govideo2terminal/internal/player"
	"github.com/baditaflorin/govideo2terminal/internal/render"
	"github.com/baditaflorin/govideo2terminal/internal/resolve"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

// lookupExample finds a built-in example by name. Tests replace it.
var lookupExample = examples.Lookup

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
	stop()
	os.Exit(code)
}

// run is main without the process-wide state, so tests can drive it. It returns
// the exit status: 0 for success or a stop by the user, 1 for a failure, 2 for
// bad usage.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	fs := flag.NewFlagSet("govideo2terminal", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		modeFlag       = fs.String("mode", string(render.Auto), "how to draw: auto, truecolor, ansi256, ascii, iterm2, kitty")
		fitFlag        = fs.String("fit", string(render.FitContain), "how to place the picture: fit (whole picture), fill (cover the space, crop the edges), stretch (cover it, distort)")
		scaleFlag      = fs.Int("scale", 100, "how much of the terminal the picture may use, in percent (1 to 100)")
		fullscreenFlag = fs.Bool("fullscreen", false, "hide the status line and use the whole terminal")
		colsFlag       = fs.Int("cols", 0, "width in character cells (default: the terminal's)")
		rowsFlag       = fs.Int("rows", 0, "height in character cells (default: the terminal's)")
		fpsFlag        = fs.Float64("fps", 0, fmt.Sprintf("frames per second (default: the video's, at most %d)", player.MaxFPS))
		startFlag      = fs.Float64("start", 0, "start this many seconds into the video")
		loopFlag       = fs.Bool("loop", false, "start over when the video ends")
		framesFlag     = fs.Int("frames", 0, "stop after this many frames (default: play it all)")
		statsFlag      = fs.Bool("stats", false, "print frame counts to stderr when done")
		examplesFlag   = fs.Bool("examples", false, "list the built-in example videos, which can be played by name, and exit")
		ffmpegFlag     = fs.String("ffmpeg", "ffmpeg", "ffmpeg program")
		ffprobeFlag    = fs.String("ffprobe", "ffprobe", "ffprobe program")
		ytdlpFlag      = fs.String("ytdlp", "yt-dlp", "yt-dlp program, used for YouTube and other web page links")
		resolveFlag    = fs.Bool("resolve", false, "find the video with yt-dlp even when the link is not YouTube (any site yt-dlp supports)")
		heightFlag     = fs.Int("max-height", 480, "tallest video, in pixels, to fetch through yt-dlp")
		agentFlag      = fs.String("user-agent", "", "User-Agent for web requests (default: govideo2terminal's own; yt-dlp's for links it resolves)")
		versionFlag    = fs.Bool("version", false, "print the version and exit")
	)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: govideo2terminal [flags] <video file, URL, or example name>\n")
		fmt.Fprintf(stderr, "       govideo2terminal demo        play a short film, no setup\n")
		fmt.Fprintf(stderr, "       govideo2terminal -examples   list the films that can be played by name\n\nFlags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *versionFlag {
		fmt.Fprintln(stdout, "govideo2terminal", buildVersion())
		return 0
	}
	if *examplesFlag {
		fmt.Fprint(stdout, examples.Table())
		return 0
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	if *startFlag < 0 || *framesFlag < 0 || *fpsFlag < 0 || *colsFlag < 0 || *rowsFlag < 0 {
		return usageError(stderr, errors.New("-start, -frames, -fps, -cols and -rows cannot be negative"))
	}
	if *heightFlag < 1 {
		return usageError(stderr, errors.New("-max-height must be at least 1"))
	}
	if *scaleFlag < 1 || *scaleFlag > 100 {
		return usageError(stderr, errors.New("-scale must be from 1 to 100"))
	}
	fit := render.Fit(*fitFlag)
	if !contains(render.Fits, fit) {
		return usageError(stderr, fmt.Errorf("unknown -fit %q (choose one of: fit, fill, stretch)", *fitFlag))
	}

	// The argument is a file if one exists, else a built-in example, else a
	// link.
	input := fs.Arg(0)
	example, isExample := examples.Example{}, false
	if _, err := os.Stat(input); err != nil {
		example, isExample = lookupExample(input)
	}
	start := *startFlag
	if isExample {
		input = example.Location
		if !flagSet(fs, "start") {
			start = example.Start
		}
	}

	mode := render.Resolve(render.Mode(*modeFlag), getenv)
	if _, err := render.New(mode); err != nil {
		return usageError(stderr, err)
	}
	// The mode key steps through the text modes, and through the graphics mode
	// the user started with, if any.
	modes := append([]render.Mode(nil), render.TextModes...)
	if !contains(modes, mode) {
		modes = append(modes, mode)
	}

	// Find out what the output is.
	var (
		screen   bool
		cols     = *colsFlag
		rows     = *rowsFlag
		termSize func() (int, int, error)
	)
	if f, ok := stdout.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		screen = true
		fd := int(f.Fd())
		termSize = func() (int, int, error) {
			c, r, err := term.GetSize(fd)
			if err != nil {
				return 0, 0, err
			}
			return pick(*colsFlag, c), pick(*rowsFlag, r), nil
		}
		var err error
		if cols, rows, err = termSize(); err != nil {
			return failure(stderr, fmt.Errorf("read terminal size: %w", err))
		}
		if cols < 1 || rows < 2 {
			return failure(stderr, errors.New("the terminal is too small"))
		}
	}
	if cols < 1 || rows < 1 {
		return usageError(stderr, errors.New("stdout is not a terminal: pass -cols and -rows"))
	}

	const ffmpegHint = "install FFmpeg (https://ffmpeg.org/download.html)"
	ffmpegPath, err := findProgram(*ffmpegFlag, "ffmpeg", ffmpegHint)
	if err != nil {
		return failure(stderr, err)
	}
	ffprobePath, err := findProgram(*ffprobeFlag, "ffprobe", ffmpegHint)
	if err != nil {
		return failure(stderr, err)
	}

	// Identify ourselves on web requests: sites such as Wikimedia throttle the
	// generic agent ffmpeg sends.
	op := opener{
		input: input, ffprobe: ffprobePath,
		agent: cmp.Or(*agentFlag, defaultUserAgent()), agentSet: *agentFlag != "",
	}
	if *resolveFlag || resolve.IsYouTube(input) {
		op.resolved = true
		op.ytdlp, err = findProgram(*ytdlpFlag, "ytdlp",
			"needed for YouTube and other web page links; install it (brew install yt-dlp or pipx install yt-dlp)")
		if err != nil {
			return failure(stderr, err)
		}
	}

	src, err := op.open(ctx, *heightFlag)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		return failure(stderr, err)
	}
	title := cmp.Or(example.Title, src.Title, displayName(fs.Arg(0)))
	src.Title = title

	// Quality can be changed for a video that is found through yt-dlp.
	var reopen func(context.Context, int) (player.Source, error)
	if op.resolved {
		reopen = func(ctx context.Context, maxHeight int) (player.Source, error) {
			s, err := op.open(ctx, maxHeight)
			s.Title = title
			return s, err
		}
	}

	// On a terminal, the keys and the window size steer playback. Raw mode
	// makes each key arrive as it is pressed.
	var actions chan player.Action
	restore := func() {}
	if screen {
		actions = make(chan player.Action, 16)
		watchResize(ctx, func() {
			select {
			case actions <- player.Resize:
			default:
			}
		})
		if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
			if old, err := term.MakeRaw(fd); err == nil {
				restore = func() { term.Restore(fd, old) }
				defer restore() // in case anything below panics
				go player.ReadKeys(ctx, os.Stdin, actions)
			}
		}
	}

	stats, err := player.Run(ctx, player.Options{
		Source: src, Reopen: reopen,
		Settings: player.Settings{
			Mode: mode, Fit: fit, Scale: *scaleFlag,
			Fullscreen: *fullscreenFlag, MaxHeight: *heightFlag,
		},
		Modes: modes, Cols: cols, Rows: rows, TermSize: termSize,
		FPS: *fpsFlag, Start: start, Loop: *loopFlag, MaxFrames: *framesFlag,
		FFmpeg: ffmpegPath, Out: stdout, Screen: screen, Actions: actions,
	})
	// Back to a normal terminal before anything is printed: raw mode would
	// make lines stair-step.
	restore()
	if *statsFlag {
		fmt.Fprintf(stderr, "video: %s (%dx%d source)\n", title, src.Info.Width, src.Info.Height)
		fmt.Fprintf(stderr, "mode %s, %dx%d px at %.2f fps: %d frames shown, %d dropped\n",
			mode, stats.Width, stats.Height, stats.FPS, stats.Shown, stats.Dropped)
	}
	if err != nil {
		return failure(stderr, op.scrub(err))
	}
	if isExample {
		// The films' licence asks for credit; the screen is back to normal now.
		fmt.Fprintf(stderr, "%s: %s\n", example.Title, example.Credit)
	}
	return 0
}

func contains[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// flagSet reports whether the user gave the flag on the command line.
func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}

// pick returns the user's value, capped at limit, or limit when unset.
func pick(want, limit int) int {
	if want <= 0 || want > limit {
		return limit
	}
	return want
}

// findProgram looks the program up on PATH. flag is the name of the flag that
// overrides it; hint says how to get it.
func findProgram(path, flag, hint string) (string, error) {
	found, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("%s not found: %s, or point -%s at it", path, hint, flag)
	}
	return found, nil
}

func defaultUserAgent() string {
	return "govideo2terminal/" + buildVersion() + " (+https://github.com/baditaflorin/govideo2terminal)"
}

func failure(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "govideo2terminal: %v\n", err)
	return 1
}

func usageError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "govideo2terminal: %v\n", err)
	return 2
}

func buildVersion() string {
	if version != "dev" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return version
}
