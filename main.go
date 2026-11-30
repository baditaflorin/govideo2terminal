// Command govideo2terminal plays a video in the terminal.
//
// It decodes with ffmpeg and draws each frame as coloured half-block
// characters, plain ASCII, or an inline image (iTerm2 and kitty protocols).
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
	"regexp"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/baditaflorin/govideo2terminal/internal/ffmpeg"
	"github.com/baditaflorin/govideo2terminal/internal/player"
	"github.com/baditaflorin/govideo2terminal/internal/render"
	"github.com/baditaflorin/govideo2terminal/internal/resolve"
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
		ytdlpFlag   = fs.String("ytdlp", "yt-dlp", "yt-dlp program, used for YouTube and other web page links")
		resolveFlag = fs.Bool("resolve", false, "find the video with yt-dlp even when the link is not YouTube (any site yt-dlp supports)")
		heightFlag  = fs.Int("max-height", 480, "tallest video, in pixels, to fetch through yt-dlp")
		agentFlag   = fs.String("user-agent", "", "User-Agent for web requests (default: govideo2terminal's own; yt-dlp's for links it resolves)")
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
	if *heightFlag < 1 {
		return usageError(stderr, errors.New("-max-height must be at least 1"))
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
	agent := cmp.Or(*agentFlag, defaultUserAgent())
	in := ffmpeg.Input{Location: input, UserAgent: agent}
	var title string
	// A stream URL found by yt-dlp is signed for this connection and can carry
	// the user's address, so errors about it must not repeat it.
	scrub := func(err error) error { return err }
	if *resolveFlag || resolve.IsYouTube(input) {
		ytdlpPath, err := findProgram(*ytdlpFlag, "ytdlp",
			"needed for YouTube and other web page links; install it (brew install yt-dlp or pipx install yt-dlp)")
		if err != nil {
			return failure(stderr, err)
		}
		found, err := resolve.Resolve(ctx, ytdlpPath, input, *heightFlag)
		if err != nil {
			if ctx.Err() != nil {
				return 0
			}
			return failure(stderr, err)
		}
		title = found.Title
		in = ffmpeg.Input{Location: found.URL, Headers: found.Headers, UserAgent: agent, NetworkOnly: true}
		if *agentFlag != "" {
			// The user's agent replaces yt-dlp's.
			in.Headers = withoutHeader(found.Headers, "User-Agent")
		}
		scrub = scrubURLs
	}

	info, err := probe(ctx, ffprobePath, in)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		return failure(stderr, scrub(err))
	}

	stats, err := player.Run(ctx, player.Options{
		Input: in, Renderer: renderer, Info: info,
		Cols: cols, Rows: rows,
		FPS: *fpsFlag, Start: *startFlag, Loop: *loopFlag, MaxFrames: *framesFlag,
		FFmpeg: ffmpegPath, Out: stdout, Screen: screen,
	})
	if *statsFlag {
		if title != "" {
			fmt.Fprintf(stderr, "video: %s (%dx%d source)\n", title, info.Width, info.Height)
		}
		fmt.Fprintf(stderr, "mode %s, %dx%d px at %.2f fps: %d frames shown, %d dropped\n",
			mode, stats.Width, stats.Height, stats.FPS, stats.Shown, stats.Dropped)
	}
	if err != nil {
		return failure(stderr, scrub(err))
	}
	return 0
}

// YouTube answers 403 to a stream URL for the first second or two after yt-dlp
// hands it over (measured: two refusals, then 206 from about 2.4 s on, every
// time). A resolved stream is therefore probed again a few times before the
// refusal is believed. A URL the user typed is not retried: its 403 is real.
var (
	forbiddenRetries = 5
	forbiddenDelay   = 1500 * time.Millisecond
)

func probe(ctx context.Context, ffprobe string, in ffmpeg.Input) (ffmpeg.Info, error) {
	info, err := ffmpeg.Probe(ctx, ffprobe, in)
	for try := 0; err != nil && in.NetworkOnly && try < forbiddenRetries &&
		strings.Contains(err.Error(), "403 Forbidden"); try++ {
		select {
		case <-ctx.Done():
			return info, err
		case <-time.After(forbiddenDelay):
		}
		info, err = ffmpeg.Probe(ctx, ffprobe, in)
	}
	return info, err
}

var urlPattern = regexp.MustCompile(`https?://[^\s"']+`)

// scrubURLs replaces every web address in err's message.
func scrubURLs(err error) error {
	return errors.New(urlPattern.ReplaceAllString(err.Error(), "<stream URL>"))
}

// withoutHeader returns a copy of headers without name, ignoring case.
func withoutHeader(headers map[string]string, name string) map[string]string {
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if !strings.EqualFold(k, name) {
			out[k] = v
		}
	}
	return out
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
