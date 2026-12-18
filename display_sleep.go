package main

import (
	"log"
	"time"
)

const (
	// Pointer messages arrive every animation frame during one gesture, so a
	// gap this long means the user has stopped and started a fresh interaction.
	displayInputBurstGap     = 300 * time.Millisecond
	displayWakeRetryInterval = time.Second
)

// displaySleepGate drops input while every connected display is asleep. The
// act of receiving that input declares user activity, which wakes the display.
// The whole waking burst is dropped so the gesture that woke the display
// cannot also click or drag something on it.
type displaySleepGate struct {
	allAsleep           func() bool
	declareUserActivity func() error
	now                 func() time.Time

	lastMessageAt time.Time
	lastDeclareAt time.Time
	suppressing   bool
}

func newDisplaySleepGate() *displaySleepGate {
	return &displaySleepGate{
		allAsleep:           allDisplaysAsleep,
		declareUserActivity: declareUserActivity,
		now:                 time.Now,
	}
}

func (g *displaySleepGate) shouldSuppressInput() bool {
	now := g.now()
	freshBurst := g.lastMessageAt.IsZero() ||
		now.Sub(g.lastMessageAt) >= displayInputBurstGap
	g.lastMessageAt = now

	if !freshBurst {
		return g.suppressing
	}
	if !g.allAsleep() {
		g.suppressing = false
		g.lastDeclareAt = time.Time{}
		return false
	}

	g.suppressing = true
	if g.lastDeclareAt.IsZero() || now.Sub(g.lastDeclareAt) >= displayWakeRetryInterval {
		g.lastDeclareAt = now
		if err := g.declareUserActivity(); err != nil {
			log.Printf("declare display user activity: %v", err)
		}
	}
	return true
}

// allOnlineDisplaysAsleep is the pure decision behind the gate. No online
// displays (a headless Mac or every display disconnected), or any awake
// display, means the wake-only path must not run.
func allOnlineDisplaysAsleep(online, asleep int) bool {
	return online > 0 && asleep == online
}
