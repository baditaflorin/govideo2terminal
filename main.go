// Command govideo2terminal plays a video in the terminal.
//
// It decodes with ffmpeg and draws each frame as coloured half-block
// characters, plain ASCII, or an inline image (iTerm2 and kitty protocols).
package main

import (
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

	"github.com/baditaflorin/govideo2terminal/internal/ffmpeg"
	"github.com/baditaflorin/govideo2terminal/internal/player"
	"github.com/baditaflorin/govideo2terminal/internal/render"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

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
		modeFlag    = fs.String("mode", string(render.Auto), "how to draw: auto, truecolor, ansi256, ascii, iterm2, kitty")
		colsFlag    = fs.Int("cols", 0, "width in character cells (default: the terminal's)")
		rowsFlag    = fs.Int("rows", 0, "height in character cells (default: the terminal's, minus one row)")
		fpsFlag     = fs.Float64("fps", 0, fmt.Sprintf("frames per second (default: the video's, at most %d)", player.MaxFPS))
		startFlag   = fs.Float64("start", 0, "start this many seconds into the video")
		loopFlag    = fs.Bool("loop", false, "start over when the video ends")
		framesFlag  = fs.Int("frames", 0, "stop after this many frames (default: play it all)")
		statsFlag   = fs.Bool("stats", false, "print frame counts to stderr when done")
		ffmpegFlag  = fs.String("ffmpeg", "ffmpeg", "ffmpeg program")
		ffprobeFlag = fs.String("ffprobe", "ffprobe", "ffprobe program")
		versionFlag = fs.Bool("version", false, "print the version and exit")
	)
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: govideo2terminal [flags] <video file or URL>\n\nFlags:\n")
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
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	input := fs.Arg(0)
	if *startFlag < 0 || *framesFlag < 0 || *fpsFlag < 0 || *colsFlag < 0 || *rowsFlag < 0 {
		return usageError(stderr, errors.New("-start, -frames, -fps, -cols and -rows cannot be negative"))
	}

	mode := render.Resolve(render.Mode(*modeFlag), getenv)
	renderer, err := render.New(mode)
	if err != nil {
		return usageError(stderr, err)
	}

	cols, rows := *colsFlag, *rowsFlag
	screen := false
	if f, ok := stdout.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		screen = true
		termCols, termRows, err := term.GetSize(int(f.Fd()))
		if err != nil {
			return failure(stderr, fmt.Errorf("read terminal size: %w", err))
		}
		// Keep the last row free: drawing into it could scroll the screen.
		termRows--
		if termCols < 1 || termRows < 1 {
			return failure(stderr, errors.New("the terminal is too small"))
		}
		cols = pick(cols, termCols)
		rows = pick(rows, termRows)
	}
	if cols < 1 || rows < 1 {
		return usageError(stderr, errors.New("stdout is not a terminal: pass -cols and -rows"))
	}

	ffmpegPath, err := findProgram(*ffmpegFlag)
	if err != nil {
		return failure(stderr, err)
	}
	ffprobePath, err := findProgram(*ffprobeFlag)
	if err != nil {
		return failure(stderr, err)
	}

	info, err := ffmpeg.Probe(ctx, ffprobePath, input)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		return failure(stderr, err)
	}

	stats, err := player.Run(ctx, player.Options{
		Input: input, Renderer: renderer, Info: info,
		Cols: cols, Rows: rows,
		FPS: *fpsFlag, Start: *startFlag, Loop: *loopFlag, MaxFrames: *framesFlag,
		FFmpeg: ffmpegPath, Out: stdout, Screen: screen,
	})
	if *statsFlag {
		fmt.Fprintf(stderr, "mode %s, %dx%d px at %.2f fps: %d frames shown, %d dropped\n",
			mode, stats.Width, stats.Height, stats.FPS, stats.Shown, stats.Dropped)
	}
	if err != nil {
		return failure(stderr, err)
	}
	return 0
}

// pick returns the user's value, capped at limit, or limit when unset.
func pick(want, limit int) int {
	if want <= 0 || want > limit {
		return limit
	}
	return want
}

func findProgram(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s not found: install FFmpeg (https://ffmpeg.org/download.html) or point -%s at it", name, name)
	}
	return path, nil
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
