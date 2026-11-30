// Package player runs ffmpeg and paces the decoded frames onto a terminal.
package player

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/baditaflorin/govideo2terminal/internal/ffmpeg"
	"github.com/baditaflorin/govideo2terminal/internal/render"
)

// MaxFPS caps the frame rate when the caller does not ask for one: terminals
// cannot take much more.
const MaxFPS = 30

const (
	// Synchronized-output markers (DEC mode 2026) make supporting terminals
	// show a frame all at once. Others ignore them.
	syncBegin = "\x1b[?2026h"
	syncEnd   = "\x1b[?2026l"
	home      = "\x1b[H"

	enterScreen = "\x1b[?1049h\x1b[?25l\x1b[2J"
	leaveScreen = "\x1b[0m\x1b[?25h\x1b[?1049l"
)

// Options configures a playback.
type Options struct {
	Input    ffmpeg.Input
	Renderer render.Renderer
	Info     ffmpeg.Info
	// Cols and Rows are the cells the picture may use.
	Cols, Rows int
	// FPS is the playback rate; 0 means the source rate, capped at MaxFPS.
	FPS float64
	// Start is the position to start from, in seconds.
	Start float64
	// Loop restarts the video when it ends.
	Loop bool
	// MaxFrames stops playback after that many frames; 0 plays everything.
	MaxFrames int
	// FFmpeg is the ffmpeg program.
	FFmpeg string
	Out    io.Writer
	// Screen switches to the alternate screen and hides the cursor, and puts
	// both back when playback ends. Set it when Out is a terminal.
	Screen bool
}

// Stats counts the frames of a playback.
type Stats struct {
	// Shown frames were drawn. Dropped frames were skipped to catch up with
	// the clock because the terminal could not keep the pace.
	Shown, Dropped int
	// FPS is the rate the video was played at.
	FPS float64
	// Width and Height are the pixel size of each decoded frame.
	Width, Height int
}

// Run plays the video until it ends, MaxFrames is reached or ctx is done.
// Stopping through ctx is not an error.
func Run(ctx context.Context, o Options) (Stats, error) {
	fps := o.FPS
	if fps <= 0 {
		fps = o.Info.FPS
		if fps <= 0 {
			fps = 24
		}
		fps = min(fps, MaxFPS)
	}
	w, h := o.Renderer.FrameSize(o.Info.Width, o.Info.Height, o.Cols, o.Rows)
	p := newPlayer(o.Out, o.Renderer, w, h, fps)
	p.limit = o.MaxFrames
	stats := func() Stats {
		return Stats{Shown: p.shown, Dropped: p.dropped, FPS: fps, Width: w, Height: h}
	}

	if o.Screen {
		io.WriteString(o.Out, enterScreen)
	}
	// Leave the screen however playback ends, with whatever the renderer
	// needs to clean up first.
	defer func() {
		out := o.Renderer.Finish(nil)
		if o.Screen {
			out = append(out, leaveScreen...)
		}
		if len(out) > 0 {
			o.Out.Write(out)
		}
	}()

	for {
		dec, err := ffmpeg.Start(ctx, ffmpeg.Options{
			Path: o.FFmpeg, Input: o.Input, Start: o.Start, FPS: fps, Width: w, Height: h,
		})
		if err != nil {
			return stats(), err
		}
		stop := context.AfterFunc(ctx, dec.Kill)
		n, eof, err := p.stream(ctx, dec)
		stop()
		if !eof {
			// Stopped early: do not wait for ffmpeg to finish on its own.
			dec.Kill()
		}
		werr := dec.Wait()
		if err != nil {
			return stats(), err
		}
		if eof && werr != nil {
			return stats(), werr
		}
		if eof && n == 0 {
			// Also stops a looped video from restarting ffmpeg forever.
			if log := dec.Log(); log != "" {
				return stats(), fmt.Errorf("ffmpeg produced no frames: %s", log)
			}
			return stats(), errors.New("ffmpeg produced no frames (is -start past the end of the video?)")
		}
		if !eof || ctx.Err() != nil || !o.Loop {
			return stats(), nil
		}
	}
}

// player draws frames at a fixed rate and drops the ones it cannot keep up with.
type player struct {
	out      io.Writer
	r        render.Renderer
	w, h     int
	interval time.Duration
	limit    int

	frame []byte
	buf   []byte

	// The timeline spans every pass of a looped video: frame index i is due
	// at start + i*interval.
	start time.Time
	index int

	shown, dropped int

	now   func() time.Time
	sleep func(context.Context, time.Duration)
}

func newPlayer(out io.Writer, r render.Renderer, w, h int, fps float64) *player {
	return &player{
		out: out, r: r, w: w, h: h,
		interval: time.Duration(float64(time.Second) / fps),
		frame:    make([]byte, w*h*3),
		now:      time.Now,
		sleep:    sleepContext,
	}
}

func sleepContext(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// stream draws every frame r delivers. It returns how many frames it read and
// whether r ended by itself (eof), as opposed to playback being stopped by
// ctx or the frame limit.
func (p *player) stream(ctx context.Context, r io.Reader) (n int, eof bool, err error) {
	br := bufio.NewReaderSize(r, len(p.frame))
	for {
		if _, err := io.ReadFull(br, p.frame); err != nil {
			if ctx.Err() != nil {
				return n, false, nil
			}
			// A trailing partial frame means ffmpeg died mid-frame; the
			// caller reports ffmpeg's own error.
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return n, true, nil
			}
			return n, false, err
		}
		n++
		if ctx.Err() != nil {
			return n, false, nil
		}
		if err := p.handle(ctx); err != nil {
			return n, false, err
		}
		if p.limit > 0 && p.index >= p.limit {
			return n, false, nil
		}
	}
}

// handle waits until the current frame is due and draws it. A frame more than
// one interval late is dropped instead, so a slow terminal skips frames
// rather than falling further behind.
func (p *player) handle(ctx context.Context) error {
	i := p.index
	p.index++
	if p.start.IsZero() {
		p.start = p.now()
	}
	wait := p.start.Add(time.Duration(i) * p.interval).Sub(p.now())
	if wait < -p.interval {
		p.dropped++
		return nil
	}
	if wait > 0 {
		p.sleep(ctx, wait)
		if ctx.Err() != nil {
			return nil
		}
	}
	p.buf = append(p.buf[:0], syncBegin...)
	p.buf = append(p.buf, home...)
	p.buf = p.r.Append(p.buf, p.frame, p.w, p.h)
	p.buf = append(p.buf, syncEnd...)
	if _, err := p.out.Write(p.buf); err != nil {
		return err
	}
	p.shown++
	return nil
}
