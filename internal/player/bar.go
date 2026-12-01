package player

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/baditaflorin/govideo2terminal/internal/render"
)

// hintTiers are the key hints from the fullest to the shortest. The status
// line shows the fullest that fits beside the title and the time.
var hintTiers = []string{
	"space pause  f full  z fit  m mode  +/- size  [/] quality  arrows seek  q quit",
	"space pause  f full  z fit  m mode  +/- size  [/] quality  q quit",
	"f full  z fit  m mode  +/- size  q quit",
	"f full  q quit",
	"q quit",
}

// barInfo is what the status line says.
type barInfo struct {
	Paused        bool
	Title         string
	Pos, Duration float64
	Mode          render.Mode
	// Cols and Rows are the size of the picture in character cells.
	Cols, Rows int
	Fit        render.Fit
	Scale      int
	// SrcHeight is the height of the video being played, in pixels.
	SrcHeight int
	// Toast is a short message that replaces the key hints.
	Toast string
}

// renderBar returns the status line as exactly width characters. The title and
// the time always stay. Of the rest, a toast comes first, then the key hints
// (the fullest that fit), then the mode, size and quality, as room allows: the
// keys matter more to a new viewer than the settings, which a toast announces
// whenever they change.
func renderBar(b barInfo, width int) string {
	if width < 1 {
		return ""
	}
	state := ">"
	if b.Paused {
		state = "||"
	}
	core := " " + state + " "
	if b.Title != "" {
		core += truncate(b.Title, 32) + "  "
	}
	core += formatClock(b.Pos)
	if b.Duration > 0 {
		core += "/" + formatClock(b.Duration)
	}
	info := fmt.Sprintf("%s %dx%d %s %d%%", b.Mode, b.Cols, b.Rows, b.Fit, b.Scale)
	if b.SrcHeight > 0 {
		info += fmt.Sprintf("  src %dp", b.SrcHeight)
	}

	right := b.Toast
	if right == "" {
		for _, tier := range hintTiers {
			if runeLen(core)+2+runeLen(tier)+1 <= width {
				right = tier
				break
			}
		}
	}
	left := core
	if runeLen(core)+2+runeLen(info)+2+runeLen(right)+1 <= width {
		left = core + "  " + info
	}

	switch {
	case right == "":
		return pad(left, width)
	case runeLen(left)+runeLen(right)+2 <= width:
		return left + strings.Repeat(" ", width-runeLen(left)-runeLen(right)-1) + right + " "
	case b.Toast != "":
		return pad(" "+b.Toast, width)
	default:
		return pad(left, width)
	}
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// pad cuts or extends s to exactly width characters.
func pad(s string, width int) string {
	r := []rune(s)
	if len(r) >= width {
		return string(r[:width])
	}
	return s + strings.Repeat(" ", width-len(r))
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "~"
}

// formatClock writes seconds as m:ss, or h:mm:ss from an hour on.
func formatClock(sec float64) string {
	s := int(max(sec, 0))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
