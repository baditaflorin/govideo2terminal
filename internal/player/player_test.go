package player

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/baditaflorin/govideo2terminal/internal/ffmpeg"
	"github.com/baditaflorin/govideo2terminal/internal/render"
)

func infoFor(w, h int) ffmpeg.Info {
	return ffmpeg.Info{Width: w, Height: h, FPS: 24, Duration: 600}
}

// syncBuffer is a buffer the test can read while the player writes to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeFFmpeg stands in for ffmpeg: every decoder it starts delivers blank
// frames of the size asked for, and the options it was started with are kept.
type fakeFFmpeg struct {
	mu     sync.Mutex
	starts []ffmpeg.Options
	// frames is how many frames each decoder delivers; zero means forever.
	frames int
	// none makes decoders that deliver nothing at all.
	none bool
	// failWith makes the decoder end with this error from Wait.
	failWith error
	// delay is how long a decoder takes to deliver its first frame, like a
	// stream that has to be opened and sought over the network. Set it with
	// setDelay.
	delay time.Duration
}

func (f *fakeFFmpeg) setDelay(d time.Duration) {
	f.mu.Lock()
	f.delay = d
	f.mu.Unlock()
}

func (f *fakeFFmpeg) start(ctx context.Context, o ffmpeg.Options) (Decoder, error) {
	f.mu.Lock()
	f.starts = append(f.starts, o)
	delay := f.delay
	f.mu.Unlock()

	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		if f.none {
			return
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return
		}
		frame := make([]byte, o.Width*o.Height*3)
		for i := 0; f.frames == 0 || i < f.frames; i++ {
			if _, err := pw.Write(frame); err != nil {
				return
			}
		}
	}()
	go func() {
		<-ctx.Done()
		pr.Close()
	}()
	return &fakeDecoder{r: pr, err: f.failWith}, nil
}

func (f *fakeFFmpeg) started() []ffmpeg.Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ffmpeg.Options(nil), f.starts...)
}

type fakeDecoder struct {
	r   *io.PipeReader
	err error
}

func (d *fakeDecoder) Read(p []byte) (int, error) { return d.r.Read(p) }
func (d *fakeDecoder) Kill()                      { d.r.Close() }
func (d *fakeDecoder) Wait() error                { return d.err }
func (d *fakeDecoder) Log() string                { return "" }

// A harness runs a player in the background and lets the test press keys.
type harness struct {
	t       *testing.T
	out     *syncBuffer
	actions chan Action
	fake    *fakeFFmpeg
	done    chan runResult
	cancel  context.CancelFunc
}

type runResult struct {
	stats Stats
	err   error
}

// screenOptions are the options of a player on a terminal 200 columns wide and
// 24 rows tall, playing a 1920x1080 video. That terminal is short and wide, so
// the picture is limited by its height and every change of the rows shows.
func screenOptions() Options {
	return Options{
		Source:   Source{Title: "Test film", Info: infoFor(1920, 1080)},
		Settings: Settings{Mode: render.TrueColor},
		Cols:     200, Rows: 24, FPS: 200, Screen: true,
	}
}

func startPlayer(t *testing.T, o Options, fake *fakeFFmpeg) *harness {
	t.Helper()
	h := &harness{t: t, out: &syncBuffer{}, actions: make(chan Action, 16), fake: fake, done: make(chan runResult, 1)}
	o.Out, o.Actions, o.StartDecoder = h.out, h.actions, fake.start
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	t.Cleanup(cancel)
	go func() {
		stats, err := Run(ctx, o)
		h.done <- runResult{stats, err}
	}()
	return h
}

func (h *harness) send(a Action) {
	h.t.Helper()
	select {
	case h.actions <- a:
	case <-time.After(2 * time.Second):
		h.t.Fatalf("the player did not take %v", a)
	}
}

// waitStarts waits until at least n decoders have been started.
func (h *harness) waitStarts(n int) []ffmpeg.Options {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if s := h.fake.started(); len(s) >= n {
			return s
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("only %d decoders started, wanted %d", len(h.fake.started()), n)
	return nil
}

// waitOutput waits until the output contains s.
func (h *harness) waitOutput(s string) {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(h.out.String(), s) {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	h.t.Fatalf("the output never contained %q; it ends %q", s, tail(h.out.String(), 200))
}

// result waits for Run to return.
func (h *harness) result() runResult {
	h.t.Helper()
	select {
	case r := <-h.done:
		return r
	case <-time.After(3 * time.Second):
		h.t.Fatal("Run did not return")
		return runResult{}
	}
}

// quit presses q and waits for Run to return.
func (h *harness) quit() runResult {
	h.t.Helper()
	h.send(Quit)
	return h.result()
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

func TestPlaysAShortVideoToTheEnd(t *testing.T) {
	fake := &fakeFFmpeg{frames: 5}
	var out syncBuffer
	stats, err := Run(context.Background(), Options{
		Source:   Source{Info: infoFor(160, 90)},
		Settings: Settings{Mode: render.ASCII},
		Cols:     40, Rows: 12, FPS: 500, Out: &out, StartDecoder: fake.start,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Shown+stats.Dropped != 5 || stats.Shown < 1 {
		t.Errorf("shown %d, dropped %d; want 5 frames in all", stats.Shown, stats.Dropped)
	}
	s := out.String()
	if !strings.Contains(s, "\x1b[H") || strings.Contains(s, "\x1b[?1049h") || strings.Contains(s, "\x1b[7m") {
		t.Errorf("a pipe gets frames only, with no screen switching or status line: %.120q", s)
	}
	if got := fake.started(); len(got) != 1 || got[0].Width != 40 || got[0].Height != 11 {
		t.Errorf("decoders started: %+v; want one at 40x11", got)
	}
}

func TestStopsAtTheFrameLimit(t *testing.T) {
	fake := &fakeFFmpeg{}
	var out syncBuffer
	stats, err := Run(context.Background(), Options{
		Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: render.ASCII},
		Cols: 40, Rows: 12, FPS: 500, MaxFrames: 7, Out: &out, StartDecoder: fake.start,
	})
	if err != nil {
		t.Fatal(err)
	}
	if stats.Shown+stats.Dropped != 7 {
		t.Errorf("shown %d, dropped %d; want 7 in all", stats.Shown, stats.Dropped)
	}
}

func TestLoopStartsTheVideoAgain(t *testing.T) {
	fake := &fakeFFmpeg{frames: 3}
	var out syncBuffer
	_, err := Run(context.Background(), Options{
		Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: render.ASCII},
		Cols: 40, Rows: 12, FPS: 500, Loop: true, Start: 12, MaxFrames: 8, Out: &out, StartDecoder: fake.start,
	})
	if err != nil {
		t.Fatal(err)
	}
	starts := fake.started()
	if len(starts) < 3 {
		t.Fatalf("%d decoders for 8 frames of 3; want at least 3", len(starts))
	}
	for i, s := range starts {
		if s.Start != 12 {
			t.Errorf("pass %d started at %v; a loop goes back to the start position, 12", i, s.Start)
		}
	}
}

func TestAVideoWithNoFramesIsAnErrorEvenWhenLooping(t *testing.T) {
	for _, loop := range []bool{false, true} {
		fake := &fakeFFmpeg{none: true}
		var out syncBuffer
		_, err := Run(context.Background(), Options{
			Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: render.ASCII},
			Cols: 40, Rows: 12, FPS: 500, Loop: loop, Start: 999, Out: &out, StartDecoder: fake.start,
		})
		if err == nil || !strings.Contains(err.Error(), "no frames") {
			t.Errorf("loop=%v: error = %v; want one about no frames", loop, err)
		}
		if n := len(fake.started()); n != 1 {
			t.Errorf("loop=%v: ffmpeg was started %d times; an empty video must not spin", loop, n)
		}
	}
}

func TestFFmpegFailingMidwayIsReported(t *testing.T) {
	fake := &fakeFFmpeg{frames: 2, failWith: errors.New("ffmpeg: Invalid data found")}
	var out syncBuffer
	_, err := Run(context.Background(), Options{
		Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: render.ASCII},
		Cols: 40, Rows: 12, FPS: 500, Out: &out, StartDecoder: fake.start,
	})
	if err == nil || !strings.Contains(err.Error(), "Invalid data") {
		t.Errorf("error = %v; want ffmpeg's own", err)
	}
}

func TestAnUnknownModeIsRejectedAtOnce(t *testing.T) {
	_, err := Run(context.Background(), Options{
		Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: "sixel"},
		Cols: 40, Rows: 12, Out: &syncBuffer{}, StartDecoder: (&fakeFFmpeg{}).start,
	})
	if err == nil {
		t.Error("expected an error")
	}
}

func TestStartPositionAndFrameRateReachFFmpeg(t *testing.T) {
	fake := &fakeFFmpeg{frames: 1}
	var out syncBuffer
	_, err := Run(context.Background(), Options{
		Source: Source{Info: infoFor(160, 90)}, Settings: Settings{Mode: render.ASCII},
		Cols: 40, Rows: 12, FPS: 500, Start: 42, Out: &out, StartDecoder: fake.start,
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := fake.started()[0]; s.Start != 42 || s.FPS != 500 {
		t.Errorf("ffmpeg was started with %+v", s)
	}
}

func TestSourceFrameRateIsCappedUnlessAskedFor(t *testing.T) {
	fake := &fakeFFmpeg{frames: 1}
	src := Source{Info: ffmpeg.Info{Width: 160, Height: 90, FPS: 60}}
	if _, err := Run(context.Background(), Options{Source: src, Settings: Settings{Mode: render.ASCII},
		Cols: 40, Rows: 12, Out: &syncBuffer{}, StartDecoder: fake.start}); err != nil {
		t.Fatal(err)
	}
	if got := fake.started()[0].FPS; got != MaxFPS {
		t.Errorf("a 60 fps video played at %v; want the cap, %d", got, MaxFPS)
	}
}

func TestQuitStopsAndPutsTheTerminalBack(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitOutput("Test film")
	r := h.quit()
	if r.err != nil {
		t.Fatal(r.err)
	}
	out := h.out.String()
	if !strings.HasPrefix(out, "\x1b[?1049h\x1b[?25l") || !strings.HasSuffix(out, "\x1b[0m\x1b[?25h\x1b[?1049l") {
		t.Errorf("the terminal is not switched to the alternate screen and back: starts %.40q, ends %q", out, tail(out, 40))
	}
}

func TestPlaybackCentresThePictureAndShowsAStatusLine(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitOutput("Test film")
	h.quit()
	out := h.out.String()
	// 81 columns wide in 200: it starts in column 60.
	if !strings.Contains(out, "\x1b[1;60H") {
		t.Errorf("the picture is not centred: %.200q", out)
	}
	// The status line is on the last row, in reverse video.
	if !strings.Contains(out, "\x1b[24;1H\x1b[7m") {
		t.Errorf("no status line on row 24")
	}
	for _, want := range []string{"Test film", "truecolor 81x23", "space pause"} {
		if !strings.Contains(out, want) {
			t.Errorf("the status line lacks %q", want)
		}
	}
}

func TestFullscreenKeyGivesTheStatusRowToThePicture(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	before := h.waitStarts(1)[0]
	h.send(Fullscreen)
	after := h.waitStarts(2)[1]
	if after.Height <= before.Height || after.Width <= before.Width {
		t.Errorf("full screen did not make the picture bigger: %dx%d then %dx%d",
			before.Width, before.Height, after.Width, after.Height)
	}
	h.waitOutput("full screen: on")
	h.quit()
}

func TestFullscreenKeyOnAGridThatDoesNotChangeJustRedraws(t *testing.T) {
	// A 16:9 picture in 80 columns is limited by the width, so the extra row
	// changes nothing for ffmpeg; the picture is only drawn again.
	o := screenOptions()
	o.Cols, o.Rows = 80, 24
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Fullscreen)
	h.waitOutput("full screen: on")
	if n := len(h.fake.started()); n != 1 {
		t.Errorf("%d decoders started; the same frames would do", n)
	}
	h.quit()
	// Switching to the alternate screen clears it; moving the picture must
	// clear it once more, or the old picture would stay behind.
	if n := strings.Count(h.out.String(), "\x1b[2J"); n != 2 {
		t.Errorf("the screen was cleared %d times; want 2 (switching screens, and the move)", n)
	}
}

func TestTheOldPictureStaysUntilTheNewOneIsReady(t *testing.T) {
	var calls []int
	o := screenOptions()
	o.Reopen = reopenTo(720, &calls, nil)
	fake := &fakeFFmpeg{}
	h := startPlayer(t, o, fake)
	h.waitOutput("Test film")
	fake.setDelay(400 * time.Millisecond) // the new stream is slow to open

	h.send(QualityUp)
	h.waitStarts(2)
	clears := func() int { return strings.Count(h.out.String(), "\x1b[2J") }
	if n := clears(); n != 1 {
		t.Errorf("the screen was cleared %d times while the new stream was still opening; the old picture should stay", n)
	}
	// The message shows at once, over the old picture. The screen is cleared
	// only when the first new frame arrives.
	h.waitOutput("quality: up to 720p")
	deadline := time.Now().Add(3 * time.Second)
	for clears() < 2 && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if n := clears(); n != 2 {
		t.Errorf("the screen was cleared %d times; want it cleared once, with the first new frame", n)
	}
	// The clear and the new frame are one synchronized write, so the screen is
	// never seen blank: the clear sits right after the start marker and is
	// followed at once by the cursor move that starts the picture.
	out := h.out.String()
	at := strings.LastIndex(out, "\x1b[2J")
	if !strings.HasSuffix(out[:at], "\x1b[?2026h") {
		t.Errorf("the clear is not inside a synchronized frame: ...%q", tail(out[:at], 30))
	}
	if !regexp.MustCompile(`^\x1b\[2J\x1b\[[0-9;]*H`).MatchString(out[at:]) {
		t.Errorf("the clear is not followed at once by the new picture: %.60q", out[at:])
	}
	h.quit()
}

func TestAMessageSurvivesASlowRestart(t *testing.T) {
	old := toastFor
	toastFor = 60 * time.Millisecond
	t.Cleanup(func() { toastFor = old })

	var calls []int
	o := screenOptions()
	o.Reopen = reopenTo(720, &calls, nil)
	fake := &fakeFFmpeg{}
	h := startPlayer(t, o, fake)
	h.waitOutput("Test film")
	// The stream takes four times as long to open as the message lasts. The
	// message must still be on screen when the first frame of the new quality
	// finally appears.
	fake.setDelay(250 * time.Millisecond)

	h.send(QualityUp)
	h.waitOutput("quality: up to 720p (this video: 720p)")
	h.quit()
}

func TestFullscreenHidesTheStatusLineOnceTheMessageHasGone(t *testing.T) {
	old := toastFor
	toastFor = 30 * time.Millisecond
	t.Cleanup(func() { toastFor = old })

	o := screenOptions()
	o.Settings.Fullscreen = true
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	time.Sleep(100 * time.Millisecond) // frames keep coming; no key was pressed
	h.quit()
	if strings.Contains(h.out.String(), "Test film") {
		t.Error("the status line showed in full screen without a key press")
	}
}

func TestPressingAKeyInFullscreenShowsTheStatusLineForAMoment(t *testing.T) {
	o := screenOptions()
	o.Settings.Fullscreen = true
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Smaller)
	h.waitOutput("size: 75%")
	h.quit()
}

func TestSizeKeysStepThroughTheLadder(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	full := h.waitStarts(1)[0]

	h.send(Smaller)
	s75 := h.waitStarts(2)[1]
	h.send(Smaller)
	s67 := h.waitStarts(3)[2]
	if !(s75.Height < full.Height && s67.Height < s75.Height) {
		t.Errorf("heights %d, %d, %d: each step should be smaller", full.Height, s75.Height, s67.Height)
	}
	h.send(Bigger)
	back := h.waitStarts(4)[3]
	if back.Width != s75.Width || back.Height != s75.Height {
		t.Errorf("bigger from 67%% gave %dx%d; want the 75%% size, %dx%d", back.Width, back.Height, s75.Width, s75.Height)
	}
	h.quit()
}

func TestBiggerAtFullSizeSaysSoAndChangesNothing(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Bigger)
	h.waitOutput("as big as it gets")
	if n := len(h.fake.started()); n != 1 {
		t.Errorf("%d decoders started", n)
	}
	h.quit()
}

func TestSmallestSizeSaysSo(t *testing.T) {
	o := screenOptions()
	o.Settings.Scale = 25
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Smaller)
	h.waitOutput("as small as it gets")
	h.quit()
}

func TestFitKeyCyclesToFillAndAsksFFmpegToCrop(t *testing.T) {
	o := screenOptions()
	o.Cols, o.Rows = 80, 24
	h := startPlayer(t, o, &fakeFFmpeg{})
	first := h.waitStarts(1)[0]
	if first.Fill {
		t.Fatal("the picture starts out fitted, not filled")
	}
	h.send(CycleFit)
	fill := h.waitStarts(2)[1]
	if !fill.Fill || fill.Width != 80 || fill.Height != 2*23 {
		t.Errorf("fill: %+v; want the whole 80x23 region, cropped", fill)
	}
	h.waitOutput("fit: fill")
	h.send(CycleFit)
	stretch := h.waitStarts(3)[2]
	if stretch.Fill || stretch.Width != 80 || stretch.Height != 2*23 {
		t.Errorf("stretch: %+v; want the whole region, squeezed", stretch)
	}
	h.send(CycleFit)
	again := h.waitStarts(4)[3]
	if again.Fill || again.Height != first.Height {
		t.Errorf("the cycle did not come back to fit: %+v", again)
	}
	h.quit()
}

func TestModeKeyBetweenModesOfTheSameGridDoesNotRestartFFmpeg(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(CycleMode) // truecolor -> ansi256: both are half blocks
	h.waitOutput("mode: ansi256")
	h.waitOutput("38;5;") // the 256-colour codes
	if n := len(h.fake.started()); n != 1 {
		t.Errorf("%d decoders started; the same frames can be drawn another way", n)
	}
	h.quit()
}

func TestModeKeyToASCIIChangesTheGrid(t *testing.T) {
	o := screenOptions()
	o.Settings.Mode = render.ANSI256
	h := startPlayer(t, o, &fakeFFmpeg{})
	first := h.waitStarts(1)[0]
	h.send(CycleMode) // ansi256 -> ascii: one pixel per cell, not two
	second := h.waitStarts(2)[1]
	if second.Height*2 != first.Height || second.Width != first.Width {
		t.Errorf("ascii %dx%d against half blocks %dx%d", second.Width, second.Height, first.Width, first.Height)
	}
	h.waitOutput("mode: ascii")
	// Round the cycle, back to truecolor.
	h.send(CycleMode)
	third := h.waitStarts(3)[2]
	if third.Height != first.Height {
		t.Errorf("the cycle did not come back to half blocks: %dx%d", third.Width, third.Height)
	}
	h.quit()
}

func TestModeKeyIncludesTheGraphicsModeTheUserStartedWith(t *testing.T) {
	o := screenOptions()
	o.Settings.Mode = render.Kitty
	o.Modes = []render.Mode{render.TrueColor, render.ANSI256, render.ASCII, render.Kitty}
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(CycleMode) // kitty is last: next is truecolor
	h.waitOutput("mode: truecolor")
	// Leaving kitty removes its images from the screen.
	h.waitOutput("\x1b_Ga=d,d=A,q=2\x1b\\")
	h.quit()
}

func TestPauseHoldsThePictureAndResumeContinues(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitOutput("Test film")
	h.send(Pause)
	h.waitOutput(" || ")
	time.Sleep(60 * time.Millisecond) // let anything in flight finish
	frozen := strings.Count(h.out.String(), "\x1b[?2026h")
	time.Sleep(150 * time.Millisecond)
	if now := strings.Count(h.out.String(), "\x1b[?2026h"); now != frozen {
		t.Errorf("%d frames were drawn while paused", now-frozen)
	}
	h.send(Pause)
	deadline := time.Now().Add(2 * time.Second)
	for strings.Count(h.out.String(), "\x1b[?2026h") <= frozen && time.Now().Before(deadline) {
		time.Sleep(2 * time.Millisecond)
	}
	if strings.Count(h.out.String(), "\x1b[?2026h") <= frozen {
		t.Error("no frame was drawn after resuming")
	}
	h.quit()
}

func TestAKeyWhilePausedStillRedrawsThePicture(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitOutput("Test film")
	h.send(Pause)
	h.waitOutput(" || ")
	before := len(h.fake.started())
	h.send(Smaller) // a new decoder is needed; its first frame is the preview
	h.waitStarts(before + 1)
	h.waitOutput("size: 75%")
	// The decoder's first frame must be drawn although playback is paused,
	// otherwise the screen would stay blank until the viewer resumes.
	frames := func() int { return strings.Count(h.out.String(), "\x1b[?2026h") }
	base := frames()
	time.Sleep(100 * time.Millisecond)
	if frames() != base {
		t.Error("frames kept coming while paused")
	}
	if !strings.Contains(tail(h.out.String(), 400), " || ") {
		t.Errorf("the picture drawn after the restart does not say it is paused: %q", tail(h.out.String(), 200))
	}
	h.quit()
}

func TestSeekKeysJumpTenSeconds(t *testing.T) {
	o := screenOptions()
	o.Start = 100
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(SeekForward)
	fwd := h.waitStarts(2)[1]
	// A little video has played since the start, so a bit over ten seconds.
	if fwd.Start < 110 || fwd.Start > 112 {
		t.Errorf("seeking forward from 100 started at %v", fwd.Start)
	}
	h.send(SeekBack)
	back := h.waitStarts(3)[2]
	if back.Start < 99 || back.Start > 103 {
		t.Errorf("seeking back from about 110 started at %v", back.Start)
	}
	h.quit()
}

func TestSeekStaysInsideTheVideo(t *testing.T) {
	o := screenOptions()
	o.Source.Info.Duration = 30
	o.Start = 25
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(SeekForward)
	end := h.waitStarts(2)[1]
	if end.Start > 29 {
		t.Errorf("seeking forward started at %v, past the last second of a 30 second video", end.Start)
	}
	h.send(SeekBack)
	h.send(SeekBack)
	h.send(SeekBack)
	h.waitStarts(5)
	if last := h.fake.started(); last[len(last)-1].Start < 0 {
		t.Errorf("seeking back went before the start: %v", last[len(last)-1].Start)
	}
	h.quit()
}

func reopenTo(height int, calls *[]int, fail error) func(context.Context, int) (Source, error) {
	var mu sync.Mutex
	return func(_ context.Context, maxHeight int) (Source, error) {
		mu.Lock()
		*calls = append(*calls, maxHeight)
		mu.Unlock()
		if fail != nil {
			return Source{}, fail
		}
		return Source{
			Input: ffmpeg.Input{Location: "quality-" + string(rune('0'+maxHeight/100))},
			Info:  infoFor(height*16/9, height),
		}, nil
	}
}

func TestQualityKeysReopenTheVideoAtTheNextStep(t *testing.T) {
	var calls []int
	o := screenOptions()
	o.Reopen = reopenTo(720, &calls, nil)
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)

	h.send(QualityUp) // 480 -> 720
	second := h.waitStarts(2)[1]
	if len(calls) != 1 || calls[0] != 720 {
		t.Errorf("the source was reopened with %v; want [720]", calls)
	}
	if !strings.HasPrefix(second.Input.Location, "quality-") {
		t.Errorf("the new decoder reads %q, not the reopened source", second.Input.Location)
	}
	h.waitOutput("quality: up to 720p (this video: 720p)")

	h.send(QualityDown)
	h.waitStarts(3)
	if len(calls) != 2 || calls[1] != 480 {
		t.Errorf("going back down reopened with %v; want [720 480]", calls)
	}
	h.quit()
}

func TestAFailedQualityChangeKeepsPlayingTheOldSource(t *testing.T) {
	var calls []int
	o := screenOptions()
	o.Source.Input = ffmpeg.Input{Location: "original"}
	o.Reopen = reopenTo(720, &calls, errors.New("yt-dlp: Video\nunavailable"))
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(QualityUp)
	second := h.waitStarts(2)[1]
	if second.Input.Location != "original" {
		t.Errorf("after a failed change the decoder reads %q; want the original", second.Input.Location)
	}
	h.waitOutput("quality change failed: yt-dlp: Video unavailable")
	h.quit()
}

func TestQualityKeysWithNothingToReopenSaySo(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{}) // no Reopen: a plain file
	h.waitStarts(1)
	h.send(QualityUp)
	h.waitOutput("this video has only one quality")
	if n := len(h.fake.started()); n != 1 {
		t.Errorf("%d decoders started", n)
	}
	h.quit()
}

func TestQualityLimitsSaySo(t *testing.T) {
	var calls []int
	o := screenOptions()
	o.Settings.MaxHeight = 1080
	o.Reopen = reopenTo(1080, &calls, nil)
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(QualityUp)
	h.waitOutput("already at the highest step")
	if len(calls) != 0 {
		t.Errorf("reopened %v although there is nothing higher", calls)
	}
	h.quit()
}

func TestResizeFollowsTheTerminalOnceItSettles(t *testing.T) {
	var mu sync.Mutex
	cols, rows := 200, 24
	o := screenOptions()
	o.TermSize = func() (int, int, error) {
		mu.Lock()
		defer mu.Unlock()
		return cols, rows, nil
	}
	h := startPlayer(t, o, &fakeFFmpeg{})
	first := h.waitStarts(1)[0]

	mu.Lock()
	cols, rows = 100, 60 // the window was resized, say to full screen on another display
	mu.Unlock()
	// A burst of resize signals makes one new decoder, not one each.
	for i := 0; i < 5; i++ {
		h.send(Resize)
	}
	second := h.waitStarts(2)[1]
	if second.Width == first.Width && second.Height == first.Height {
		t.Errorf("the picture did not follow the terminal: %dx%d both times", second.Width, second.Height)
	}
	time.Sleep(2 * resizeSettle)
	if n := len(h.fake.started()); n != 2 {
		t.Errorf("%d decoders for one resize", n)
	}
	h.quit()
}

func TestResizeToTheSameSizeDoesNothing(t *testing.T) {
	o := screenOptions()
	o.TermSize = func() (int, int, error) { return 200, 24, nil }
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Resize)
	time.Sleep(3 * resizeSettle)
	if n := len(h.fake.started()); n != 1 {
		t.Errorf("%d decoders; the size did not change", n)
	}
	h.quit()
}

func TestAFailingSizeQueryIsIgnored(t *testing.T) {
	o := screenOptions()
	o.TermSize = func() (int, int, error) { return 0, 0, errors.New("not a terminal any more") }
	h := startPlayer(t, o, &fakeFFmpeg{})
	h.waitStarts(1)
	h.send(Resize)
	time.Sleep(3 * resizeSettle)
	if r := h.quit(); r.err != nil {
		t.Errorf("a failed size query ended playback with %v", r.err)
	}
}

func TestContextCancelStopsPlaybackQuietly(t *testing.T) {
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitOutput("Test film")
	h.cancel()
	if r := h.result(); r.err != nil {
		t.Errorf("stopping with the context gave %v", r.err)
	}
	if !strings.HasSuffix(h.out.String(), "\x1b[?1049l") {
		t.Error("the terminal was not put back")
	}
}

func TestEveryKeyIsHandledWithoutStarvingTheOthers(t *testing.T) {
	// A burst of mixed keys, as from a person holding keys down: the player must
	// stay responsive and end cleanly.
	h := startPlayer(t, screenOptions(), &fakeFFmpeg{})
	h.waitStarts(1)
	for _, a := range []Action{Smaller, CycleMode, CycleFit, Fullscreen, Bigger, Pause, Pause, SeekForward, CycleMode, CycleFit, CycleFit, Fullscreen} {
		h.send(a)
	}
	if r := h.quit(); r.err != nil {
		t.Errorf("a burst of keys ended with %v", r.err)
	}
}
