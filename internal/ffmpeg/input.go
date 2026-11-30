package ffmpeg

import (
	"slices"
	"strings"
)

// Input is something ffmpeg can open: a file path or a URL.
type Input struct {
	// Location is the file path or URL.
	Location string
	// UserAgent is sent with HTTP and HTTPS requests, unless Headers carries
	// its own. Empty keeps ffmpeg's own.
	UserAgent string
	// Headers are extra HTTP request headers. Some servers refuse a request
	// that lacks the headers a browser would send.
	Headers map[string]string
	// NetworkOnly limits ffmpeg to HTTP, HTTPS and the protocols they need.
	// Set it for a location that came from somewhere other than the user, so a
	// hostile page cannot point ffmpeg at a local file.
	NetworkOnly bool
}

// args returns the input options and the -i that opens the input.
func (in Input) args() []string {
	var a []string
	if in.NetworkOnly {
		a = append(a, "-protocol_whitelist", "http,https,tcp,tls,crypto,httpproxy")
	}
	// ffmpeg rejects an option nothing consumes, and only the http protocol
	// consumes these: pass them for web locations only.
	if isHTTP(in.Location) {
		if len(in.Headers) > 0 {
			a = append(a, "-headers", formatHeaders(in.Headers))
		}
		if in.UserAgent != "" && !hasHeader(in.Headers, "User-Agent") {
			a = append(a, "-user_agent", in.UserAgent)
		}
	}
	return append(a, "-i", in.Location)
}

func isHTTP(location string) bool {
	l := strings.ToLower(location)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// formatHeaders writes headers the way ffmpeg's -headers option wants them:
// one "Name: value" per line, each ended by CRLF, in a fixed order.
func formatHeaders(h map[string]string) string {
	names := make([]string, 0, len(h))
	for name := range h {
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		b.WriteString(name + ": " + h[name] + "\r\n")
	}
	return b.String()
}

func hasHeader(h map[string]string, name string) bool {
	for k := range h {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}
