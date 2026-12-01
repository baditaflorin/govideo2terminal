package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/baditaflorin/govideo2terminal/internal/examples"
)

// withExamples makes lookupExample find only the given examples, for one test.
func withExamples(t *testing.T, list ...examples.Example) {
	t.Helper()
	old := lookupExample
	lookupExample = func(name string) (examples.Example, bool) {
		for _, e := range list {
			if e.Name == name {
				return e, true
			}
		}
		return examples.Example{}, false
	}
	t.Cleanup(func() { lookupExample = old })
}

func TestExamplesFlagListsThemAndNeedsNoVideo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"-examples"}, &stdout, &stderr, noEnv); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	for _, want := range []string{"govideo2terminal demo", "sintel-trailer", "tears-of-steel", "big-buck-bunny-youtube", "CC BY 3.0"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("the list lacks %q:\n%s", want, stdout.String())
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr: %s", stderr.String())
	}
}

func TestUsageMentionsTheDemo(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), nil, &stdout, &stderr, noEnv); code != 2 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"govideo2terminal demo", "-examples", "-fullscreen", "-fit", "-scale"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("the usage text lacks %q", want)
		}
	}
}

func TestNewFlagsAreChecked(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown fit", []string{"-fit", "zoom", "-cols", "10", "-rows", "5", "a.mp4"}, `unknown -fit "zoom"`},
		{"scale of zero", []string{"-scale", "0", "-cols", "10", "-rows", "5", "a.mp4"}, "-scale must be from 1 to 100"},
		{"scale above 100", []string{"-scale", "101", "-cols", "10", "-rows", "5", "a.mp4"}, "-scale must be from 1 to 100"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), tt.args, &stdout, &stderr, noEnv)
			if code != 2 || !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("exit %d, stderr %q; want exit 2 with %q", code, stderr.String(), tt.want)
			}
		})
	}
}

func TestEveryFitIsAccepted(t *testing.T) {
	clip := makeClip(t)
	for _, fit := range []string{"fit", "fill", "stretch"} {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(),
			[]string{"-cols", "30", "-rows", "10", "-frames", "2", "-mode", "ascii", "-fit", fit, clip},
			&stdout, &stderr, noEnv)
		if code != 0 {
			t.Errorf("-fit %s: exit %d: %s", fit, code, stderr.String())
		}
	}
}

func TestFillAndStretchUseTheWholeSpace(t *testing.T) {
	clip := makeClip(t)
	rowsOf := func(fit string) int {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(),
			[]string{"-cols", "40", "-rows", "20", "-frames", "1", "-mode", "ascii", "-fit", fit, clip},
			&stdout, &stderr, noEnv)
		if code != 0 {
			t.Fatalf("-fit %s: exit %d: %s", fit, code, stderr.String())
		}
		frame, _, _ := strings.Cut(strings.SplitN(stdout.String(), "\x1b[H", 2)[1], "\x1b[?2026l")
		return len(strings.Split(frame, "\r\n"))
	}
	// 160x90 in 40x20: the whole picture takes 11 rows; filling takes all 20.
	if got := rowsOf("fit"); got != 11 {
		t.Errorf("fit drew %d rows; want 11", got)
	}
	for _, fit := range []string{"fill", "stretch"} {
		if got := rowsOf(fit); got != 20 {
			t.Errorf("%s drew %d rows; want all 20", fit, got)
		}
	}
}

func TestScaleShrinksThePicture(t *testing.T) {
	clip := makeClip(t)
	rowsOf := func(scale string) int {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(),
			[]string{"-cols", "80", "-rows", "40", "-frames", "1", "-mode", "ascii", "-scale", scale, clip},
			&stdout, &stderr, noEnv)
		if code != 0 {
			t.Fatalf("-scale %s: exit %d: %s", scale, code, stderr.String())
		}
		frame, _, _ := strings.Cut(strings.SplitN(stdout.String(), "\x1b[H", 2)[1], "\x1b[?2026l")
		return len(strings.Split(frame, "\r\n"))
	}
	full, half := rowsOf("100"), rowsOf("50")
	if half >= full {
		t.Errorf("at 50%% the picture is %d rows, at 100%% it is %d", half, full)
	}
}

func TestPlaysAnExampleByName(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	withExamples(t, examples.Example{
		Name: "demo", Title: "Test clip", Location: srv.URL + "/clip.mp4", Credit: "(c) the tests, CC BY",
	})

	stdout, stderr, code := playWeb(t, "demo")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "\x1b[H") {
		t.Errorf("no frame drawn: %.100q", stdout)
	}
	if !strings.Contains(stderr, "video: Test clip") {
		t.Errorf("stderr %q does not name the example", stderr)
	}
	// The films' licence asks for credit, and the screen is back to normal.
	if !strings.Contains(stderr, "Test clip: (c) the tests, CC BY") {
		t.Errorf("stderr %q does not credit the film", stderr)
	}
	if agents := srv.userAgents(); len(agents) == 0 {
		t.Error("the server saw no request: the example's address was not used")
	}
}

func TestAFileBeatsAnExampleOfTheSameName(t *testing.T) {
	clip := makeClip(t)
	data, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "demo"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	withExamples(t, examples.Example{
		Name: "demo", Title: "Network demo", Location: "https://example.invalid/never.mp4", Credit: "x",
	})

	stdout, stderr, code := playWeb(t, "demo")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "\x1b[H") || strings.Contains(stderr, "Network demo") {
		t.Errorf("the local file called demo should play, not the example: %s", stderr)
	}
}

func TestExampleStartIsUsedUnlessTheUserGivesOne(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	// The example begins 99 seconds in, far past the end of a one second clip.
	withExamples(t, examples.Example{
		Name: "late", Title: "Late", Location: srv.URL + "/clip.mp4", Credit: "x", Start: 99,
	})

	if _, stderr, code := playWeb(t, "late"); code != 1 || !strings.Contains(stderr, "no frames") {
		t.Errorf("exit %d, stderr %q; the example's own start should apply", code, stderr)
	}
	if _, stderr, code := playWeb(t, "-start", "0", "late"); code != 0 {
		t.Errorf("-start 0 should override the example's: exit %d: %s", code, stderr)
	}
}

func TestAnUnknownNameIsTreatedAsAFile(t *testing.T) {
	makeClip(t) // skips without ffmpeg
	withExamples(t)
	_, stderr, code := playWeb(t, "not-an-example-or-a-file")
	if code != 1 || !strings.Contains(stderr, "ffprobe") {
		t.Errorf("exit %d, stderr %q; want a probe failure for the missing file", code, stderr)
	}
}

func TestDisplayName(t *testing.T) {
	tests := map[string]string{
		"/home/me/films/movie.mp4":                  "movie.mp4",
		"movie.mp4":                                 "movie.mp4",
		"https://example.com/a/b/clip.webm":         "clip.webm",
		"https://example.com/a/b/clip.webm?x=1&y=2": "clip.webm",
		"https://example.com/":                      "example.com",
		"https://example.com":                       "example.com",
		"http://127.0.0.1:8080/video.mp4":           "video.mp4",
	}
	for in, want := range tests {
		if got := displayName(in); got != want {
			t.Errorf("displayName(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestContainsAndPick(t *testing.T) {
	if !contains([]string{"a", "b"}, "b") || contains([]string{"a", "b"}, "c") {
		t.Error("contains is wrong")
	}
	if pick(0, 80) != 80 || pick(100, 80) != 80 || pick(60, 80) != 60 {
		t.Error("pick is wrong")
	}
}
