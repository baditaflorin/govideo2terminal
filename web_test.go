package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// clipServer serves a clip over HTTP, with range support, and remembers the
// headers of every request.
type clipServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []http.Header
}

func serveClip(t *testing.T, clip string) *clipServer {
	t.Helper()
	s := &clipServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Header.Clone())
		s.mu.Unlock()
		http.ServeFile(w, r, clip)
	}))
	t.Cleanup(s.Close)
	return s
}

// header returns the value of the named header on every request seen.
func (s *clipServer) header(name string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var values []string
	for _, h := range s.requests {
		values = append(values, h.Get(name))
	}
	return values
}

func (s *clipServer) userAgents() []string { return s.header("User-Agent") }

// fakeYTDLP writes a yt-dlp stand-in that records its arguments, prints
// stdout and exits with status.
func fakeYTDLP(t *testing.T, stdout string, status int) (path, argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake yt-dlp is a shell script")
	}
	dir := t.TempDir()
	argsFile = filepath.Join(dir, "args")
	outFile := filepath.Join(dir, "stdout")
	path = filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(outFile, []byte(stdout), 0o644); err != nil {
		t.Fatal(err)
	}
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do printf '%%s\\n' \"$a\"; done > '%s'\ncat '%s'\nexit %d\n",
		argsFile, outFile, status)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, argsFile
}

func playWeb(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb bytes.Buffer
	args = append([]string{"-cols", "20", "-rows", "6", "-frames", "2", "-fps", "10", "-mode", "ascii", "-stats"}, args...)
	code = run(context.Background(), args, &out, &errb, noEnv)
	return out.String(), errb.String(), code
}

func TestPlaysFromTheWebAndNamesItself(t *testing.T) {
	srv := serveClip(t, makeClip(t))

	stdout, stderr, code := playWeb(t, srv.URL+"/clip.mp4")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "\x1b[H") {
		t.Errorf("no frame drawn: %.100q", stdout)
	}
	agents := srv.userAgents()
	if len(agents) == 0 {
		t.Fatal("the server saw no request")
	}
	for _, ua := range agents {
		if !strings.HasPrefix(ua, "govideo2terminal/") || !strings.Contains(ua, "github.com/baditaflorin/govideo2terminal") {
			t.Errorf("request sent User-Agent %q; want govideo2terminal's own", ua)
		}
	}
}

func TestUserAgentFlag(t *testing.T) {
	srv := serveClip(t, makeClip(t))

	_, stderr, code := playWeb(t, "-user-agent", "Custom/9", srv.URL+"/clip.mp4")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, ua := range srv.userAgents() {
		if ua != "Custom/9" {
			t.Errorf("request sent User-Agent %q; want Custom/9", ua)
		}
	}
}

func TestPlaysAYouTubeLinkThroughYtdlp(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	fake, argsFile := fakeYTDLP(t, fmt.Sprintf(
		`{"title":"Fake video","url":%q,"http_headers":{"User-Agent":"FakeBrowser/1.0","Sec-Fetch-Mode":"navigate","Accept-Language":"en-us"}}`,
		srv.URL+"/clip.mp4"), 0)

	stdout, stderr, code := playWeb(t, "-ytdlp", fake, "https://www.youtube.com/watch?v=abc123")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "\x1b[H") {
		t.Errorf("no frame drawn: %.100q", stdout)
	}
	if !strings.Contains(stderr, "video: Fake video") {
		t.Errorf("stderr %q does not name the video", stderr)
	}

	// yt-dlp was asked for a 480p-or-smaller stream of that link.
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if got := args[len(args)-1]; got != "https://www.youtube.com/watch?v=abc123" {
		t.Errorf("yt-dlp was given %q", got)
	}
	if !strings.Contains(string(raw), "height<=480") {
		t.Errorf("yt-dlp was not limited to 480p: %q", args)
	}

	// The stream is fetched with every header yt-dlp reported: YouTube
	// refuses a request that has only some of them.
	agents := srv.userAgents()
	if len(agents) == 0 {
		t.Fatal("the server saw no request")
	}
	for _, ua := range agents {
		if ua != "FakeBrowser/1.0" {
			t.Errorf("request sent User-Agent %q; want yt-dlp's", ua)
		}
	}
	for name, want := range map[string]string{"Sec-Fetch-Mode": "navigate", "Accept-Language": "en-us"} {
		for _, got := range srv.header(name) {
			if got != want {
				t.Errorf("request sent %s %q; want %q", name, got, want)
			}
		}
	}
}

func TestUserAgentFlagReplacesYtdlpsAgentButKeepsItsOtherHeaders(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	fake, _ := fakeYTDLP(t, fmt.Sprintf(
		`{"url":%q,"http_headers":{"User-Agent":"FakeBrowser/1.0","Sec-Fetch-Mode":"navigate"}}`, srv.URL+"/clip.mp4"), 0)

	if _, stderr, code := playWeb(t, "-ytdlp", fake, "-user-agent", "Custom/9", "https://youtu.be/abc"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	for _, ua := range srv.userAgents() {
		if ua != "Custom/9" {
			t.Errorf("request sent User-Agent %q; want Custom/9", ua)
		}
	}
	for _, got := range srv.header("Sec-Fetch-Mode") {
		if got != "navigate" {
			t.Errorf("request sent Sec-Fetch-Mode %q; want navigate", got)
		}
	}
}

// quickRetries shortens the wait between probes of a refused stream.
func quickRetries(t *testing.T) {
	t.Helper()
	old := forbiddenDelay
	forbiddenDelay = 5 * time.Millisecond
	t.Cleanup(func() { forbiddenDelay = old })
}

func TestAResolvedStreamThatIsRefusedAtFirstIsRetried(t *testing.T) {
	clip := makeClip(t)
	forbiddenDelay = 150 * time.Millisecond
	t.Cleanup(func() { forbiddenDelay = 1500 * time.Millisecond })

	// Like YouTube: refuse the stream for a moment after it is handed out. The
	// five retries cover 750 ms, well past the 400 ms of refusal.
	opened := time.Now()
	var mu sync.Mutex
	refused := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if time.Since(opened) < 400*time.Millisecond {
			mu.Lock()
			refused++
			mu.Unlock()
			http.Error(w, "not yet", http.StatusForbidden)
			return
		}
		http.ServeFile(w, r, clip)
	}))
	t.Cleanup(srv.Close)
	fake, _ := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, srv.URL+"/clip.mp4"), 0)

	stdout, stderr, code := playWeb(t, "-ytdlp", fake, "https://youtu.be/abc")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "\x1b[H") {
		t.Errorf("no frame drawn: %.100q", stdout)
	}
	mu.Lock()
	defer mu.Unlock()
	if refused == 0 {
		t.Error("the server never refused a request, so the retry was not exercised")
	}
}

func TestAResolvedStreamThatStaysRefusedGivesUp(t *testing.T) {
	makeClip(t)
	quickRetries(t)
	var mu sync.Mutex
	requests := 0
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(refuse.Close)
	fake, _ := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, refuse.URL+"/v"), 0)

	_, stderr, code := playWeb(t, "-ytdlp", fake, "https://youtu.be/abc")
	if code != 1 || !strings.Contains(stderr, "403") {
		t.Errorf("exit %d, stderr %q; want exit 1 and the 403", code, stderr)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := forbiddenRetries + 1; requests < want {
		t.Errorf("the stream was requested %d times; want at least %d (one try and %d retries)", requests, want, forbiddenRetries)
	}
}

func TestErrorsAboutAResolvedStreamDoNotRepeatItsURL(t *testing.T) {
	makeClip(t) // skips without ffmpeg
	quickRetries(t)
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(refuse.Close)
	secret := "ip=203.0.113.9&sig=SECRET-TOKEN"
	fake, _ := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, refuse.URL+"/videoplayback?"+secret), 0)

	_, stderr, code := playWeb(t, "-ytdlp", fake, "https://youtu.be/abc")
	if code != 1 {
		t.Fatalf("exit %d; want 1: %s", code, stderr)
	}
	for _, leaked := range []string{"SECRET-TOKEN", "203.0.113.9", refuse.URL} {
		if strings.Contains(stderr, leaked) {
			t.Errorf("stderr repeats %q: %s", leaked, stderr)
		}
	}
	if !strings.Contains(stderr, "<stream URL>") || !strings.Contains(stderr, "403") {
		t.Errorf("stderr %q should say what failed without the URL", stderr)
	}
}

func TestErrorsAboutADirectURLKeepTheURL(t *testing.T) {
	makeClip(t)
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no", http.StatusForbidden)
	}))
	t.Cleanup(refuse.Close)

	_, stderr, code := playWeb(t, refuse.URL+"/mine.mp4")
	if code != 1 || !strings.Contains(stderr, refuse.URL) {
		t.Errorf("exit %d, stderr %q; the user's own URL belongs in the error", code, stderr)
	}
}

func TestMaxHeightIsPassedToYtdlp(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	fake, argsFile := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, srv.URL+"/clip.mp4"), 0)

	if _, stderr, code := playWeb(t, "-ytdlp", fake, "-max-height", "144", "https://youtu.be/abc"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	raw, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(raw), "height<=144") {
		t.Errorf("yt-dlp arguments %q do not carry -max-height", raw)
	}
}

func TestResolveFlagSendsOtherSitesThroughYtdlp(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	fake, argsFile := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, srv.URL+"/clip.mp4"), 0)

	if _, stderr, code := playWeb(t, "-ytdlp", fake, "-resolve", "https://vimeo.example/123"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(argsFile); err != nil {
		t.Errorf("yt-dlp was not run: %v", err)
	}
}

func TestNonYouTubeLinkIsNotSentThroughYtdlpByDefault(t *testing.T) {
	srv := serveClip(t, makeClip(t))
	fake, argsFile := fakeYTDLP(t, `{"url":"https://unused.example/v"}`, 0)

	if _, stderr, code := playWeb(t, "-ytdlp", fake, srv.URL+"/clip.mp4"); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if _, err := os.Stat(argsFile); err == nil {
		t.Error("yt-dlp ran for a direct video link")
	}
}

func TestYouTubeLinkWithoutYtdlp(t *testing.T) {
	makeClip(t) // skips without ffmpeg
	_, stderr, code := playWeb(t, "-ytdlp", filepath.Join(t.TempDir(), "no-such-yt-dlp"), "https://youtu.be/abc")
	if code != 1 {
		t.Errorf("exit %d; want 1", code)
	}
	for _, want := range []string{"yt-dlp", "not found", "install it", "-ytdlp"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr %q does not contain %q", stderr, want)
		}
	}
}

func TestYtdlpFailureIsReported(t *testing.T) {
	makeClip(t)
	fake, _ := fakeYTDLP(t, "", 1)
	_, stderr, code := playWeb(t, "-ytdlp", fake, "https://youtu.be/abc")
	if code != 1 || !strings.Contains(stderr, "yt-dlp") {
		t.Errorf("exit %d, stderr %q; want exit 1 and a yt-dlp message", code, stderr)
	}
}

func TestResolvedLocalFileIsRefused(t *testing.T) {
	clip := makeClip(t)
	fake, _ := fakeYTDLP(t, fmt.Sprintf(`{"url":%q}`, "file://"+clip), 0)

	stdout, stderr, code := playWeb(t, "-ytdlp", fake, "https://youtu.be/abc")
	if code != 1 || !strings.Contains(stderr, "not an http(s) link") {
		t.Errorf("exit %d, stderr %q; want a refusal", code, stderr)
	}
	if stdout != "" {
		t.Errorf("drew %.60q although the stream was refused", stdout)
	}
}
