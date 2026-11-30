package player

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

// stubRenderer draws every frame as the single byte 'F'.
type stubRenderer struct{}

func (stubRenderer) FrameSize(int, int, int, int) (int, int) { return 2, 2 }
func (stubRenderer) Append(dst, _ []byte, _, _ int) []byte   { return append(dst, 'F') }
func (stubRenderer) Finish(dst []byte) []byte                { return append(dst, 'X') }

const frameBytes = 2 * 2 * 3

// fakeClock replaces time: sleeping moves it forward and nothing else does.
type fakeClock struct {
	t     time.Time
	slept []time.Duration
}

func (c *fakeClock) now() time.Time { return c.t }
func (c *fakeClock) sleep(_ context.Context, d time.Duration) {
	c.slept = append(c.slept, d)
	c.t = c.t.Add(d)
}

// slowWriter takes cost of fake time to write each frame.
type slowWriter struct {
	buf   bytes.Buffer
	clock *fakeClock
	cost  time.Duration
}

func (w *slowWriter) Write(p []byte) (int, error) {
	w.clock.t = w.clock.t.Add(w.cost)
	return w.buf.Write(p)
}

func newTestPlayer(out io.Writer, clock *fakeClock, fps float64) *player {
	p := newPlayer(out, stubRenderer{}, 2, 2, fps)
	p.now, p.sleep = clock.now, clock.sleep
	return p
}

func frames(n int) io.Reader { return bytes.NewReader(make([]byte, n*frameBytes)) }

func TestStreamPacesFramesAtTheFrameRate(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var out bytes.Buffer
	p := newTestPlayer(&out, clock, 10)

	n, eof, err := p.stream(context.Background(), frames(3))
	if err != nil || !eof || n != 3 {
		t.Fatalf("stream = %d, %v, %v", n, eof, err)
	}
	if p.shown != 3 || p.dropped != 0 {
		t.Errorf("shown %d, dropped %d", p.shown, p.dropped)
	}
	// The first frame is drawn at once; each later one waits one interval.
	want := []time.Duration{100 * time.Millisecond, 100 * time.Millisecond}
	if len(clock.slept) != len(want) || clock.slept[0] != want[0] || clock.slept[1] != want[1] {
		t.Errorf("slept %v; want %v", clock.slept, want)
	}
	frame := syncBegin + home + "F" + syncEnd
	if got := out.String(); got != strings.Repeat(frame, 3) {
		t.Errorf("output = %q", got)
	}
}

func TestStreamDropsFramesWhenTheTerminalIsSlow(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	out := &slowWriter{clock: clock, cost: 250 * time.Millisecond}
	p := newTestPlayer(out, clock, 10)

	n, eof, err := p.stream(context.Background(), frames(5))
	if err != nil || !eof || n != 5 {
		t.Fatalf("stream = %d, %v, %v", n, eof, err)
	}
	// Frames 0, 2 and 4 are drawn; 1 and 3 are more than an interval late.
	if p.shown != 3 || p.dropped != 2 {
		t.Errorf("shown %d, dropped %d; want 3 and 2", p.shown, p.dropped)
	}
	if got := strings.Count(out.buf.String(), "F"); got != 3 {
		t.Errorf("%d frames written; want 3", got)
	}
}

func TestStreamStopsAtTheFrameLimit(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var out bytes.Buffer
	p := newTestPlayer(&out, clock, 10)
	p.limit = 2

	n, eof, err := p.stream(context.Background(), frames(5))
	if err != nil || eof || n != 2 {
		t.Errorf("stream = %d, eof %v, %v; want 2 frames and no eof", n, eof, err)
	}
	if p.shown != 2 {
		t.Errorf("shown %d", p.shown)
	}
}

func TestStreamIgnoresATrailingPartialFrame(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var out bytes.Buffer
	p := newTestPlayer(&out, clock, 10)

	r := io.MultiReader(frames(1), bytes.NewReader(make([]byte, frameBytes/2)))
	n, eof, err := p.stream(context.Background(), r)
	if err != nil || !eof || n != 1 {
		t.Errorf("stream = %d, eof %v, %v; want 1 frame and eof", n, eof, err)
	}
}

func TestStreamStopsWhenTheContextIsDone(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var out bytes.Buffer
	p := newTestPlayer(&out, clock, 10)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	n, eof, err := p.stream(ctx, frames(5))
	if err != nil || eof {
		t.Errorf("stream = %d, eof %v, %v; want a quiet stop", n, eof, err)
	}
	if out.Len() != 0 {
		t.Errorf("drew %q after the context was done", out.String())
	}
}

func TestTimelineContinuesAcrossPasses(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var out bytes.Buffer
	p := newTestPlayer(&out, clock, 10)

	// Two passes of two frames behave like one pass of four: no extra wait
	// and no catch-up when the second pass starts.
	for pass := 0; pass < 2; pass++ {
		if _, _, err := p.stream(context.Background(), frames(2)); err != nil {
			t.Fatal(err)
		}
	}
	if p.shown != 4 || p.dropped != 0 {
		t.Errorf("shown %d, dropped %d", p.shown, p.dropped)
	}
	if got := clock.t.Sub(time.Unix(1000, 0)); got != 300*time.Millisecond {
		t.Errorf("four frames took %v of fake time; want 300ms", got)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestStreamReportsWriteErrors(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	p := newTestPlayer(failingWriter{}, clock, 10)
	if _, _, err := p.stream(context.Background(), frames(2)); err != io.ErrClosedPipe {
		t.Errorf("err = %v; want %v", err, io.ErrClosedPipe)
	}
}
