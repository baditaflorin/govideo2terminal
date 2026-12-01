package render

// ascii draws one pixel per cell as a character from a dark-to-light ramp. It
// uses no colour, so it works on any terminal.
type ascii struct{}

var ramp = []byte(" .:-=+*#%@")

func (ascii) PixelSize(cw, ch int) (int, int) { return cw, ch }

func (ascii) Spare() int { return 0 }

func (ascii) Append(dst, rgb []byte, w, h, col int) []byte {
	for y := 0; y < h; y++ {
		if y > 0 {
			dst = rowBreak(dst, col)
		}
		row := rgb[y*w*3 : (y+1)*w*3]
		for x := 0; x < w; x++ {
			r, g, b := int(row[x*3]), int(row[x*3+1]), int(row[x*3+2])
			luma := (299*r + 587*g + 114*b) / 1000
			dst = append(dst, ramp[luma*(len(ramp)-1)/255])
		}
	}
	return dst
}

func (ascii) Finish(dst []byte) []byte { return dst }
