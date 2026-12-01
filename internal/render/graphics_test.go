package render

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"image/jpeg"
	"io"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

func TestITerm2(t *testing.T) {
	const w, h = 4 * cellPxW, 2 * cellPxH
	frame := make([]byte, w*h*3)
	for i := range frame {
		frame[i] = byte(i)
	}
	out := string((&iterm2{}).Append(nil, frame, w, h, 1))

	const prefix = "\x1b]1337;File=inline=1;size="
	if !strings.HasPrefix(out, prefix) || !strings.HasSuffix(out, "\a") {
		t.Fatalf("not an iTerm2 inline image sequence: %.80q", out)
	}
	header, b64, ok := strings.Cut(strings.TrimSuffix(out, "\a"), ":")
	if !ok {
		t.Fatal("no payload separator")
	}
	size, rest, _ := strings.Cut(strings.TrimPrefix(header, prefix), ";")
	if rest != "width=4;height=2;preserveAspectRatio=0" {
		t.Errorf("arguments = %q", rest)
	}
	img, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	if size != strconv.Itoa(len(img)) {
		t.Errorf("size argument %s, payload is %d bytes", size, len(img))
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		t.Fatalf("payload is not a JPEG: %v", err)
	}
	if cfg.Width != w || cfg.Height != h {
		t.Errorf("image is %dx%d; want %dx%d", cfg.Width, cfg.Height, w, h)
	}
}

func TestITerm2ReusesItsScratchBuffers(t *testing.T) {
	r := &iterm2{}
	frame := make([]byte, 16*16*3)
	first := string(r.Append(nil, frame, 16, 16, 1))
	second := string(r.Append(nil, frame, 16, 16, 1))
	if first != second {
		t.Error("the same frame produced different output the second time")
	}
}

func TestKitty(t *testing.T) {
	const w, h = 8 * cellPxW, 8 * cellPxH
	// Noise does not compress, so the payload spans several chunks.
	frame := make([]byte, w*h*3)
	rand.New(rand.NewSource(1)).Read(frame)

	r := &kitty{}
	out := r.Append(nil, frame, w, h, 1)

	var controls, payloads []string
	for _, seq := range strings.Split(string(out), "\x1b\\") {
		if seq == "" {
			continue
		}
		if !strings.HasPrefix(seq, "\x1b_G") {
			t.Fatalf("sequence does not start an APC graphics command: %.40q", seq)
		}
		ctl, payload, ok := strings.Cut(strings.TrimPrefix(seq, "\x1b_G"), ";")
		if !ok {
			t.Fatalf("no payload in %.40q", seq)
		}
		controls = append(controls, ctl)
		payloads = append(payloads, payload)
	}
	if len(controls) < 3 {
		t.Fatalf("expected the frame to be split into several chunks, got %d", len(controls))
	}

	wantFirst := "a=T,f=24,o=z,s=64,v=128,i=1,p=1,c=8,r=8,C=1,q=2,m=1"
	if controls[0] != wantFirst {
		t.Errorf("first chunk controls = %q; want %q", controls[0], wantFirst)
	}
	for i := 1; i < len(controls)-1; i++ {
		if controls[i] != "q=2,m=1" {
			t.Errorf("chunk %d controls = %q", i, controls[i])
		}
	}
	if last := controls[len(controls)-1]; last != "q=2,m=0" {
		t.Errorf("last chunk controls = %q", last)
	}
	for i, p := range payloads {
		if len(p) > kittyChunk {
			t.Errorf("chunk %d is %d bytes, over the %d limit", i, len(p), kittyChunk)
		}
		if i < len(payloads)-1 && len(p) != kittyChunk {
			t.Errorf("chunk %d is %d bytes; only the last chunk may be short", i, len(p))
		}
	}

	raw, err := base64.StdEncoding.DecodeString(strings.Join(payloads, ""))
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, frame) {
		t.Error("the decoded payload is not the frame that went in")
	}

	// A second frame must not be corrupted by state left from the first.
	again := r.Append(nil, frame, w, h, 1)
	if !bytes.Equal(again, out) {
		t.Error("the same frame produced different output the second time")
	}
}

func TestKittySmallFrameIsOneChunk(t *testing.T) {
	out := string((&kitty{}).Append(nil, make([]byte, 16*16*3), 16, 16, 1))
	if strings.Count(out, "\x1b_G") != 1 || !strings.Contains(out, "m=0;") {
		t.Errorf("expected a single final chunk, got %.100q", out)
	}
}

func TestKittyFinishDeletesPlacements(t *testing.T) {
	if got := string((&kitty{}).Finish(nil)); got != "\x1b_Ga=d,d=A,q=2\x1b\\" {
		t.Errorf("Finish = %q", got)
	}
}
