// Package render turns decoded RGB frames into bytes a terminal can show.
package render

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Mode names a way of drawing a frame.
type Mode string

const (
	// Auto picks TrueColor, ANSI256 or ASCII from the environment. It never
	// picks a graphics mode: those are opt-in.
	Auto Mode = "auto"
	// TrueColor draws half-block characters with 24-bit colour.
	TrueColor Mode = "truecolor"
	// ANSI256 draws half-block characters with the xterm 256-colour palette.
	ANSI256 Mode = "ansi256"
	// ASCII draws a grayscale character ramp and uses no colour.
	ASCII Mode = "ascii"
	// ITerm2 sends each frame as an inline image (iTerm2, WezTerm).
	ITerm2 Mode = "iterm2"
	// Kitty sends each frame with the kitty graphics protocol (kitty,
	// WezTerm, Ghostty).
	Kitty Mode = "kitty"
)

// Modes lists every value -mode accepts.
var Modes = []Mode{Auto, TrueColor, ANSI256, ASCII, ITerm2, Kitty}

// Renderer draws RGB frames. Implementations keep scratch buffers between
// calls, so a Renderer must not be shared between goroutines.
type Renderer interface {
	// PixelSize returns the pixel size of the RGB24 frames to decode so that
	// they fill a grid of cw x ch character cells.
	PixelSize(cw, ch int) (w, h int)
	// Spare is the number of terminal rows below the picture that this
	// renderer needs kept free, because drawing may move the cursor there.
	Spare() int
	// Append appends the bytes that draw one frame (w*h*3 bytes of RGB24) to
	// dst. The cursor is at the picture's top-left cell when they are written,
	// and that cell is in column col (counting from 1); text renderers return
	// to that column at the start of every row.
	Append(dst, rgb []byte, w, h, col int) []byte
	// Finish appends any bytes that clean up after the last frame.
	Finish(dst []byte) []byte
}

// TextModes are the modes that draw with characters. They work in every
// terminal that has the colours they need, which the graphics modes do not.
var TextModes = []Mode{TrueColor, ANSI256, ASCII}

// Fit says how a picture is placed in the space it has been given.
type Fit string

const (
	// FitContain shows the whole picture and leaves empty space where the
	// shapes differ.
	FitContain Fit = "fit"
	// FitCover fills the space and crops what spills over.
	FitCover Fit = "fill"
	// FitStretch fills the space and distorts the picture to do it.
	FitStretch Fit = "stretch"
)

// Fits lists every value -fit accepts.
var Fits = []Fit{FitContain, FitCover, FitStretch}

// Layout returns the grid of character cells the picture covers inside
// cols x rows.
func Layout(fit Fit, srcW, srcH, cols, rows int) (cw, ch int) {
	cols, rows = max(cols, 1), max(rows, 1)
	if fit == FitCover || fit == FitStretch {
		return cols, rows
	}
	return fitCells(srcW, srcH, cols, rows)
}

// rowBreak appends the move to the start of the next picture row: a carriage
// return and a line feed, then across to column col when the picture does not
// start at the left edge.
func rowBreak(dst []byte, col int) []byte {
	dst = append(dst, "\r\n"...)
	if col > 1 {
		dst = append(dst, "\x1b["...)
		dst = strconv.AppendInt(dst, int64(col), 10)
		dst = append(dst, 'G')
	}
	return dst
}

// Resolve turns Auto into the richest colour mode the environment promises.
// Any other mode is returned unchanged.
func Resolve(mode Mode, getenv func(string) string) Mode {
	if mode != Auto {
		return mode
	}
	switch strings.ToLower(getenv("COLORTERM")) {
	case "truecolor", "24bit":
		return TrueColor
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty", "vscode":
		return TrueColor
	}
	if getenv("KITTY_WINDOW_ID") != "" {
		return TrueColor
	}
	term := getenv("TERM")
	switch {
	case term == "" || term == "dumb":
		return ASCII
	case strings.Contains(term, "kitty"), strings.Contains(term, "alacritty"), strings.HasSuffix(term, "-direct"):
		return TrueColor
	}
	return ANSI256
}

// New returns the Renderer for a resolved mode.
func New(mode Mode) (Renderer, error) {
	switch mode {
	case TrueColor:
		return blocks{}, nil
	case ANSI256:
		return blocks{palette: true}, nil
	case ASCII:
		return ascii{}, nil
	case ITerm2:
		return &iterm2{}, nil
	case Kitty:
		return &kitty{}, nil
	}
	names := make([]string, len(Modes))
	for i, m := range Modes {
		names[i] = string(m)
	}
	return nil, fmt.Errorf("unknown mode %q (choose one of: %s)", mode, strings.Join(names, ", "))
}

// fitCells returns the largest grid of character cells inside cols x rows
// that shows a srcW x srcH picture undistorted. A cell is assumed to be twice
// as tall as it is wide.
func fitCells(srcW, srcH, cols, rows int) (cw, ch int) {
	if srcW <= 0 || srcH <= 0 || cols <= 0 || rows <= 0 {
		return 1, 1
	}
	// One pixel is a half-height cell, so the grid is cw x 2*ch square pixels.
	scale := math.Min(float64(cols)/float64(srcW), float64(2*rows)/float64(srcH))
	const eps = 1e-9
	cw = max(1, int(math.Floor(float64(srcW)*scale+eps)))
	ch = max(1, int(math.Floor(float64(srcH)*scale+eps))/2)
	return min(cw, cols), min(ch, rows)
}
