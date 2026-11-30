package render

import (
	"strconv"
	"sync"
)

// blocks draws two pixels per cell with the upper half block: the top pixel is
// the foreground colour and the bottom pixel is the background colour.
type blocks struct {
	// palette selects the xterm 256-colour palette instead of 24-bit colour.
	palette bool
}

const (
	upperHalf = "▀"
	// none is a colour key no real colour can have.
	none = ^uint32(0)
)

func (blocks) FrameSize(srcW, srcH, cols, rows int) (int, int) {
	cw, ch := fitCells(srcW, srcH, cols, rows)
	return cw, ch * 2
}

func (b blocks) Append(dst, rgb []byte, w, h int) []byte {
	for y := 0; y+1 < h; y += 2 {
		if y > 0 {
			dst = append(dst, "\r\n"...)
		}
		top := rgb[y*w*3 : (y+1)*w*3]
		bot := rgb[(y+1)*w*3 : (y+2)*w*3]
		fg, bg := none, none
		for x := 0; x < w; x++ {
			t, u := b.key(top[x*3:]), b.key(bot[x*3:])
			if t != fg || u != bg {
				dst = append(dst, "\x1b["...)
				if t != fg {
					dst = b.appendColor(dst, 38, t)
				}
				if u != bg {
					if t != fg {
						dst = append(dst, ';')
					}
					dst = b.appendColor(dst, 48, u)
				}
				dst = append(dst, 'm')
				fg, bg = t, u
			}
			dst = append(dst, upperHalf...)
		}
		dst = append(dst, "\x1b[0m"...)
	}
	return dst
}

func (blocks) Finish(dst []byte) []byte { return dst }

// key packs the colour of the pixel at p[0:3] so equal colours compare equal.
func (b blocks) key(p []byte) uint32 {
	if b.palette {
		return uint32(paletteLUT()[int(p[0]>>3)<<10|int(p[1]>>3)<<5|int(p[2]>>3)])
	}
	return uint32(p[0])<<16 | uint32(p[1])<<8 | uint32(p[2])
}

// appendColor appends one SGR colour parameter; base is 38 (foreground) or 48
// (background).
func (b blocks) appendColor(dst []byte, base int, key uint32) []byte {
	dst = strconv.AppendInt(dst, int64(base), 10)
	if b.palette {
		dst = append(dst, ";5;"...)
		return strconv.AppendUint(dst, uint64(key), 10)
	}
	dst = append(dst, ";2;"...)
	dst = strconv.AppendUint(dst, uint64(key>>16&0xff), 10)
	dst = append(dst, ';')
	dst = strconv.AppendUint(dst, uint64(key>>8&0xff), 10)
	dst = append(dst, ';')
	return strconv.AppendUint(dst, uint64(key&0xff), 10)
}

// paletteLUT maps a colour reduced to 5 bits per channel to its nearest
// xterm-256 palette index, so the per-pixel work in Append is one lookup.
var paletteLUT = sync.OnceValue(func() *[32768]uint8 {
	var lut [32768]uint8
	for r := 0; r < 32; r++ {
		for g := 0; g < 32; g++ {
			for b := 0; b < 32; b++ {
				lut[r<<10|g<<5|b] = nearest256(expand5(r), expand5(g), expand5(b))
			}
		}
	}
	return &lut
})

// expand5 scales a 5-bit channel back to 0..255.
func expand5(v int) int { return (v*255 + 15) / 31 }

var cubeLevels = [6]int{0, 95, 135, 175, 215, 255}

// nearest256 returns the index in the xterm 256-colour palette (colour cube
// 16..231 or grayscale ramp 232..255) closest to the colour. The 16 system
// colours are skipped: terminals let users redefine them.
func nearest256(r, g, b int) uint8 {
	ri, gi, bi := nearestCube(r), nearestCube(g), nearestCube(b)
	cubeDist := sq(r-cubeLevels[ri]) + sq(g-cubeLevels[gi]) + sq(b-cubeLevels[bi])

	step := min(max((r+g+b)/3-3, 0)/10, 23)
	level := 8 + 10*step
	grayDist := sq(r-level) + sq(g-level) + sq(b-level)

	if grayDist < cubeDist {
		return uint8(232 + step)
	}
	return uint8(16 + 36*ri + 6*gi + bi)
}

func nearestCube(v int) int {
	best := 0
	for i, level := range cubeLevels {
		if abs(v-level) < abs(v-cubeLevels[best]) {
			best = i
		}
	}
	return best
}

func sq(v int) int { return v * v }

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
