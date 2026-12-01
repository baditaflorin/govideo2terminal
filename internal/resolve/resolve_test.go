package resolve

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestIsYouTube(t *testing.T) {
	yes := []string{
		"https://www.youtube.com/watch?v=YE7VzlLtp-4",
		"https://youtube.com/watch?v=YE7VzlLtp-4",
		"http://m.youtube.com/watch?v=YE7VzlLtp-4",
		"https://music.youtube.com/watch?v=YE7VzlLtp-4",
		"https://youtu.be/YE7VzlLtp-4",
		"https://www.youtube.com/shorts/abc123",
		"https://www.youtube.com/live/abc123",
		"https://www.youtube-nocookie.com/embed/abc123",
		"https://WWW.YouTube.com/watch?v=abc",
		// Pasted from an address bar that hides the scheme.
		"www.youtube.com/watch?v=YE7VzlLtp-4",
		"youtu.be/YE7VzlLtp-4",
	}
	for _, in := range yes {
		if !IsYouTube(in) {
			t.Errorf("IsYouTube(%q) = false", in)
		}
	}
	no := []string{
		"",
		"movie.mp4",
		"/home/me/youtube.com/movie.mp4",
		"https://example.com/watch?v=abc",
		"https://notyoutube.com/watch?v=abc",
		"https://youtube.com.evil.example/watch?v=abc",
		"https://example.com/youtube.com/watch?v=abc",
		"ftp://youtube.com/watch?v=abc",
		"file:///tmp/youtube.com",
	}
	for _, in := range no {
		if IsYouTube(in) {
			t.Errorf("IsYouTube(%q) = true", in)
		}
	}
}

func TestNormalize(t *testing.T) {
	tests := map[string]string{
		"youtu.be/abc":                   "https://youtu.be/abc",
		"www.youtube.com/watch?v=abc":    "https://www.youtube.com/watch?v=abc",
		"https://youtu.be/abc":           "https://youtu.be/abc",
		"movie.mp4":                      "movie.mp4",
		"example.com/video":              "example.com/video",
		"HTTP://example.com/video":       "HTTP://example.com/video",
		"youtube.com.evil.example/watch": "youtube.com.evil.example/watch",
	}
	for in, want := range tests {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestFormatSelector(t *testing.T) {
	want := "bv[height<=480][vcodec^=avc1]/bv[height<=480]/b[height<=480]/wv*"
	if got := formatSelector(480); got != want {
		t.Errorf("formatSelector(480) = %q; want %q", got, want)
	}
}

func TestParse(t *testing.T) {
	tests := []struct {
		name string
		json string
		want Result
	}{
		{
			name: "single stream",
			json: `{"title":"Big Buck Bunny","url":"https://rr1.googlevideo.com/videoplayback?x=1","vcodec":"avc1.4d401e","http_headers":{"User-Agent":"Mozilla/5.0 test","Accept":"*/*"}}`,
			want: Result{
				URL: "https://rr1.googlevideo.com/videoplayback?x=1", Title: "Big Buck Bunny",
				Headers: map[string]string{"User-Agent": "Mozilla/5.0 test", "Accept": "*/*"},
			},
		},
		{
			name: "merged selection: the video part wins over the audio part",
			json: `{"title":"T","requested_formats":[
				{"url":"https://a.example/audio","vcodec":"none","http_headers":{"User-Agent":"audio-agent"}},
				{"url":"https://v.example/video","vcodec":"vp9","http_headers":{"User-Agent":"video-agent"}}]}`,
			want: Result{URL: "https://v.example/video", Title: "T", Headers: map[string]string{"User-Agent": "video-agent"}},
		},
		{
			name: "top-level headers fill in what the chosen format lacks",
			json: `{"title":"T","http_headers":{"Accept-Language":"en","user-agent":"top-agent"},
				"requested_formats":[{"url":"https://v.example/video","vcodec":"vp9","http_headers":{"User-Agent":"video-agent"}}]}`,
			want: Result{URL: "https://v.example/video", Title: "T",
				Headers: map[string]string{"Accept-Language": "en", "User-Agent": "video-agent"}},
		},
		{
			name: "no headers at all",
			json: `{"url":"http://v.example/video"}`,
			want: Result{URL: "http://v.example/video", Headers: map[string]string{}},
		},
		{
			name: "an HLS manifest is a stream like any other",
			json: `{"title":"Live","url":"https://manifest.example/index.m3u8"}`,
			want: Result{URL: "https://manifest.example/index.m3u8", Title: "Live", Headers: map[string]string{}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parse([]byte(tt.json))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestRequestHeaders(t *testing.T) {
	got := requestHeaders(
		map[string]string{
			"Accept":          "text/html",
			"Host":            "evil.example",
			"Range":           "bytes=0-",
			"Content-Length":  "10",
			"Connection":      "keep-alive",
			"Accept-Encoding": "gzip",
			"X-Smuggle":       "a\r\nX-Injected: yes",
			"X-Bad Name":      "v",
			"X: Colon":        "v",
			"X-Empty":         "",
			"":                "v",
		},
		map[string]string{"accept": "*/*", "Sec-Fetch-Mode": "navigate"},
	)
	want := map[string]string{"accept": "*/*", "Sec-Fetch-Mode": "navigate"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requestHeaders = %v; want %v", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, json, want string
	}{
		{"not json", "WARNING: nothing", "parse yt-dlp output"},
		{"no stream", `{"title":"T"}`, "no video stream"},
		{"audio only", `{"requested_formats":[{"url":"https://a.example/a","vcodec":"none"}]}`, "no video stream"},
		{"local file", `{"url":"file:///etc/passwd"}`, "not an http(s) link"},
		{"other protocol", `{"url":"rtmp://example.com/live"}`, "not an http(s) link"},
		{"scheme-less path", `{"url":"/etc/passwd"}`, "not an http(s) link"},
		{"local file in a merged selection", `{"requested_formats":[{"url":"file:///etc/passwd","vcodec":"vp9"}]}`, "not an http(s) link"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parse([]byte(tt.json))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v; want one containing %q", err, tt.want)
			}
		})
	}
}

func TestExplain(t *testing.T) {
	tests := []struct {
		name, stderr string
		want         []string
	}{
		{
			name:   "keeps the error line and drops the noise",
			stderr: "[youtube] abc: Downloading webpage\nERROR: [youtube:tab] abc: Video unavailable\n",
			want:   []string{"yt-dlp: [youtube:tab] abc: Video unavailable"},
		},
		{
			name:   "several errors are joined",
			stderr: "ERROR: first\nERROR: second\n",
			want:   []string{"first; second"},
		},
		{
			name:   "bot check says what to do",
			stderr: "ERROR: [youtube] abc: Sign in to confirm you're not a bot\n",
			want:   []string{"sign in", "not a bot", "--cookies-from-browser"},
		},
		{
			name:   "no ERROR line: the text itself",
			stderr: "something odd happened\n",
			want:   []string{"yt-dlp: something odd happened"},
		},
		{
			name:   "nothing at all",
			stderr: "",
			want:   []string{"yt-dlp: failed without a message"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := explain([]byte(tt.stderr), "")
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("explain = %q; want it to contain %q", got, w)
				}
			}
		})
	}
}

// fakeYTDLP writes a yt-dlp stand-in that records its arguments to argsFile,
// prints stdout and exits with status.
func fakeYTDLP(t *testing.T, stdout, stderr string, status int) (path, argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake yt-dlp is a shell script")
	}
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	outFile := filepath.Join(dir, "stdout")
	errFile := filepath.Join(dir, "stderr")
	path = filepath.Join(dir, "yt-dlp")
	for file, content := range map[string]string{outFile: stdout, errFile: stderr} {
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo 2025.08.27; exit 0; fi\nfor a in \"$@\"; do printf '%%s\\n' \"$a\"; done > '%s'\ncat '%s'\ncat '%s' >&2\nexit %d\n",
		argsFile, outFile, errFile, status)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, argsFile
}

func TestResolve(t *testing.T) {
	path, argsFile := fakeYTDLP(t,
		`{"title":"Big Buck Bunny","url":"https://v.example/video","http_headers":{"User-Agent":"UA/1"}}`, "", 0)

	got, err := Resolve(context.Background(), path, "youtu.be/YE7VzlLtp-4", 360)
	if err != nil {
		t.Fatal(err)
	}
	want := Result{URL: "https://v.example/video", Title: "Big Buck Bunny", Headers: map[string]string{"User-Agent": "UA/1"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v; want %+v", got, want)
	}

	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	wantArgs := []string{
		"--no-playlist", "--no-warnings",
		"-f", "bv[height<=360][vcodec^=avc1]/bv[height<=360]/b[height<=360]/wv*",
		"-j",
		"--", "https://youtu.be/YE7VzlLtp-4",
	}
	if strings.Join(args, "\n") != strings.Join(wantArgs, "\n") {
		t.Errorf("yt-dlp got arguments\n%q\nwant\n%q", args, wantArgs)
	}
}

func TestResolveKeepsAnOptionLookingInputOutOfYtdlpsOptions(t *testing.T) {
	path, argsFile := fakeYTDLP(t, `{"url":"https://v.example/video"}`, "", 0)
	if _, err := Resolve(context.Background(), path, "--exec=touch /tmp/pwned", 480); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(argsFile)
	args := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if n := len(args); n < 2 || args[n-2] != "--" || args[n-1] != "--exec=touch /tmp/pwned" {
		t.Errorf("the input must come after --: %q", args)
	}
}

func TestResolveReportsYtdlpFailures(t *testing.T) {
	path, _ := fakeYTDLP(t, "", "WARNING: x\nERROR: [youtube] abc: Video unavailable\n", 1)
	_, err := Resolve(context.Background(), path, "https://youtu.be/abc", 480)
	if err == nil || !strings.Contains(err.Error(), "Video unavailable") {
		t.Errorf("error = %v; want one with yt-dlp's message", err)
	}
	if err != nil && strings.Contains(err.Error(), "WARNING") {
		t.Errorf("error %q carries yt-dlp's warning noise", err)
	}
}

func TestResolveSaysWhenYtdlpIsOutOfDate(t *testing.T) {
	// The exact failure an August 2025 yt-dlp gave on YouTube in December 2026.
	path, _ := fakeYTDLP(t, "", "ERROR: [youtube] YE7VzlLtp-4: The page needs to be reloaded.\n", 1)
	_, err := Resolve(context.Background(), path, "https://www.youtube.com/watch?v=YE7VzlLtp-4", 480)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"The page needs to be reloaded", "out of date", "2025.08.27", "brew upgrade yt-dlp", "yt-dlp -U"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestResolveDoesNotBlameAnOldVersionForOtherFailures(t *testing.T) {
	path, _ := fakeYTDLP(t, "", "ERROR: [youtube] abc: Video unavailable\n", 1)
	_, err := Resolve(context.Background(), path, "https://youtu.be/abc", 480)
	if err == nil || strings.Contains(err.Error(), "out of date") {
		t.Errorf("error = %v; an unavailable video says nothing about the yt-dlp version", err)
	}
}

func TestResolveRejectsAStreamThatIsNotNetwork(t *testing.T) {
	path, _ := fakeYTDLP(t, `{"url":"file:///etc/passwd"}`, "", 0)
	_, err := Resolve(context.Background(), path, "https://example.com/page", 480)
	if err == nil || !strings.Contains(err.Error(), "not an http(s) link") {
		t.Errorf("error = %v", err)
	}
}

func TestResolveWithAMissingProgram(t *testing.T) {
	_, err := Resolve(context.Background(), filepath.Join(t.TempDir(), "no-such-yt-dlp"), "https://youtu.be/abc", 480)
	if err == nil {
		t.Error("expected an error")
	}
}
