package player

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/baditaflorin/govideo2terminal/internal/render"
)

func TestPacer(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := pacer{interval: 100 * time.Millisecond}

	// The first frame is due the moment it arrives.
	due, drop := c.next(t0)
	if !due.Equal(t0) || drop {
		t.Fatalf("first frame: due %v, drop %v", due, drop)
	}
	// An early frame is due in the future and is not dropped.
	due, drop = c.next(t0.Add(40 * time.Millisecond))
	if !due.Equal(t0.Add(100*time.Millisecond)) || drop {
		t.Errorf("early frame: due %v, drop %v", due, drop)
	}
	// Late by less than one interval: still drawn.
	if _, drop = c.next(t0.Add(250 * time.Millisecond)); drop {
		t.Error("a frame 50 ms late was dropped")
	}
	// Late by exactly one interval: still drawn.
	if _, drop = c.next(t0.Add(400 * time.Millisecond)); drop {
		t.Error("a frame exactly one interval late was dropped")
	}
	// Late by more: dropped.
	if _, drop = c.next(t0.Add(650 * time.Millisecond)); !drop {
		t.Error("a frame 150 ms late was drawn")
	}
}

func TestPacerShiftMakesUpForAPause(t *testing.T) {
	t0 := time.Unix(1000, 0)
	c := pacer{interval: 100 * time.Millisecond}
	c.next(t0)
	c.shift(5 * time.Second) // paused for five seconds
	due, drop := c.next(t0.Add(5*time.Second + 100*time.Millisecond))
	if drop || !due.Equal(t0.Add(5*time.Second+100*time.Millisecond)) {
		t.Errorf("after the pause: due %v, drop %v; the frame should be on time", due, drop)
	}

	var fresh pacer
	fresh.shift(time.Hour) // a timeline that has not started has nothing to shift
	if !fresh.start.IsZero() {
		t.Error("shift started a timeline")
	}
}

func TestPacerSkipAndReset(t *testing.T) {
	c := pacer{interval: time.Second}
	c.skip()
	c.skip()
	if c.index != 2 {
		t.Errorf("index after two skips = %d", c.index)
	}
	c.reset()
	if c.index != 0 || !c.start.IsZero() {
		t.Errorf("reset left %+v", c)
	}
}

func TestParseKeys(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []Action
	}{
		{"quit", "q", []Action{Quit}},
		{"quit capital", "Q", []Action{Quit}},
		{"ctrl-c", "\x03", []Action{Quit}},
		{"a lone escape quits", "\x1b", []Action{Quit}},
		{"pause on space", " ", []Action{Pause}},
		{"pause on p", "p", []Action{Pause}},
		{"fullscreen", "f", []Action{Fullscreen}},
		{"fit", "z", []Action{CycleFit}},
		{"mode", "m", []Action{CycleMode}},
		{"bigger", "+", []Action{Bigger}},
		{"bigger without shift", "=", []Action{Bigger}},
		{"smaller", "-", []Action{Smaller}},
		{"quality up", "]", []Action{QualityUp}},
		{"quality down", "[", []Action{QualityDown}},
		{"right arrow", "\x1b[C", []Action{SeekForward}},
		{"left arrow", "\x1b[D", []Action{SeekBack}},
		{"right arrow in application mode", "\x1bOC", []Action{SeekForward}},
		{"ctrl right arrow", "\x1b[1;5C", []Action{SeekForward}},
		{"up and down arrows do nothing", "\x1b[A\x1b[B", nil},
		{"alt plus a key is not that key", "\x1bq", nil},
		{"several keys in one read", "f\x1b[Cmq", []Action{Fullscreen, SeekForward, CycleMode, Quit}},
		{"unknown keys are ignored", "xyw0189", nil},
		{"an unfinished sequence is ignored", "\x1b[1;", nil},
		{"nothing", "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseKeys([]byte(tt.in))
			if len(got) != len(tt.want) {
				t.Fatalf("parseKeys(%q) = %v; want %v", tt.in, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("parseKeys(%q) = %v; want %v", tt.in, got, tt.want)
				}
			}
		})
	}
}

func TestReadKeysDeliversActionsInOrderAndStopsAtTheEnd(t *testing.T) {
	out := make(chan Action, 8)
	ReadKeys(context.Background(), strings.NewReader("f m"), out)
	close(out)
	var got []Action
	for a := range out {
		got = append(got, a)
	}
	want := []Action{Fullscreen, Pause, CycleMode} // "f", the space, "m"
	if len(got) != len(want) {
		t.Fatalf("got %v; want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("got %v; want %v", got, want)
		}
	}
}

func TestReadKeysStopsWhenNobodyListensAndContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	unbuffered := make(chan Action) // nobody reads it
	finished := make(chan struct{})
	go func() {
		ReadKeys(ctx, strings.NewReader("qqq"), unbuffered)
		close(finished)
	}()
	cancel()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("ReadKeys is stuck on a send nobody will receive")
	}
}

func TestBarHasExactlyTheWidthAsked(t *testing.T) {
	info := barInfo{
		Title: "Big Buck Bunny", Pos: 83, Duration: 596,
		Mode: render.TrueColor, Cols: 80, Rows: 22, Fit: render.FitContain, Scale: 100, SrcHeight: 480,
	}
	for _, width := range []int{1, 5, 20, 40, 60, 80, 100, 140, 200} {
		for _, toast := range []string{"", "size: 50%"} {
			info.Toast = toast
			if got := utf8.RuneCountInString(renderBar(info, width)); got != width {
				t.Errorf("width %d, toast %q: the bar is %d characters", width, toast, got)
			}
		}
	}
	if renderBar(info, 0) != "" {
		t.Error("a zero-width bar should be empty")
	}
}

func TestBarContent(t *testing.T) {
	info := barInfo{
		Title: "Big Buck Bunny", Pos: 83, Duration: 596,
		Mode: render.TrueColor, Cols: 80, Rows: 22, Fit: render.FitContain, Scale: 100, SrcHeight: 480,
	}
	wide := renderBar(info, 200)
	for _, want := range []string{"Big Buck Bunny", "1:23/9:56", "truecolor 80x22 fit 100%", "src 480p", "space pause", "q quit"} {
		if !strings.Contains(wide, want) {
			t.Errorf("the bar %q lacks %q", wide, want)
		}
	}
	if strings.Contains(wide, "||") {
		t.Error("a playing video shows the pause mark")
	}

	info.Paused = true
	if got := renderBar(info, 200); !strings.Contains(got, " || ") {
		t.Errorf("a paused video does not say so: %q", got)
	}

	// A toast takes the place of the key hints.
	info.Toast = "mode: ascii"
	got := renderBar(info, 200)
	if !strings.Contains(got, "mode: ascii") || strings.Contains(got, "space pause") {
		t.Errorf("the toast should replace the hints: %q", got)
	}

	// With less room the settings go first, then the hints shrink: the keys
	// matter more to a new viewer than the settings do.
	info.Toast = ""
	hundred := renderBar(info, 100)
	for _, want := range []string{"Big Buck Bunny", "1:23/9:56", "space pause", "[/] quality", "q quit"} {
		if !strings.Contains(hundred, want) {
			t.Errorf("a 100 column bar %q lacks %q", hundred, want)
		}
	}
	if strings.Contains(hundred, "truecolor") {
		t.Errorf("at 100 columns the settings give way to the hints: %q", hundred)
	}
	eighty := renderBar(info, 80)
	if !strings.Contains(eighty, "f full") || !strings.Contains(eighty, "q quit") || strings.Contains(eighty, "space pause") {
		t.Errorf("an 80 column bar should carry the short hints: %q", eighty)
	}
	narrow := renderBar(info, 60)
	if !strings.Contains(narrow, "Big Buck Bunny") || !strings.Contains(narrow, "f full  q quit") {
		t.Errorf("a 60 column bar should keep the title and the shortest useful hints: %q", narrow)
	}
	cramped := renderBar(info, 30)
	if !strings.Contains(cramped, "Big Buck Bunny") || strings.Contains(cramped, "quit") {
		t.Errorf("with no room for hints the bar is the title and the time: %q", cramped)
	}

	// A toast is the last thing to go.
	info.Toast = "full screen: on"
	tiny := renderBar(info, 24)
	if !strings.Contains(tiny, "full screen: on") {
		t.Errorf("a toast should win over the left side on a tiny bar: %q", tiny)
	}
}

func TestBarWithoutADurationOrTitle(t *testing.T) {
	got := renderBar(barInfo{Pos: 5, Mode: render.ASCII, Cols: 10, Rows: 5, Fit: render.FitCover, Scale: 50}, 120)
	if !strings.Contains(got, " 0:05  ascii 10x5 fill 50%") || strings.Contains(got, "src") {
		t.Errorf("unexpected bar %q", got)
	}
}

func TestBarTruncatesALongTitle(t *testing.T) {
	long := strings.Repeat("x", 100)
	got := renderBar(barInfo{Title: long, Mode: render.ASCII, Fit: render.FitContain, Scale: 100}, 200)
	if strings.Contains(got, strings.Repeat("x", 40)) || !strings.Contains(got, "~") {
		t.Errorf("a long title should be cut with a mark: %q", got)
	}
}

func TestFormatClock(t *testing.T) {
	tests := map[float64]string{0: "0:00", 5.9: "0:05", 59: "0:59", 60: "1:00", 83: "1:23", 3599: "59:59", 3600: "1:00:00", 3725: "1:02:05", -4: "0:00"}
	for in, want := range tests {
		if got := formatClock(in); got != want {
			t.Errorf("formatClock(%v) = %q; want %q", in, got, want)
		}
	}
}

func TestLadders(t *testing.T) {
	if v, ok := nextAbove(scaleLadder, 100); ok {
		t.Errorf("nothing is bigger than 100%%, got %d", v)
	}
	if v, ok := nextBelow(scaleLadder, 25); ok {
		t.Errorf("nothing is smaller than 25%%, got %d", v)
	}
	// A value between steps goes to the neighbouring steps.
	if v, _ := nextAbove(scaleLadder, 60); v != 67 {
		t.Errorf("above 60 = %d", v)
	}
	if v, _ := nextBelow(scaleLadder, 60); v != 50 {
		t.Errorf("below 60 = %d", v)
	}
	if v, _ := nextAbove(qualityLadder, 480); v != 720 {
		t.Errorf("above 480p = %d", v)
	}
	if v, _ := nextBelow(qualityLadder, 480); v != 360 {
		t.Errorf("below 480p = %d", v)
	}
	if v, _ := nextAbove(qualityLadder, 500); v != 720 {
		t.Errorf("above 500p = %d", v)
	}
}

func TestNextFitCyclesThroughAll(t *testing.T) {
	seen := map[render.Fit]bool{}
	f := render.FitContain
	for i := 0; i < len(render.Fits); i++ {
		seen[f] = true
		f = nextFit(f)
	}
	if len(seen) != len(render.Fits) || f != render.FitContain {
		t.Errorf("cycle visited %v and ended on %q", seen, f)
	}
	if nextFit("bogus") != render.FitContain {
		t.Error("an unknown fit should start the cycle over")
	}
}

func TestOneLine(t *testing.T) {
	if got := oneLine("a\n  b\t c \n"); got != "a b c" {
		t.Errorf("oneLine = %q", got)
	}
}

func TestLayoutLeavesTheStatusRowAndCentres(t *testing.T) {
	newP := func(screen bool, st Settings, cols, rows int) *player {
		p, err := newPlayer(Options{
			Source:   Source{Info: infoFor(1920, 1080)},
			Settings: st, Cols: cols, Rows: rows, Screen: screen, FPS: 24, Out: &bytes.Buffer{},
		})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	base := Settings{Mode: render.TrueColor}

	// 1920x1080 in 80x24: one row goes to the status line, leaving 23.
	g := newP(true, base, 80, 24).layout()
	if g.cw != 80 || g.ch != 22 || g.w != 80 || g.h != 44 {
		t.Errorf("with the status line: %+v", g)
	}
	// 200 columns: the picture is 81 wide and sits in the middle.
	g = newP(true, base, 200, 24).layout()
	if g.cw != 81 || g.col0 != (200-81)/2+1 || g.row0 != 1 {
		t.Errorf("a wide terminal: %+v", g)
	}
	// Full screen gives the row back, so the picture can be taller.
	full := base
	full.Fullscreen = true
	if tall := newP(true, full, 200, 24).layout(); tall.ch != 24 || tall.ch <= g.ch {
		t.Errorf("full screen: %+v against %+v", tall, g)
	}
	// Not a terminal: no status line, no centring.
	g = newP(false, base, 200, 24).layout()
	if g.row0 != 1 || g.col0 != 1 || g.ch != 24 {
		t.Errorf("a pipe: %+v", g)
	}
	// Half the size, centred.
	half := base
	half.Scale = 50
	g = newP(true, half, 80, 24).layout()
	// 40 columns by 11 rows of room: the rows are the tighter limit.
	if g.cw != 39 || g.col0 != 21 {
		t.Errorf("at 50%%: %+v", g)
	}
	// Fill covers the whole region and asks ffmpeg to crop.
	fill := base
	fill.Fit = render.FitCover
	g = newP(true, fill, 80, 24).layout()
	if g.cw != 80 || g.ch != 23 || !g.fill {
		t.Errorf("fill: %+v", g)
	}
	// Stretch covers it too, but squeezes instead of cropping.
	stretch := base
	stretch.Fit = render.FitStretch
	if g = newP(true, stretch, 80, 24).layout(); g.cw != 80 || g.ch != 23 || g.fill {
		t.Errorf("stretch: %+v", g)
	}
	// iTerm2 keeps a row free below the picture even in full screen.
	iterm := Settings{Mode: render.ITerm2, Fullscreen: true}
	if g = newP(true, iterm, 200, 24).layout(); g.ch != 23 {
		t.Errorf("iTerm2 in full screen: %+v", g)
	}
}
