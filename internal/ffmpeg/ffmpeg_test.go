package ffmpeg

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestParseProbe(t *testing.T) {
	tests := []struct {
		name string
		json string
		want Info
	}{
		{
			name: "plain stream",
			json: `{"streams":[{"width":1920,"height":1080,"avg_frame_rate":"30000/1001","r_frame_rate":"30000/1001","duration":"10.5"}],"format":{"duration":"10.6"}}`,
			want: Info{Width: 1920, Height: 1080, FPS: 30000.0 / 1001, Duration: 10.5},
		},
		{
			name: "display matrix rotation swaps the size",
			json: `{"streams":[{"width":1920,"height":1080,"avg_frame_rate":"30/1","side_data_list":[{"side_data_type":"Display Matrix","rotation":-90}]}]}`,
			want: Info{Width: 1080, Height: 1920, FPS: 30},
		},
		{
			name: "rotation written as a string",
			json: `{"streams":[{"width":1920,"height":1080,"avg_frame_rate":"30/1","side_data_list":[{"rotation":"270"}]}]}`,
			want: Info{Width: 1080, Height: 1920, FPS: 30},
		},
		{
			name: "rotate tag swaps the size",
			json: `{"streams":[{"width":1280,"height":720,"avg_frame_rate":"25/1","tags":{"rotate":"90"}}]}`,
			want: Info{Width: 720, Height: 1280, FPS: 25},
		},
		{
			name: "half turn keeps the size",
			json: `{"streams":[{"width":1280,"height":720,"avg_frame_rate":"25/1","tags":{"rotate":"180"}}]}`,
			want: Info{Width: 1280, Height: 720, FPS: 25},
		},
		{
			name: "average rate of 0/0 falls back to the nominal rate",
			json: `{"streams":[{"width":640,"height":360,"avg_frame_rate":"0/0","r_frame_rate":"25/1"}]}`,
			want: Info{Width: 640, Height: 360, FPS: 25},
		},
		{
			name: "no rate at all",
			json: `{"streams":[{"width":640,"height":360}]}`,
			want: Info{Width: 640, Height: 360},
		},
		{
			name: "duration falls back to the container",
			json: `{"streams":[{"width":640,"height":360,"avg_frame_rate":"24/1"}],"format":{"duration":"3.25"}}`,
			want: Info{Width: 640, Height: 360, FPS: 24, Duration: 3.25},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseProbe([]byte(tt.json))
			if err != nil {
				t.Fatal(err)
			}
			if got.Width != tt.want.Width || got.Height != tt.want.Height ||
				math.Abs(got.FPS-tt.want.FPS) > 1e-9 || math.Abs(got.Duration-tt.want.Duration) > 1e-9 {
				t.Errorf("got %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestParseProbeErrors(t *testing.T) {
	tests := []struct {
		name, json, want string
	}{
		{"no streams", `{"streams":[]}`, "no video stream"},
		{"audio only", `{}`, "no video stream"},
		{"no dimensions", `{"streams":[{"avg_frame_rate":"25/1"}]}`, "no dimensions"},
		{"not json", `ffprobe: oops`, "parse ffprobe output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseProbe([]byte(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want one containing %q", err, tt.want)
			}
		})
	}
}

func TestParseRate(t *testing.T) {
	tests := map[string]float64{
		"30000/1001": 30000.0 / 1001,
		"25/1":       25,
		"25":         25,
		"0/0":        0,
		"30/0":       0,
		"-5/1":       0,
		"":           0,
		"abc":        0,
		"NaN":        0,
	}
	for in, want := range tests {
		if got := parseRate(in); math.Abs(got-want) > 1e-9 {
			t.Errorf("parseRate(%q) = %v; want %v", in, got, want)
		}
	}
}

func TestArgs(t *testing.T) {
	o := Options{Path: "ffmpeg", Input: Input{Location: "in.mp4"}, Start: 1.5, FPS: 29.97, Width: 80, Height: 44}
	want := []string{
		"-hide_banner", "-loglevel", "warning", "-nostdin",
		"-ss", "1.5",
		"-i", "in.mp4",
		"-map", "0:v:0",
		"-vf", "fps=29.97,scale=80:44:flags=area",
		"-f", "rawvideo", "-pix_fmt", "rgb24",
		"pipe:1",
	}
	if got := o.args(); !reflect.DeepEqual(got, want) {
		t.Errorf("args =\n%q\nwant\n%q", got, want)
	}
}

func TestFilter(t *testing.T) {
	o := Options{FPS: 24, Width: 80, Height: 44}
	if got, want := o.filter(), "fps=24,scale=80:44:flags=area"; got != want {
		t.Errorf("filter = %q; want %q", got, want)
	}
	o.Fill = true
	want := "fps=24,scale=80:44:force_original_aspect_ratio=increase:flags=area,crop=80:44"
	if got := o.filter(); got != want {
		t.Errorf("filter with Fill = %q; want %q", got, want)
	}
}

func TestArgsWithoutStart(t *testing.T) {
	for _, a := range (Options{Input: Input{Location: "in.mp4"}, FPS: 10, Width: 2, Height: 2}).args() {
		if a == "-ss" {
			t.Error("-ss passed although Start is 0")
		}
	}
}

func TestArgsKeepAnInputThatLooksLikeAFlagAsAnInput(t *testing.T) {
	args := (Options{Input: Input{Location: "-version"}, FPS: 10, Width: 2, Height: 2}).args()
	for i, a := range args {
		if a == "-version" && args[i-1] != "-i" {
			t.Errorf("input %q is not directly after -i: %q", a, args)
		}
	}
}

func TestInputArgs(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want []string
	}{
		{
			name: "plain file",
			in:   Input{Location: "movie.mp4"},
			want: []string{"-i", "movie.mp4"},
		},
		{
			name: "user agent is not passed for a file, which would not use it",
			in:   Input{Location: "movie.mp4", UserAgent: "agent/1"},
			want: []string{"-i", "movie.mp4"},
		},
		{
			name: "user agent is passed for a web location",
			in:   Input{Location: "https://example.com/v.webm", UserAgent: "agent/1"},
			want: []string{"-user_agent", "agent/1", "-i", "https://example.com/v.webm"},
		},
		{
			name: "web scheme is matched without regard to case",
			in:   Input{Location: "HTTP://example.com/v.webm", UserAgent: "agent/1"},
			want: []string{"-user_agent", "agent/1", "-i", "HTTP://example.com/v.webm"},
		},
		{
			name: "headers are sent as CRLF-ended lines, in a fixed order",
			in: Input{Location: "https://example.com/v.mp4",
				Headers: map[string]string{"Sec-Fetch-Mode": "navigate", "Accept": "text/html"}},
			want: []string{"-headers", "Accept: text/html\r\nSec-Fetch-Mode: navigate\r\n", "-i", "https://example.com/v.mp4"},
		},
		{
			name: "a User-Agent header replaces the user agent option",
			in: Input{Location: "https://example.com/v.mp4", UserAgent: "ours/1",
				Headers: map[string]string{"user-agent": "theirs/2"}},
			want: []string{"-headers", "user-agent: theirs/2\r\n", "-i", "https://example.com/v.mp4"},
		},
		{
			name: "the user agent option still applies when the headers have none",
			in: Input{Location: "https://example.com/v.mp4", UserAgent: "ours/1",
				Headers: map[string]string{"Accept": "*/*"}},
			want: []string{"-headers", "Accept: */*\r\n", "-user_agent", "ours/1", "-i", "https://example.com/v.mp4"},
		},
		{
			name: "headers are not passed for a file",
			in:   Input{Location: "movie.mp4", Headers: map[string]string{"Accept": "*/*"}},
			want: []string{"-i", "movie.mp4"},
		},
		{
			name: "network only restricts the protocols",
			in:   Input{Location: "https://example.com/v.webm", NetworkOnly: true},
			want: []string{"-protocol_whitelist", "http,https,tcp,tls,crypto,httpproxy", "-i", "https://example.com/v.webm"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.in.args(); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("args = %q; want %q", got, tt.want)
			}
		})
	}
}

func TestHeadKeepsTheFirstBytes(t *testing.T) {
	h := &head{max: 5}
	for _, s := range []string{"ab", "cdefg", "hij"} {
		n, err := h.Write([]byte(s))
		if n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if got := h.String(); got != "abcde" {
		t.Errorf("head = %q", got)
	}
}
