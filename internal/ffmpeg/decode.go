package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Options says what to decode.
type Options struct {
	// Path is the ffmpeg program.
	Path string
	// Input is what to decode.
	Input Input
	// Start is the position to start from, in seconds.
	Start float64
	// FPS is the frame rate of the output.
	FPS float64
	// Width and Height are the pixel size of each output frame.
	Width, Height int
	// Fill scales the picture until it covers Width x Height and crops the
	// overflow, instead of stretching it to the new shape.
	Fill bool
}

// filter is the video filter chain that produces the frames asked for.
func (o Options) filter() string {
	scale := fmt.Sprintf("scale=%d:%d:flags=area", o.Width, o.Height)
	if o.Fill {
		scale = fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase:flags=area,crop=%d:%d",
			o.Width, o.Height, o.Width, o.Height)
	}
	return "fps=" + formatFloat(o.FPS) + "," + scale
}

func (o Options) args() []string {
	a := []string{"-hide_banner", "-loglevel", "warning", "-nostdin"}
	if o.Start > 0 {
		a = append(a, "-ss", formatFloat(o.Start))
	}
	a = append(a, o.Input.args()...)
	return append(a,
		"-map", "0:v:0",
		"-vf", o.filter(),
		"-f", "rawvideo", "-pix_fmt", "rgb24",
		"pipe:1")
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Decoder streams raw RGB24 frames, Width*Height*3 bytes each, back to back.
type Decoder struct {
	cmd    *exec.Cmd
	ctx    context.Context
	cancel context.CancelFunc
	stdout io.Reader
	stderr *head
}

// Start launches ffmpeg. Read the frames from the Decoder, then call Wait.
func Start(ctx context.Context, o Options) (*Decoder, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, o.Path, o.args()...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}
	stderr := &head{max: 4096}
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("start ffmpeg: %w", err)
	}
	return &Decoder{cmd: cmd, ctx: ctx, cancel: cancel, stdout: stdout, stderr: stderr}, nil
}

// Read reads frame bytes.
func (d *Decoder) Read(p []byte) (int, error) { return d.stdout.Read(p) }

// Log returns the start of what ffmpeg wrote to its error stream. Read it
// after Wait: ffmpeg can end cleanly yet say why it produced nothing, such as a
// failed seek.
func (d *Decoder) Log() string { return strings.TrimSpace(d.stderr.String()) }

// Kill stops ffmpeg. It is safe to call more than once, from any goroutine.
func (d *Decoder) Kill() { d.cancel() }

// Wait reaps ffmpeg and must be called exactly once, after the last Read. It
// returns ffmpeg's own error message when ffmpeg failed, and nil when ffmpeg
// finished or was stopped with Kill.
func (d *Decoder) Wait() error {
	err := d.cmd.Wait()
	killed := d.ctx.Err() != nil
	d.cancel()
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	if killed && errors.As(err, &ee) && ee.ExitCode() == -1 {
		return nil
	}
	if msg := strings.TrimSpace(d.stderr.String()); msg != "" {
		return fmt.Errorf("ffmpeg: %s", msg)
	}
	return fmt.Errorf("ffmpeg: %w", err)
}

// head keeps the first max bytes written to it. ffmpeg's first error lines
// say what went wrong; what follows is usually noise.
type head struct {
	buf bytes.Buffer
	max int
}

func (h *head) Write(p []byte) (int, error) {
	if room := h.max - h.buf.Len(); room > 0 {
		h.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (h *head) String() string { return h.buf.String() }
