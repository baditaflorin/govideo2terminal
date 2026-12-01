// Package player runs ffmpeg and paces the decoded frames onto a terminal,
// while the viewer changes how they are shown.
package player

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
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

	enterScreen = "\x1b[?1049h\x1b[?25l\x1b[2J"
	leaveScreen = "\x1b[0m\x1b[?25h\x1b[?1049l"
	clearScreen = "\x1b[2J"

	// A window being resized sends a burst of size changes; wait for it to
	// settle before redrawing.
	resizeSettle = 150 * time.Millisecond
	seekStep     = 10.0
)

var (
	// toastFor is how long a message stays in the status line.
	toastFor = 2500 * time.Millisecond

	// scaleLadder is the sizes the picture steps through, in percent of the
	// terminal.
	scaleLadder = []int{25, 33, 50, 67, 75, 100}
	// qualityLadder is the video heights the quality keys step through.
	qualityLadder = []int{144, 240, 360, 480, 720, 1080}
)

// Source is a video that can be played.
type Source struct {
	Input ffmpeg.Input
	Info  ffmpeg.Info
	// Title is shown in the status line.
	Title string
}

// Settings are the things the viewer can change while the video plays.
type Settings struct {
	// Mode is how the picture is drawn.
	Mode render.Mode
	// Fit is how the picture is placed in its space. Empty means FitContain.
	Fit render.Fit
	// Scale is the share of the terminal the picture may use, in percent
	// (1 to 100). Zero means 100.
	Scale int
	// Fullscreen hides the status line and uses the whole terminal.
	Fullscreen bool
	// MaxHeight is the tallest video, in pixels, to fetch for a source that
	// can be reopened. Zero means 480.
	MaxHeight int
}

// Decoder is a running ffmpeg that delivers frames.
type Decoder interface {
	io.Reader
	Kill()
	Wait() error
	Log() string
}

// Options configures a playback.
type Options struct {
	Source Source
	// Reopen finds the same video again at another quality, for sources that
	// have several. Nil means the video has one quality.
	Reopen   func(ctx context.Context, maxHeight int) (Source, error)
	Settings Settings
	// Modes are the modes the mode key steps through. Empty means the text
	// modes.
	Modes []render.Mode
	// Cols and Rows are the size of the terminal, or of the space to fill when
	// the output is not a terminal.
	Cols, Rows int
	// TermSize reads the terminal's size again after a resize. Nil means it
	// never changes.
	TermSize func() (cols, rows int, err error)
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
	// Screen switches to the alternate screen, hides the cursor, centres the
	// picture and shows the status line, and puts everything back when
	// playback ends. Set it when Out is a terminal.
	Screen bool
	// Actions delivers what the viewer asks for. Nil means nothing.
	Actions <-chan Action
	// StartDecoder starts ffmpeg. Nil runs the real one; tests supply a fake.
	StartDecoder func(ctx context.Context, o ffmpeg.Options) (Decoder, error)
}

// Stats counts the frames of a playback.
type Stats struct {
	// Shown frames were drawn. Dropped frames were skipped to catch up with
	// the clock because the terminal could not keep the pace.
	Shown, Dropped int
	// FPS is the rate the video was played at.
	FPS float64
	// Width and Height are the pixel size of each decoded frame at the end.
	Width, Height int
}

// Run plays the video until it ends, MaxFrames is reached, the viewer quits or
// ctx is done. Stopping any of those ways is not an error.
func Run(ctx context.Context, o Options) (Stats, error) {
	p, err := newPlayer(o)
	if err != nil {
		return Stats{}, err
	}
	return p.run(ctx)
}

// geometry is where the picture goes and what ffmpeg must produce for it.
type geometry struct {
	// cw and ch are the picture's size in cells; w and h in pixels.
	cw, ch, w, h int
	// row0 and col0 are the top-left cell, counting from 1.
	row0, col0 int
	// fill makes ffmpeg crop to the shape instead of stretching.
	fill bool
}

type outcome int

const (
	ended   outcome = iota // the video ran out
	restart                // a setting changed: start ffmpeg again from the current position
	quit                   // the viewer, ctx or the frame limit stopped playback
)

type verdict int

const (
	carryOn verdict = iota
	restartPass
	quitPlayback
)

type player struct {
	o   Options
	st  Settings
	src Source
	r   render.Renderer

	cols, rows int
	fps        float64
	g          geometry
	// pos is the video position, in seconds, at which the current decoder
	// started; position() adds what has played since.
	pos float64
	pc  pacer

	start func(ctx context.Context, o ffmpeg.Options) (Decoder, error)
	free  chan []byte

	// A frame that arrived early waits here until it is due.
	pending    []byte
	pendingDue time.Time
	due        *time.Timer
	resizeT    *time.Timer

	paused    bool
	pausedAt  time.Time
	drewSince bool // a frame has been drawn since the decoder started
	last      []byte

	toast        string
	toastUntil   time.Time
	toastStarted bool // the toast's time runs from the first frame drawn after it was set
	barDrawn     bool
	clearNext    bool // the next frame is drawn on a cleared screen

	wantHeight int // a quality change waiting for the decoder to stop

	shown, dropped, total int
	buf                   []byte
	now                   func() time.Time
}

func newPlayer(o Options) (*player, error) {
	st := o.Settings
	if st.Scale <= 0 || st.Scale > 100 {
		st.Scale = 100
	}
	if st.Fit == "" {
		st.Fit = render.FitContain
	}
	if st.MaxHeight <= 0 {
		st.MaxHeight = 480
	}
	r, err := render.New(st.Mode)
	if err != nil {
		return nil, err
	}
	fps := o.FPS
	if fps <= 0 {
		fps = o.Source.Info.FPS
		if fps <= 0 {
			fps = 24
		}
		fps = min(fps, MaxFPS)
	}
	p := &player{
		o: o, st: st, src: o.Source, r: r,
		cols: o.Cols, rows: o.Rows, fps: fps,
		pc:    pacer{interval: time.Duration(float64(time.Second) / fps)},
		start: o.StartDecoder,
		now:   time.Now,
	}
	if p.start == nil {
		p.start = func(ctx context.Context, fo ffmpeg.Options) (Decoder, error) {
			d, err := ffmpeg.Start(ctx, fo)
			if err != nil {
				return nil, err
			}
			return d, nil
		}
	}
	return p, nil
}

func (p *player) run(ctx context.Context) (Stats, error) {
	if p.o.Screen {
		io.WriteString(p.o.Out, enterScreen)
	}
	defer p.leave()

	p.g = p.layout()
	p.pos = p.o.Start
	for {
		res, err := p.pass(ctx)
		if err != nil {
			return p.stats(), err
		}
		switch res {
		case quit:
			return p.stats(), nil
		case ended:
			if !p.o.Loop || ctx.Err() != nil {
				return p.stats(), nil
			}
			p.pos = p.o.Start
		case restart:
			if p.wantHeight != 0 {
				p.reopen(ctx)
			}
			if ctx.Err() != nil {
				return p.stats(), nil
			}
		}
		// The new decoder may take a moment to produce a frame, longer for a
		// stream over the network. Until it does, the old picture stays; the
		// screen is cleared in the same write as the first new frame, so there
		// is never a blank gap. The status line says what is going on meanwhile.
		p.clearNext = true
		p.drawStatus()
	}
}

func (p *player) stats() Stats {
	return Stats{Shown: p.shown, Dropped: p.dropped, FPS: p.fps, Width: p.g.w, Height: p.g.h}
}

// leave puts the terminal back, whatever way playback ended.
func (p *player) leave() {
	out := p.r.Finish(nil)
	if p.o.Screen {
		out = append(out, leaveScreen...)
	}
	if len(out) > 0 {
		p.o.Out.Write(out)
	}
}

// layout works out the picture's geometry from the terminal size and the
// current settings.
func (p *player) layout() geometry {
	// The status line takes the last row unless the viewer asked for full
	// screen; some renderers need a row free too.
	bar := 0
	if p.o.Screen && !p.st.Fullscreen {
		bar = 1
	}
	region := max(1, p.rows-max(bar, p.r.Spare()))
	share := func(n int) int { return max(1, n*p.st.Scale/100) }

	cw, ch := render.Layout(p.st.Fit, p.src.Info.Width, p.src.Info.Height, share(p.cols), share(region))
	w, h := p.r.PixelSize(cw, ch)
	g := geometry{cw: cw, ch: ch, w: w, h: h, row0: 1, col0: 1, fill: p.st.Fit == render.FitCover}
	if p.o.Screen {
		g.col0 = (p.cols-cw)/2 + 1
		g.row0 = (region-ch)/2 + 1
	}
	return g
}

// position is how far into the video playback has got, in seconds.
func (p *player) position() float64 { return p.pos + float64(p.pc.index)/p.fps }

// pass runs one decoder, from p.pos until the video ends, a setting that
// needs a new decoder changes, or playback is stopped.
func (p *player) pass(ctx context.Context) (outcome, error) {
	g := p.g
	pctx, cancel := context.WithCancel(ctx)
	defer cancel()

	dec, err := p.start(pctx, ffmpeg.Options{
		Path: p.o.FFmpeg, Input: p.src.Input, Start: p.pos, FPS: p.fps,
		Width: g.w, Height: g.h, Fill: g.fill,
	})
	if err != nil {
		return quit, err
	}

	// Three frame buffers circulate: one being read, one waiting in frames,
	// one being drawn.
	size := g.w * g.h * 3
	frames := make(chan []byte, 1)
	p.free = make(chan []byte, 3)
	for i := 0; i < 3; i++ {
		p.free <- make([]byte, size)
	}
	readDone := make(chan error, 1)
	go readFrames(pctx, dec, size, frames, p.free, readDone)

	p.pc.reset()
	p.pending = nil
	p.stopDue()
	p.drewSince = false

	n := 0
	res := quit
	var runErr error
loop:
	for {
		in := frames
		if p.pending != nil || (p.paused && p.drewSince) {
			in = nil // hold the next frame back: one is waiting, or playback is paused
		}
		select {
		case <-ctx.Done():
			break loop
		case a := <-p.o.Actions:
			v, err := p.handle(a)
			if err != nil {
				runErr = err
				break loop
			}
			if v == restartPass {
				res = restart
			}
			if v != carryOn {
				break loop
			}
		case <-p.resizeC():
			v, err := p.resized()
			if err != nil {
				runErr = err
				break loop
			}
			if v == restartPass {
				res = restart
			}
			if v != carryOn {
				break loop
			}
		case <-p.dueC():
			buf := p.pending
			p.pending = nil
			p.stopDue()
			err := p.show(buf)
			p.release(buf)
			if err != nil {
				runErr = err
				break loop
			}
			if p.limitReached() {
				break loop
			}
		case buf, ok := <-in:
			if !ok {
				res = ended
				break loop
			}
			n++
			stop, err := p.accept(buf)
			if err != nil {
				runErr = err
				break loop
			}
			if stop {
				break loop
			}
		}
	}

	if res != ended {
		cancel() // stop ffmpeg now; there is no need to wait for it
	}
	readErr := <-readDone
	waitErr := dec.Wait()

	switch {
	case runErr != nil:
		return quit, runErr
	case res != ended:
		return res, nil
	case readErr != nil:
		return quit, readErr
	case waitErr != nil:
		return quit, waitErr
	case n == 0 && p.total == 0:
		// Also stops a looped video from restarting ffmpeg forever.
		if log := dec.Log(); log != "" {
			return quit, fmt.Errorf("ffmpeg produced no frames: %s", log)
		}
		return quit, errors.New("ffmpeg produced no frames (is -start past the end of the video?)")
	}
	return ended, nil
}

// readFrames reads whole frames from r into buffers taken from free and sends
// them on frames. It reports how it ended on done, once, and closes frames.
// Running out of data is not an error.
func readFrames(ctx context.Context, r io.Reader, size int, frames chan<- []byte, free <-chan []byte, done chan<- error) {
	defer close(frames)
	br := bufio.NewReaderSize(r, size)
	for {
		var buf []byte
		select {
		case buf = <-free:
		case <-ctx.Done():
			done <- nil
			return
		}
		if _, err := io.ReadFull(br, buf); err != nil {
			if ctx.Err() != nil || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				err = nil
			}
			done <- err
			return
		}
		select {
		case frames <- buf:
		case <-ctx.Done():
			done <- nil
			return
		}
	}
}

func (p *player) release(buf []byte) { p.free <- buf }

func (p *player) limitReached() bool { return p.o.MaxFrames > 0 && p.total >= p.o.MaxFrames }

// accept deals with a freshly decoded frame: it draws it, holds it until it is
// due, or drops it. It reports whether playback should stop.
func (p *player) accept(buf []byte) (stop bool, err error) {
	if p.paused {
		// A frame that arrives while paused is the preview that follows a
		// restart. Show it at once and stay paused.
		p.pc.skip()
		err = p.show(buf)
		p.release(buf)
		return err == nil && p.limitReached(), err
	}
	now := p.now()
	due, drop := p.pc.next(now)
	switch {
	case drop:
		p.dropped++
		p.total++
		p.release(buf)
		return p.limitReached(), nil
	case due.After(now):
		p.pending, p.pendingDue = buf, due
		p.armDue(due.Sub(now))
		return false, nil
	}
	err = p.show(buf)
	p.release(buf)
	return err == nil && p.limitReached(), err
}

func (p *player) show(frame []byte) error {
	p.last = append(p.last[:0], frame...)
	p.shown++
	p.total++
	p.drewSince = true
	return p.draw(frame)
}

// draw writes one frame, with the status line if it is showing, in a single
// write.
func (p *player) draw(frame []byte) error {
	b := append(p.buf[:0], syncBegin...)
	if p.clearNext && p.o.Screen {
		// Clearing and drawing in one write: no blank screen in between.
		b = append(b, clearScreen...)
		p.barDrawn = false
	}
	p.clearNext = false
	if p.toast != "" && !p.toastStarted {
		p.toastUntil = p.now().Add(toastFor)
		p.toastStarted = true
	}
	if p.o.Screen && (p.g.row0 != 1 || p.g.col0 != 1) {
		b = fmt.Appendf(b, "\x1b[%d;%dH", p.g.row0, p.g.col0)
	} else {
		b = append(b, "\x1b[H"...)
	}
	b = p.r.Append(b, frame, p.g.w, p.g.h, p.g.col0)
	b = p.appendBar(b)
	b = append(b, syncEnd...)
	p.buf = b
	_, err := p.o.Out.Write(b)
	return err
}

// drawStatus redraws the status line alone.
func (p *player) drawStatus() error {
	b := p.appendBar(nil)
	if len(b) == 0 {
		return nil
	}
	_, err := p.o.Out.Write(b)
	return err
}

// redraw shows the last frame again, for a change that needs no new decoder.
func (p *player) redraw() error {
	if len(p.last) != p.g.w*p.g.h*3 {
		return p.drawStatus()
	}
	return p.draw(p.last)
}

// appendBar appends the status line, or the clearing of it. The line shows
// unless the viewer is in full screen; in full screen it still appears for a
// moment after a key press, and while paused.
func (p *player) appendBar(b []byte) []byte {
	if !p.o.Screen {
		return b
	}
	row := strconv.Itoa(p.rows)
	if p.st.Fullscreen && !p.paused && !p.toastActive() {
		if p.barDrawn {
			p.barDrawn = false
			b = append(b, "\x1b["+row+";1H\x1b[2K"...)
		}
		return b
	}
	info := barInfo{
		Paused: p.paused, Title: p.src.Title,
		Pos: p.position(), Duration: p.src.Info.Duration,
		Mode: p.st.Mode, Cols: p.g.cw, Rows: p.g.ch, Fit: p.st.Fit, Scale: p.st.Scale,
		SrcHeight: p.src.Info.Height,
	}
	if p.toastActive() {
		info.Toast = p.toast
	}
	p.barDrawn = true
	b = append(b, "\x1b["+row+";1H\x1b[7m"...)
	b = append(b, renderBar(info, p.cols)...)
	return append(b, "\x1b[0m"...)
}

func (p *player) say(msg string) {
	p.toast = msg
	p.toastUntil = p.now().Add(toastFor)
	// A change that restarts ffmpeg can take seconds before its first frame,
	// longer than the message would last; draw() restarts the clock when a frame
	// finally appears, so the viewer sees the message with the new picture.
	p.toastStarted = false
}

func (p *player) toastActive() bool { return p.toast != "" && p.now().Before(p.toastUntil) }

// handle carries out one thing the viewer asked for.
func (p *player) handle(a Action) (verdict, error) {
	switch a {
	case Quit:
		return quitPlayback, nil

	case Pause:
		if p.paused {
			p.resume()
		} else {
			p.paused = true
			p.pausedAt = p.now()
			p.stopDue()
		}
		return carryOn, p.redraw()

	case Fullscreen:
		p.st.Fullscreen = !p.st.Fullscreen
		if p.st.Fullscreen {
			p.say("full screen: on (press f to leave)")
		} else {
			p.say("full screen: off")
		}
		return p.relayout()

	case CycleFit:
		p.st.Fit = nextFit(p.st.Fit)
		p.say("fit: " + string(p.st.Fit) + " (" + fitHelp[p.st.Fit] + ")")
		return p.relayout()

	case CycleMode:
		mode := p.nextMode()
		r, err := render.New(mode)
		if err != nil {
			p.say("mode: " + err.Error())
			return carryOn, p.drawStatus()
		}
		p.o.Out.Write(p.r.Finish(nil)) // remove what the old mode left on screen
		p.r, p.st.Mode = r, mode
		p.say("mode: " + string(mode))
		return p.relayout()

	case Bigger:
		s, ok := nextAbove(scaleLadder, p.st.Scale)
		if !ok {
			p.say("size: already as big as it gets")
			return carryOn, p.drawStatus()
		}
		p.st.Scale = s
		p.say(fmt.Sprintf("size: %d%%", s))
		return p.relayout()

	case Smaller:
		s, ok := nextBelow(scaleLadder, p.st.Scale)
		if !ok {
			p.say("size: already as small as it gets")
			return carryOn, p.drawStatus()
		}
		p.st.Scale = s
		p.say(fmt.Sprintf("size: %d%%", s))
		return p.relayout()

	case QualityUp, QualityDown:
		if p.o.Reopen == nil {
			p.say("quality: this video has only one quality")
			return carryOn, p.drawStatus()
		}
		step, end := nextAbove, "highest"
		if a == QualityDown {
			step, end = nextBelow, "lowest"
		}
		h, found := step(qualityLadder, p.st.MaxHeight)
		if !found {
			p.say("quality: already at the " + end + " step")
			return carryOn, p.drawStatus()
		}
		p.wantHeight = h
		p.pos = p.position()
		return restartPass, nil

	case SeekBack, SeekForward:
		step := seekStep
		if a == SeekBack {
			step = -step
		}
		to := p.position() + step
		if dur := p.src.Info.Duration; dur > 0 {
			to = min(to, max(dur-1, 0))
		}
		p.pos = max(to, 0)
		p.say("seek: " + formatClock(p.pos))
		return restartPass, nil

	case Resize:
		p.armResize()
	}
	return carryOn, nil
}

func (p *player) resume() {
	slept := p.now().Sub(p.pausedAt)
	p.paused = false
	p.pc.shift(slept)
	if p.pending != nil {
		p.pendingDue = p.pendingDue.Add(slept)
		p.armDue(p.pendingDue.Sub(p.now()))
	}
}

// relayout applies the current settings. A new decoder is needed only when the
// frames ffmpeg must produce have changed; otherwise the picture is just drawn
// again in its new place.
func (p *player) relayout() (verdict, error) {
	g := p.layout()
	if g.w == p.g.w && g.h == p.g.h && g.fill == p.g.fill {
		p.g = g
		// The picture moves: clear the old one in the same write that draws it.
		p.clearNext = true
		return carryOn, p.redraw()
	}
	p.pos = p.position()
	p.g = g
	return restartPass, nil
}

// resized reads the terminal's new size once the window has stopped changing.
func (p *player) resized() (verdict, error) {
	p.stopResize()
	if p.o.TermSize == nil {
		return carryOn, nil
	}
	cols, rows, err := p.o.TermSize()
	if err != nil || cols < 1 || rows < 1 || (cols == p.cols && rows == p.rows) {
		return carryOn, nil
	}
	p.cols, p.rows = cols, rows
	return p.relayout()
}

// reopen fetches the video again at the quality the viewer asked for. If that
// fails, playback goes on with the old source.
func (p *player) reopen(ctx context.Context) {
	h := p.wantHeight
	p.wantHeight = 0
	p.say(fmt.Sprintf("quality: loading up to %dp ...", h))
	p.drawStatus()
	src, err := p.o.Reopen(ctx, h)
	if err != nil {
		if ctx.Err() == nil {
			p.say("quality change failed: " + oneLine(err.Error()))
		}
		return
	}
	if src.Title == "" {
		src.Title = p.src.Title
	}
	p.src, p.st.MaxHeight = src, h
	p.g = p.layout()
	p.say(fmt.Sprintf("quality: up to %dp (this video: %dp)", h, src.Info.Height))
}

func (p *player) nextMode() render.Mode {
	modes := p.o.Modes
	if len(modes) == 0 {
		modes = render.TextModes
	}
	for i, m := range modes {
		if m == p.st.Mode {
			return modes[(i+1)%len(modes)]
		}
	}
	return modes[0]
}

var fitHelp = map[render.Fit]string{
	render.FitContain: "whole picture",
	render.FitCover:   "fills the space, crops the edges",
	render.FitStretch: "fills the space, distorts",
}

func nextFit(f render.Fit) render.Fit {
	for i, v := range render.Fits {
		if v == f {
			return render.Fits[(i+1)%len(render.Fits)]
		}
	}
	return render.Fits[0]
}

// nextAbove returns the smallest step above cur.
func nextAbove(ladder []int, cur int) (int, bool) {
	for _, v := range ladder {
		if v > cur {
			return v, true
		}
	}
	return 0, false
}

// nextBelow returns the largest step below cur.
func nextBelow(ladder []int, cur int) (int, bool) {
	for i := len(ladder) - 1; i >= 0; i-- {
		if ladder[i] < cur {
			return ladder[i], true
		}
	}
	return 0, false
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (p *player) armDue(wait time.Duration) {
	p.stopDue()
	p.due = time.NewTimer(max(wait, 0))
}

func (p *player) stopDue() {
	if p.due != nil {
		p.due.Stop()
		p.due = nil
	}
}

func (p *player) dueC() <-chan time.Time {
	if p.due == nil || p.paused {
		return nil
	}
	return p.due.C
}

func (p *player) armResize() {
	if p.resizeT == nil {
		p.resizeT = time.NewTimer(resizeSettle)
		return
	}
	p.resizeT.Reset(resizeSettle)
}

func (p *player) stopResize() {
	if p.resizeT != nil {
		p.resizeT.Stop()
		p.resizeT = nil
	}
}

func (p *player) resizeC() <-chan time.Time {
	if p.resizeT == nil {
		return nil
	}
	return p.resizeT.C
}
