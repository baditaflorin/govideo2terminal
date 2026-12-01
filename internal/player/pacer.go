package player

import "time"

// pacer decides when each frame of a video is due. Frame i is due at
// start + i*interval, where start is the moment the first frame arrived. A
// frame more than one interval late is dropped instead, so a slow terminal
// skips frames rather than falling further behind.
type pacer struct {
	interval time.Duration
	start    time.Time
	index    int
}

// reset starts a new timeline, for a new decoder.
func (c *pacer) reset() {
	c.start = time.Time{}
	c.index = 0
}

// next accounts for a frame that arrived at now. It returns when the frame is
// due, and whether it is too late to draw.
func (c *pacer) next(now time.Time) (due time.Time, drop bool) {
	if c.start.IsZero() {
		c.start = now
	}
	due = c.start.Add(time.Duration(c.index) * c.interval)
	c.index++
	return due, due.Sub(now) < -c.interval
}

// skip counts a frame that is shown outside the timeline, such as the preview
// of a paused video, so the position stays right.
func (c *pacer) skip() { c.index++ }

// shift moves the timeline later by d, to make up for a pause.
func (c *pacer) shift(d time.Duration) {
	if !c.start.IsZero() {
		c.start = c.start.Add(d)
	}
}
