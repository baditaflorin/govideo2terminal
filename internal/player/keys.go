package player

import (
	"context"
	"io"
)

// Action is something the viewer asked for with a key, or by resizing the
// terminal.
type Action int

const (
	// Quit stops playback.
	Quit Action = iota + 1
	// Pause stops and resumes the picture.
	Pause
	// Fullscreen hides the status line and gives the picture the whole terminal.
	Fullscreen
	// CycleFit changes how the picture is placed: fit, fill, stretch.
	CycleFit
	// CycleMode changes how the picture is drawn: colour, 256 colours, ASCII.
	CycleMode
	// Bigger and Smaller change how much of the terminal the picture uses.
	Bigger
	Smaller
	// QualityUp and QualityDown change the quality of the video fetched, for
	// videos that come in several.
	QualityUp
	QualityDown
	// SeekBack and SeekForward jump by ten seconds.
	SeekBack
	SeekForward
	// Resize says the terminal's size may have changed.
	Resize
)

// ReadKeys turns what the viewer types into Actions until r ends or ctx is
// done. r is the terminal in raw mode, so each key arrives as it is pressed.
func ReadKeys(ctx context.Context, r io.Reader, out chan<- Action) {
	buf := make([]byte, 64)
	for {
		n, err := r.Read(buf)
		for _, a := range parseKeys(buf[:n]) {
			select {
			case out <- a:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			return
		}
	}
}

// parseKeys maps the bytes of one terminal read to Actions.
func parseKeys(b []byte) []Action {
	var actions []Action
	for i := 0; i < len(b); {
		c := b[i]
		if c == 0x1b {
			// A lone Esc quits. Esc [ or Esc O starts a key sequence, such as an
			// arrow key, that ends at the first byte from 0x40 to 0x7e.
			if i+1 == len(b) {
				actions = append(actions, Quit)
				i++
				continue
			}
			if b[i+1] == '[' || b[i+1] == 'O' {
				j := i + 2
				for j < len(b) && (b[j] < 0x40 || b[j] > 0x7e) {
					j++
				}
				if j < len(b) {
					switch b[j] {
					case 'C':
						actions = append(actions, SeekForward)
					case 'D':
						actions = append(actions, SeekBack)
					}
				}
				i = j + 1
				continue
			}
			i += 2 // Esc and a key together are Alt+key: not any of our keys
			continue
		}
		switch c {
		case 'q', 'Q', 0x03: // 0x03 is Ctrl-C, which raw mode no longer turns into a signal
			actions = append(actions, Quit)
		case ' ', 'p', 'P':
			actions = append(actions, Pause)
		case 'f', 'F':
			actions = append(actions, Fullscreen)
		case 'z', 'Z':
			actions = append(actions, CycleFit)
		case 'm', 'M':
			actions = append(actions, CycleMode)
		case '+', '=':
			actions = append(actions, Bigger)
		case '-', '_':
			actions = append(actions, Smaller)
		case ']':
			actions = append(actions, QualityUp)
		case '[':
			actions = append(actions, QualityDown)
		}
		i++
	}
	return actions
}
