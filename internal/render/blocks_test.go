package render

import "testing"

func rgb(px ...[3]byte) []byte {
	out := make([]byte, 0, len(px)*3)
	for _, p := range px {
		out = append(out, p[:]...)
	}
	return out
}

var (
	red   = [3]byte{255, 0, 0}
	green = [3]byte{0, 255, 0}
	blue  = [3]byte{0, 0, 255}
)

func TestTrueColorBlocks(t *testing.T) {
	tests := []struct {
		name string
		w, h int
		px   [][3]byte
		want string
	}{
		{
			name: "one cell",
			w:    1, h: 2,
			px:   [][3]byte{red, blue},
			want: "\x1b[38;2;255;0;0;48;2;0;0;255m▀\x1b[0m",
		},
		{
			name: "same colours are set once",
			w:    2, h: 2,
			px:   [][3]byte{red, red, blue, blue},
			want: "\x1b[38;2;255;0;0;48;2;0;0;255m▀▀\x1b[0m",
		},
		{
			name: "only the changed colour is set",
			w:    2, h: 2,
			px:   [][3]byte{red, red, blue, green},
			want: "\x1b[38;2;255;0;0;48;2;0;0;255m▀\x1b[48;2;0;255;0m▀\x1b[0m",
		},
		{
			name: "each row starts from a clean state",
			w:    1, h: 4,
			px:   [][3]byte{red, blue, red, green},
			want: "\x1b[38;2;255;0;0;48;2;0;0;255m▀\x1b[0m\r\n\x1b[38;2;255;0;0;48;2;0;255;0m▀\x1b[0m",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(blocks{}.Append(nil, rgb(tt.px...), tt.w, tt.h, 1))
			if got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestPaletteBlocks(t *testing.T) {
	got := string(blocks{palette: true}.Append(nil, rgb(red, blue), 1, 2, 1))
	want := "\x1b[38;5;196;48;5;21m▀\x1b[0m"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestAppendKeepsExistingBytes(t *testing.T) {
	got := string(blocks{}.Append([]byte("abc"), rgb(red, blue), 1, 2, 1))
	if got[:3] != "abc" {
		t.Errorf("Append overwrote dst: %q", got)
	}
}

func TestNearest256(t *testing.T) {
	tests := []struct {
		name    string
		r, g, b int
		want    uint8
	}{
		{"red", 255, 0, 0, 196},
		{"blue", 0, 0, 255, 21},
		{"black", 0, 0, 0, 16},
		{"white", 255, 255, 255, 231},
		{"mid gray uses the gray ramp", 128, 128, 128, 244},
		{"near black uses the gray ramp", 10, 10, 10, 232},
		{"cube colour", 95, 135, 175, 16 + 36*1 + 6*2 + 3},
	}
	for _, tt := range tests {
		if got := nearest256(tt.r, tt.g, tt.b); got != tt.want {
			t.Errorf("%s: nearest256(%d,%d,%d) = %d; want %d", tt.name, tt.r, tt.g, tt.b, got, tt.want)
		}
	}
}

func TestPaletteLookupMatchesNearest256(t *testing.T) {
	lut := paletteLUT()
	for _, q := range [][3]int{{0, 0, 0}, {31, 31, 31}, {31, 0, 0}, {10, 20, 30}, {16, 16, 16}, {3, 3, 3}} {
		want := nearest256(expand5(q[0]), expand5(q[1]), expand5(q[2]))
		if got := lut[q[0]<<10|q[1]<<5|q[2]]; got != want {
			t.Errorf("LUT%v = %d; want %d", q, got, want)
		}
	}
}

func TestASCII(t *testing.T) {
	white, black := [3]byte{255, 255, 255}, [3]byte{0, 0, 0}
	got := string(ascii{}.Append(nil, rgb(white, black, black, white), 2, 2, 1))
	if want := "@ \r\n @"; got != want {
		t.Errorf("got %q; want %q", got, want)
	}
}

func TestASCIIRampCoversEveryLuma(t *testing.T) {
	for v := 0; v <= 255; v++ {
		out := ascii{}.Append(nil, rgb([3]byte{byte(v), byte(v), byte(v)}), 1, 1, 1)
		if len(out) != 1 {
			t.Fatalf("luma %d produced %q", v, out)
		}
	}
}
