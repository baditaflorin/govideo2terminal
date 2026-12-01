package render

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"strconv"
)

// The graphics modes send real pixels, so they pick a pixel size per cell.
// 8x16 matches the common 1:2 cell shape; the terminal scales the image to the
// cell grid it is told to fill.
const (
	cellPxW = 8
	cellPxH = 16

	jpegQuality = 80

	// kittyChunk is the largest base64 payload the kitty protocol allows in
	// one escape sequence.
	kittyChunk = 4096
)

func graphicsSize(cw, ch int) (int, int) { return cw * cellPxW, ch * cellPxH }

// iterm2 sends every frame as an inline JPEG using the iTerm2 image protocol.
type iterm2 struct {
	img *image.RGBA
	buf bytes.Buffer
}

func (*iterm2) PixelSize(cw, ch int) (int, int) { return graphicsSize(cw, ch) }

// Spare is 1: iTerm2 moves the cursor to the line after an image, which on the
// last row of the screen would scroll it.
func (*iterm2) Spare() int { return 1 }

func (r *iterm2) Append(dst, rgb []byte, w, h, _ int) []byte {
	if r.img == nil || r.img.Rect.Dx() != w || r.img.Rect.Dy() != h {
		r.img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	pix := r.img.Pix
	for i, j := 0, 0; i+2 < len(rgb) && j+3 < len(pix); i, j = i+3, j+4 {
		pix[j], pix[j+1], pix[j+2], pix[j+3] = rgb[i], rgb[i+1], rgb[i+2], 0xff
	}
	r.buf.Reset()
	if err := jpeg.Encode(&r.buf, r.img, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return dst
	}
	dst = append(dst, "\x1b]1337;File=inline=1;size="...)
	dst = strconv.AppendInt(dst, int64(r.buf.Len()), 10)
	dst = append(dst, ";width="...)
	dst = strconv.AppendInt(dst, int64(w/cellPxW), 10)
	dst = append(dst, ";height="...)
	dst = strconv.AppendInt(dst, int64(h/cellPxH), 10)
	dst = append(dst, ";preserveAspectRatio=0:"...)
	dst = base64.StdEncoding.AppendEncode(dst, r.buf.Bytes())
	return append(dst, '\a')
}

func (*iterm2) Finish(dst []byte) []byte { return dst }

// kitty sends every frame as zlib-compressed RGB using the kitty graphics
// protocol. All frames reuse one image id and placement id, so each frame
// replaces the previous one.
type kitty struct {
	zbuf bytes.Buffer
	zw   *zlib.Writer
	b64  []byte
}

func (*kitty) PixelSize(cw, ch int) (int, int) { return graphicsSize(cw, ch) }

// Spare is 0: every frame says C=1, so the cursor stays where it was.
func (*kitty) Spare() int { return 0 }

func (k *kitty) Append(dst, rgb []byte, w, h, _ int) []byte {
	k.zbuf.Reset()
	if k.zw == nil {
		k.zw, _ = zlib.NewWriterLevel(&k.zbuf, zlib.BestSpeed)
	} else {
		k.zw.Reset(&k.zbuf)
	}
	if _, err := k.zw.Write(rgb); err != nil {
		return dst
	}
	if err := k.zw.Close(); err != nil {
		return dst
	}
	k.b64 = base64.StdEncoding.AppendEncode(k.b64[:0], k.zbuf.Bytes())

	payload := k.b64
	for first := true; len(payload) > 0; first = false {
		chunk := payload[:min(len(payload), kittyChunk)]
		payload = payload[len(chunk):]
		more := 0
		if len(payload) > 0 {
			more = 1
		}
		dst = append(dst, "\x1b_G"...)
		if first {
			dst = fmt.Appendf(dst, "a=T,f=24,o=z,s=%d,v=%d,i=1,p=1,c=%d,r=%d,C=1,q=2,m=%d",
				w, h, w/cellPxW, h/cellPxH, more)
		} else {
			dst = fmt.Appendf(dst, "q=2,m=%d", more)
		}
		dst = append(dst, ';')
		dst = append(dst, chunk...)
		dst = append(dst, "\x1b\\"...)
	}
	return dst
}

// Finish deletes every image placement so nothing is left on screen.
func (*kitty) Finish(dst []byte) []byte {
	return append(dst, "\x1b_Ga=d,d=A,q=2\x1b\\"...)
}
