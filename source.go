package main

import (
	"context"
	"errors"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/baditaflorin/govideo2terminal/internal/ffmpeg"
	"github.com/baditaflorin/govideo2terminal/internal/player"
	"github.com/baditaflorin/govideo2terminal/internal/resolve"
)

// opener finds and probes the video behind the command line's argument, as
// many times as it is asked: a quality change opens the same video again.
type opener struct {
	input string
	// resolved is set when yt-dlp finds the stream: for YouTube and other web
	// page links.
	resolved bool
	ytdlp    string
	ffprobe  string
	// agent is the User-Agent for web requests; agentSet says the user chose it.
	agent    string
	agentSet bool
}

// open finds the video at the given quality, and probes it. maxHeight only
// matters for a resolved video.
func (o opener) open(ctx context.Context, maxHeight int) (player.Source, error) {
	in := ffmpeg.Input{Location: o.input, UserAgent: o.agent}
	var title string
	if o.resolved {
		found, err := resolve.Resolve(ctx, o.ytdlp, o.input, maxHeight)
		if err != nil {
			return player.Source{}, err
		}
		title = found.Title
		in = ffmpeg.Input{Location: found.URL, Headers: found.Headers, UserAgent: o.agent, NetworkOnly: true}
		if o.agentSet {
			// The user's agent replaces yt-dlp's.
			in.Headers = withoutHeader(found.Headers, "User-Agent")
		}
	}
	info, err := probe(ctx, o.ffprobe, in)
	if err != nil {
		return player.Source{}, o.scrub(err)
	}
	return player.Source{Input: in, Info: info, Title: title}, nil
}

// scrub removes web addresses from an error about a resolved stream. Such a
// URL is signed for this connection and can carry the user's IP address.
func (o opener) scrub(err error) error {
	if err == nil || !o.resolved {
		return err
	}
	return errors.New(urlPattern.ReplaceAllString(err.Error(), "<stream URL>"))
}

// YouTube answers 403 to a stream URL for the first second or two after yt-dlp
// hands it over (measured: two refusals, then 206 from about 2.4 s on, every
// time). A resolved stream is therefore probed again a few times before the
// refusal is believed. A URL the user typed is not retried: its 403 is real.
var (
	forbiddenRetries = 5
	forbiddenDelay   = 1500 * time.Millisecond
)

func probe(ctx context.Context, ffprobe string, in ffmpeg.Input) (ffmpeg.Info, error) {
	info, err := ffmpeg.Probe(ctx, ffprobe, in)
	for try := 0; err != nil && in.NetworkOnly && try < forbiddenRetries &&
		strings.Contains(err.Error(), "403 Forbidden"); try++ {
		select {
		case <-ctx.Done():
			return info, err
		case <-time.After(forbiddenDelay):
		}
		info, err = ffmpeg.Probe(ctx, ffprobe, in)
	}
	return info, err
}

var urlPattern = regexp.MustCompile(`https?://[^\s"']+`)

// withoutHeader returns a copy of headers without name, ignoring case.
func withoutHeader(headers map[string]string, name string) map[string]string {
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if !strings.EqualFold(k, name) {
			out[k] = v
		}
	}
	return out
}

// displayName is what the status line calls a video that has no title of its
// own: the file name, or the last part of the link.
func displayName(input string) string {
	if u, err := url.Parse(input); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if base := path.Base(u.Path); base != "." && base != "/" {
			return base
		}
		return u.Host
	}
	return filepath.Base(input)
}
