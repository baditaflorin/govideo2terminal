// Package resolve turns a web page link, such as a YouTube watch URL, into a
// direct media URL that ffmpeg can open. It does the lookup with yt-dlp.
package resolve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
)

// Result is a video found by yt-dlp.
type Result struct {
	// URL is a direct http(s) link to the video stream.
	URL string
	// Title is the video's title, for reporting.
	Title string
	// Headers are the request headers yt-dlp itself sends when it fetches the
	// stream. YouTube answers 403 to a request that lacks them.
	Headers map[string]string
}

var youtubeHosts = map[string]bool{
	"youtube.com":          true,
	"youtu.be":             true,
	"youtube-nocookie.com": true,
}

// IsYouTube reports whether input is a YouTube link.
func IsYouTube(input string) bool {
	u, err := url.Parse(Normalize(input))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, prefix := range []string{"www.", "m.", "music."} {
		if rest, ok := strings.CutPrefix(host, prefix); ok {
			host = rest
			break
		}
	}
	return youtubeHosts[host]
}

// Normalize adds https:// to a YouTube link pasted without a scheme.
func Normalize(input string) string {
	if strings.Contains(input, "://") {
		return input
	}
	lower := strings.ToLower(input)
	for _, host := range []string{"youtube.com/", "www.youtube.com/", "m.youtube.com/", "music.youtube.com/", "youtu.be/"} {
		if strings.HasPrefix(lower, host) {
			return "https://" + input
		}
	}
	return input
}

// formatSelector asks yt-dlp for a video-only stream no taller than maxHeight,
// preferring H.264 because every ffmpeg build decodes it. A terminal shows a
// few dozen rows, so a small stream looks the same and costs far less to fetch
// and decode. The last choice, the worst stream, is for videos with nothing
// small enough.
func formatSelector(maxHeight int) string {
	return fmt.Sprintf("bv[height<=%[1]d][vcodec^=avc1]/bv[height<=%[1]d]/b[height<=%[1]d]/wv*", maxHeight)
}

// Resolve asks yt-dlp for the stream of the video at input.
func Resolve(ctx context.Context, ytdlp, input string, maxHeight int) (Result, error) {
	cmd := exec.CommandContext(ctx, ytdlp,
		"--no-playlist", "--no-warnings",
		"-f", formatSelector(maxHeight),
		"-j",
		"--", Normalize(input))
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			version := ""
			if looksOutdated(ee.Stderr) {
				version = installedVersion(ctx, ytdlp)
			}
			return Result{}, errors.New(explain(ee.Stderr, version))
		}
		return Result{}, fmt.Errorf("yt-dlp: %w", err)
	}
	return parse(out)
}

// staleSigns are what an old yt-dlp says when a site has changed under it.
// "The page needs to be reloaded" is the one a build from August 2025 gave on
// YouTube in December 2026.
var staleSigns = []string{"page needs to be reloaded", "nsig extraction failed", "unable to extract"}

func looksOutdated(stderr []byte) bool {
	s := strings.ToLower(string(stderr))
	for _, sign := range staleSigns {
		if strings.Contains(s, sign) {
			return true
		}
	}
	return false
}

// installedVersion asks yt-dlp for its version, or returns "" if it will not
// say.
func installedVersion(ctx context.Context, ytdlp string) string {
	out, err := exec.CommandContext(ctx, ytdlp, "--version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// explain turns yt-dlp's stderr into one error message. version is yt-dlp's
// own version when its output looks like that of an out-of-date copy.
func explain(stderr []byte, version string) string {
	var lines []string
	for _, line := range strings.Split(string(stderr), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "ERROR:"); ok {
			lines = append(lines, strings.TrimSpace(rest))
		}
	}
	msg := strings.Join(lines, "; ")
	if msg == "" {
		msg = strings.TrimSpace(string(stderr))
	}
	if msg == "" {
		msg = "failed without a message"
	}
	if strings.Contains(msg, "Sign in to confirm") {
		return "yt-dlp: YouTube is asking this connection to sign in and prove it is not a bot " +
			"(common on servers and VPNs). Give yt-dlp your browser's cookies by putting " +
			"--cookies-from-browser <browser> in its config file: " +
			"https://github.com/yt-dlp/yt-dlp/wiki/FAQ#how-do-i-pass-cookies-to-yt-dlp"
	}
	if looksOutdated(stderr) {
		have := "this one"
		if version != "" {
			have = version
		}
		msg += " (this usually means yt-dlp is out of date; " + have + " is the one running. " +
			"Update it with: brew upgrade yt-dlp, or pipx upgrade yt-dlp, or yt-dlp -U)"
	}
	return "yt-dlp: " + msg
}

type format struct {
	URL         string            `json:"url"`
	VCodec      string            `json:"vcodec"`
	HTTPHeaders map[string]string `json:"http_headers"`
}

type dump struct {
	format
	Title            string   `json:"title"`
	RequestedFormats []format `json:"requested_formats"`
}

func parse(data []byte) (Result, error) {
	var d dump
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&d); err != nil {
		return Result{}, fmt.Errorf("parse yt-dlp output: %w", err)
	}

	// A single stream is described at the top level; a merged selection lists
	// its parts. Take the first part that carries video.
	chosen := d.format
	for _, f := range d.RequestedFormats {
		if f.URL != "" && f.VCodec != "none" {
			chosen = f
			break
		}
	}
	if chosen.URL == "" {
		return Result{}, errors.New("yt-dlp found no video stream")
	}
	// Only network streams: this URL came from a web page, not the user.
	u, err := url.Parse(chosen.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return Result{}, fmt.Errorf("yt-dlp returned a stream that is not an http(s) link: %.60q", chosen.URL)
	}

	return Result{URL: chosen.URL, Title: d.Title, Headers: requestHeaders(d.HTTPHeaders, chosen.HTTPHeaders)}, nil
}

// notForwarded are headers that describe a connection or a body rather than a
// request for a video, so ffmpeg must set them itself.
var notForwarded = map[string]bool{
	"host": true, "range": true, "content-length": true, "connection": true,
	"accept-encoding": true, "transfer-encoding": true,
}

// requestHeaders merges header maps, later ones winning, and keeps only the
// headers that are safe to forward. The values came from a web page, so a name
// or value that could smuggle in extra header lines is dropped.
func requestHeaders(maps ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, m := range maps {
		for name, value := range m {
			if name == "" || value == "" || notForwarded[strings.ToLower(name)] ||
				strings.ContainsAny(name, ":\r\n \t") || strings.ContainsAny(value, "\r\n") {
				continue
			}
			for existing := range out {
				if strings.EqualFold(existing, name) {
					delete(out, existing)
				}
			}
			out[name] = value
		}
	}
	return out
}
