// Package ffmpeg wraps the ffprobe and ffmpeg programs: it learns the shape of
// a video and streams its frames as raw RGB.
package ffmpeg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// Info describes the first video stream of an input.
type Info struct {
	// Width and Height are the displayed size, after any rotation metadata.
	Width, Height int
	// FPS is the average frame rate, or 0 when the input does not say.
	FPS float64
	// Duration is in seconds, or 0 when unknown.
	Duration float64
}

// Probe runs ffprobe on input.
func Probe(ctx context.Context, ffprobe string, input Input) (Info, error) {
	args := []string{
		"-v", "error", "-select_streams", "v:0",
		"-show_streams", "-show_format", "-of", "json",
	}
	cmd := exec.CommandContext(ctx, ffprobe, append(args, input.args()...)...)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if msg := strings.TrimSpace(string(ee.Stderr)); msg != "" {
				return Info{}, fmt.Errorf("ffprobe: %s", msg)
			}
		}
		return Info{}, fmt.Errorf("ffprobe: %w", err)
	}
	return parseProbe(out)
}

type probeOutput struct {
	Streams []struct {
		Width        int               `json:"width"`
		Height       int               `json:"height"`
		AvgFrameRate string            `json:"avg_frame_rate"`
		RFrameRate   string            `json:"r_frame_rate"`
		Duration     string            `json:"duration"`
		Tags         map[string]string `json:"tags"`
		SideDataList []struct {
			Rotation json.RawMessage `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		Duration string `json:"duration"`
	} `json:"format"`
}

func parseProbe(data []byte) (Info, error) {
	var p probeOutput
	if err := json.Unmarshal(data, &p); err != nil {
		return Info{}, fmt.Errorf("parse ffprobe output: %w", err)
	}
	if len(p.Streams) == 0 {
		return Info{}, errors.New("no video stream found")
	}
	s := p.Streams[0]
	if s.Width <= 0 || s.Height <= 0 {
		return Info{}, errors.New("video stream has no dimensions")
	}

	info := Info{Width: s.Width, Height: s.Height}

	// ffmpeg rotates the picture upright on its own, so the size we scale to
	// must be the upright one. The rotation lives in an old-style tag or in
	// the display matrix side data, depending on the file and ffprobe version.
	rotation := parseFloat(s.Tags["rotate"])
	for _, sd := range s.SideDataList {
		if r := parseFloat(strings.Trim(string(sd.Rotation), `"`)); r != 0 {
			rotation = r
		}
	}
	if quarterTurn(rotation) {
		info.Width, info.Height = info.Height, info.Width
	}

	info.FPS = parseRate(s.AvgFrameRate)
	if info.FPS == 0 {
		info.FPS = parseRate(s.RFrameRate)
	}
	info.Duration = parseFloat(s.Duration)
	if info.Duration == 0 {
		info.Duration = parseFloat(p.Format.Duration)
	}
	return info, nil
}

// quarterTurn reports whether a rotation in degrees swaps width and height.
func quarterTurn(deg float64) bool {
	d := int(math.Round(deg))
	d = ((d % 360) + 360) % 360
	return d == 90 || d == 270
}

// parseRate parses ffprobe's "30000/1001" style rates. It returns 0 for "0/0"
// and anything it cannot read.
func parseRate(s string) float64 {
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		return parseFloat(s)
	}
	n, d := parseFloat(num), parseFloat(den)
	if n <= 0 || d <= 0 {
		return 0
	}
	return n / d
}

func parseFloat(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}
