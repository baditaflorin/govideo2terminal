package render

import (
	"strings"
	"testing"
)

func TestFitCells(t *testing.T) {
	tests := []struct {
		name                   string
		srcW, srcH, cols, rows int
		wantCols, wantRows     int
	}{
		{"landscape limited by width", 1920, 1080, 80, 24, 80, 22},
		{"portrait limited by height", 1080, 1920, 80, 24, 27, 24},
		{"small video is scaled up", 16, 16, 80, 24, 48, 24},
		{"tiny terminal", 4, 3, 1, 1, 1, 1},
		{"no source size", 0, 0, 80, 24, 1, 1},
		{"no room", 1920, 1080, 0, 0, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cw, ch := fitCells(tt.srcW, tt.srcH, tt.cols, tt.rows)
			if cw != tt.wantCols || ch != tt.wantRows {
				t.Errorf("fitCells(%d,%d,%d,%d) = %d,%d; want %d,%d",
					tt.srcW, tt.srcH, tt.cols, tt.rows, cw, ch, tt.wantCols, tt.wantRows)
			}
		})
	}
}

func TestFrameSizes(t *testing.T) {
	// 1920x1080 in 80x24 fits 80x22 cells.
	tests := []struct {
		mode         Mode
		wantW, wantH int
	}{
		{TrueColor, 80, 44},
		{ANSI256, 80, 44},
		{ASCII, 80, 22},
		{ITerm2, 80 * cellPxW, 22 * cellPxH},
		{Kitty, 80 * cellPxW, 22 * cellPxH},
	}
	for _, tt := range tests {
		r, err := New(tt.mode)
		if err != nil {
			t.Fatal(err)
		}
		w, h := r.FrameSize(1920, 1080, 80, 24)
		if w != tt.wantW || h != tt.wantH {
			t.Errorf("%s: FrameSize = %d,%d; want %d,%d", tt.mode, w, h, tt.wantW, tt.wantH)
		}
	}
}

func TestNewRejectsUnknownMode(t *testing.T) {
	for _, mode := range []Mode{"sixel", Auto, ""} {
		_, err := New(mode)
		if err == nil {
			t.Fatalf("New(%q) succeeded", mode)
		}
		if !strings.Contains(err.Error(), "truecolor") {
			t.Errorf("error %q does not list the valid modes", err)
		}
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name string
		mode Mode
		env  map[string]string
		want Mode
	}{
		{"explicit mode wins", ASCII, map[string]string{"COLORTERM": "truecolor"}, ASCII},
		{"explicit graphics mode is kept", Kitty, nil, Kitty},
		{"COLORTERM truecolor", Auto, map[string]string{"COLORTERM": "truecolor"}, TrueColor},
		{"COLORTERM 24bit", Auto, map[string]string{"COLORTERM": "24BIT"}, TrueColor},
		{"iTerm2", Auto, map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}, TrueColor},
		{"kitty by window id", Auto, map[string]string{"KITTY_WINDOW_ID": "1", "TERM": "xterm-256color"}, TrueColor},
		{"kitty by TERM", Auto, map[string]string{"TERM": "xterm-kitty"}, TrueColor},
		{"Apple Terminal has no truecolor", Auto, map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color"}, ANSI256},
		{"plain 256 colour", Auto, map[string]string{"TERM": "screen-256color"}, ANSI256},
		{"dumb terminal", Auto, map[string]string{"TERM": "dumb"}, ASCII},
		{"no TERM at all", Auto, nil, ASCII},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Resolve(tt.mode, func(k string) string { return tt.env[k] })
			if got != tt.want {
				t.Errorf("Resolve = %q; want %q", got, tt.want)
			}
		})
	}
}

func TestAutoNeverPicksAGraphicsMode(t *testing.T) {
	env := map[string]string{"TERM_PROGRAM": "iTerm.app", "KITTY_WINDOW_ID": "1", "COLORTERM": "truecolor", "TERM": "xterm-kitty"}
	got := Resolve(Auto, func(k string) string { return env[k] })
	if got == ITerm2 || got == Kitty {
		t.Errorf("Resolve(Auto) = %q; graphics modes are opt-in", got)
	}
}
