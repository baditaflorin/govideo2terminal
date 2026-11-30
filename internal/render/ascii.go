package render

// ascii draws one pixel per cell as a character from a dark-to-light ramp. It
// uses no escape sequences, so it works on any terminal.
type ascii struct{}

var ramp = []byte(" .:-=+*#%@")

func (ascii) FrameSize(srcW, srcH, cols, rows int) (int, int) {
	return fitCells(srcW, srcH, cols, rows)
}

func (ascii) Append(dst, rgb []byte, w, h int) []byte {
	for y := 0; y < h; y++ {
		if y > 0 {
			dst = append(dst, "\r\n"...)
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
