package main

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func noEnv(string) string { return "" }

// makeClip writes a one-second 160x90 test pattern, or skips the test when
// ffmpeg is not installed.
func makeClip(t *testing.T) string {
	t.Helper()
	ffmpegPath, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe is not installed")
	}
	clip := filepath.Join(t.TempDir(), "clip.mp4")
	out, err := exec.Command(ffmpegPath, "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=160x90:rate=10:duration=1",
		"-c:v", "mpeg4", clip).CombinedOutput()
	if err != nil {
		t.Skipf("cannot make a test clip: %v: %s", err, out)
	}
	return clip
}

func TestPlaysAVideo(t *testing.T) {
	clip := makeClip(t)

	var stdout, stderr bytes.Buffer
	code := run(context.Background(),
		[]string{"-cols", "40", "-rows", "12", "-frames", "4", "-fps", "10", "-mode", "truecolor", "-stats", clip},
		&stdout, &stderr, noEnv)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "frames shown") {
		t.Errorf("no -stats line in stderr: %q", stderr.String())
	}

	// Every drawn frame starts with a cursor-home. A loaded machine may drop
	// frames, but at least one is drawn.
	parts := strings.Split(stdout.String(), "\x1b[H")
	if len(parts) < 2 {
		t.Fatalf("no frame in the output: %.100q", stdout.String())
	}
	frame, _, _ := strings.Cut(parts[1], "\x1b[?2026l")
	lines := strings.Split(frame, "\r\n")
	// 160x90 fits 40x11 cells inside 40x12.
	if len(lines) != 11 {
		t.Fatalf("frame has %d lines; want 11", len(lines))
	}
	for i, line := range lines {
		if got := strings.Count(line, "▀"); got != 40 {
			t.Errorf("line %d has %d cells; want 40", i, got)
		}
	}
	// Non-terminal output must not carry screen switching.
	if strings.Contains(stdout.String(), "\x1b[?1049h") {
		t.Error("alternate screen used for a non-terminal")
	}
}

func TestPlaysInEveryMode(t *testing.T) {
	clip := makeClip(t)
	for _, mode := range []string{"truecolor", "ansi256", "ascii", "iterm2", "kitty"} {
		t.Run(mode, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(),
				[]string{"-cols", "30", "-rows", "10", "-frames", "2", "-mode", mode, clip},
				&stdout, &stderr, noEnv)
			if code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			if !strings.Contains(stdout.String(), "\x1b[H") {
				t.Errorf("no frame drawn: %.100q", stdout.String())
			}
		})
	}
}

func TestLoopRestartsTheVideo(t *testing.T) {
	clip := makeClip(t)

	var stdout, stderr bytes.Buffer
	// The clip has 10 frames at 10 fps, so 14 frames needs a second pass.
	code := run(context.Background(),
		[]string{"-cols", "20", "-rows", "6", "-frames", "14", "-fps", "10", "-loop", "-stats", clip},
		&stdout, &stderr, noEnv)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	m := statsLine.FindStringSubmatch(stderr.String())
	if m == nil {
		t.Fatalf("no -stats line in %q", stderr.String())
	}
	shown, _ := strconv.Atoi(m[1])
	dropped, _ := strconv.Atoi(m[2])
	if shown+dropped != 14 {
		t.Errorf("shown %d + dropped %d != 14", shown, dropped)
	}
}

var statsLine = regexp.MustCompile(`(\d+) frames shown, (\d+) dropped`)

func TestStartPastTheEndIsAnError(t *testing.T) {
	clip := makeClip(t)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(),
		[]string{"-cols", "20", "-rows", "6", "-start", "60", clip}, &stdout, &stderr, noEnv)
	if code != 1 || !strings.Contains(stderr.String(), "no frames") {
		t.Errorf("exit %d, stderr %q; want exit 1 and a no-frames message", code, stderr.String())
	}
}

func TestMissingFile(t *testing.T) {
	makeClip(t) // skips without ffmpeg
	var stdout, stderr bytes.Buffer
	code := run(context.Background(),
		[]string{"-cols", "20", "-rows", "6", filepath.Join(t.TempDir(), "nope.mp4")}, &stdout, &stderr, noEnv)
	if code != 1 || !strings.Contains(stderr.String(), "ffprobe") {
		t.Errorf("exit %d, stderr %q; want exit 1 and an ffprobe message", code, stderr.String())
	}
}

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no input", nil, "Usage:"},
		{"two inputs", []string{"a.mp4", "b.mp4"}, "Usage:"},
		{"unknown flag", []string{"-nope", "a.mp4"}, "flag provided but not defined"},
		{"unknown mode", []string{"-mode", "sixel", "-cols", "10", "-rows", "5", "a.mp4"}, "unknown mode"},
		{"negative size", []string{"-cols", "-5", "a.mp4"}, "cannot be negative"},
		{"zero max height", []string{"-max-height", "0", "a.mp4"}, "-max-height must be at least 1"},
		{"output is not a terminal", []string{"a.mp4"}, "pass -cols and -rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), tt.args, &stdout, &stderr, noEnv)
			if code != 2 {
				t.Errorf("exit %d; want 2 (stderr %q)", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.want) {
				t.Errorf("stderr %q does not contain %q", stderr.String(), tt.want)
			}
		})
	}
}

func TestHelpAndVersionSucceed(t *testing.T) {
	for _, arg := range []string{"-h", "-version"} {
		var stdout, stderr bytes.Buffer
		if code := run(context.Background(), []string{arg}, &stdout, &stderr, noEnv); code != 0 {
			t.Errorf("%s: exit %d", arg, code)
		}
	}
	var stdout, stderr bytes.Buffer
	run(context.Background(), []string{"-version"}, &stdout, &stderr, noEnv)
	if !strings.HasPrefix(stdout.String(), "govideo2terminal ") {
		t.Errorf("version output %q", stdout.String())
	}
}
