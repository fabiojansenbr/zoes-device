package live

import (
	"math"
	"time"
)

// Limits bound what the controller picks for one viewer of one device.
type Limits struct {
	Min, Start, Max int
	// Pixels is the screen's area; with FPS it decides how far the picture must shrink to hold the frame rate.
	Pixels int
	FPS    int
}

// bitsPerPixel is what VideoToolbox needs per pixel per frame to hold 60 fps through a scroll: below it, the encoder
// drops frames to meet the bitrate (measured on an iPhone 17 simulator, docs/measurements.md).
const bitsPerPixel = 0.03

// Fit is the largest scale, in steps of 0.05 between 0.15 and 1, at which bitrate still carries fps frames a second.
func Fit(bitrate, pixels, fps int) float64 {
	s := math.Sqrt(float64(bitrate) / (bitsPerPixel * float64(pixels) * float64(fps)))
	s = math.Floor(s*20) / 20
	return min(1, max(0.15, s))
}

// Sample is what one viewer's link did over the last window.
type Sample struct {
	Window time.Duration
	// AckedBytes is what the client confirmed receiving in the window.
	AckedBytes int
	// SentBytes is AckedBytes and what was still on its way as the window ended.
	SentBytes int
	// Delay is the longest a frame took from being sent to being acknowledged.
	Delay time.Duration
	// Backlog is the client's decode queue.
	Backlog int
	// Dropped is how many frames the server dropped to keep the delay bounded.
	Dropped int
}

const (
	congestedDelay = 250 * time.Millisecond
	congestedQueue = 8
	settle         = time.Second
	probeAfter     = 4 * time.Second
	// Until the link first congests, the rate doubles after a short clear spell, so a low start, picked so slow
	// links don't open frozen, reaches a fast link's ceiling in seconds instead of half a minute.
	slowStartAfter = 500 * time.Millisecond
	// A rate that failed isn't probed again for a while, so the controller doesn't oscillate around it.
	failedFor = 20 * time.Second
)

// Controller picks a viewer's bitrate: it backs off fast to what the link delivered when frames queue up, and
// creeps back up while the link keeps up.
type Controller struct {
	lim        Limits
	bitrate    int
	congested  bool
	clearSince time.Time
	holdUntil  time.Time
	failed     int
	failedTill time.Time
}

func NewController(lim Limits) *Controller {
	return &Controller{lim: lim, bitrate: min(lim.Max, max(lim.Min, lim.Start))}
}

func (c *Controller) Bitrate() int { return c.bitrate }

// Update takes the last window and returns the bitrate to stream at.
func (c *Controller) Update(now time.Time, s Sample) int {
	if now.Before(c.holdUntil) {
		return c.bitrate
	}
	if s.Delay > congestedDelay || s.Backlog > congestedQueue || s.Dropped > 0 {
		next := int(float64(c.bitrate) * 0.7)
		// A screen that was nearly still sent too little to show what the link carries.
		busy := float64(s.SentBytes*8) >= float64(c.bitrate)/2*s.Window.Seconds()
		if s.Window > 0 && s.AckedBytes > 0 && busy {
			delivered := int(float64(s.AckedBytes*8) / s.Window.Seconds() * 0.85)
			next = min(next, delivered)
		}
		c.congested = true
		c.failed, c.failedTill = c.bitrate, now.Add(failedFor)
		c.bitrate = max(c.lim.Min, next)
		c.holdUntil = now.Add(settle)
		c.clearSince = time.Time{}
		return c.bitrate
	}
	if c.clearSince.IsZero() {
		c.clearSince = now
		return c.bitrate
	}
	after, step := probeAfter, 1.3
	if !c.congested {
		after, step = slowStartAfter, 2
	}
	if now.Sub(c.clearSince) < after {
		return c.bitrate
	}
	target := int(float64(c.bitrate) * step)
	if now.Before(c.failedTill) {
		target = min(target, int(float64(c.failed)*0.9))
	}
	if target > c.bitrate*11/10 {
		c.bitrate = min(c.lim.Max, target)
		c.holdUntil = now.Add(settle)
	}
	c.clearSince = now
	return c.bitrate
}

// Overshoot follows how far an encoder runs over the bitrate it was asked for. Some, like the Android emulator's
// software encoder, send several times a low target; asking them for less is the only way to fit a slow link.
// A window that sent under half the ask says nothing about the encoder, only that the screen was still, so it keeps
// what was learned; that way the next scroll doesn't start over.
func Overshoot(prev, sentBps float64, asked int) float64 {
	if sentBps < float64(asked)/2 {
		return prev
	}
	r := max(1, sentBps/float64(asked))
	return min(4, max(1, prev*0.5+r*0.5))
}
