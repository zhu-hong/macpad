package main

import (
	"fmt"
	"time"

	"github.com/go-vgo/robotgo"
)

type heldMouseButton struct {
	eventNumber int64
	clickState  int64
}

// robotGoInjector is the only production code that touches the real cursor.
// The server serializes every call to one goroutine at a time.
//
// Clicks and scrolling still come from RobotGo. Movement uses a small
// CoreGraphics wrapper because RobotGo's MoveRelative posts "mouse moved"
// even while a button is held (so windows cannot be dragged), and it can leave
// the cursor coordinate beyond the display at an edge (so the Dock does not
// auto-show).
type robotGoInjector struct {
	pressed         map[string]heldMouseButton
	nextEventNumber int64
}

func newRobotGoInjector() *robotGoInjector {
	return &robotGoInjector{
		pressed:         make(map[string]heldMouseButton),
		nextEventNumber: time.Now().UnixNano() / int64(time.Millisecond),
	}
}

func (r *robotGoInjector) Scroll(dx, dy int) error {
	// The explicit zero removes RobotGo's default 10 ms pause. The input loop
	// already batches by animation frame, so a second delay only adds latency.
	return robotgo.Scroll(dx, dy, 0)
}

func (r *robotGoInjector) Click(button string) error {
	return robotgo.Click(button)
}

func (r *robotGoInjector) MoveRelative(dx, dy int) error {
	x, y, err := cursorPosition()
	if err != nil {
		return err
	}
	x, y = clampPointToDisplays(
		x+float64(dx), y+float64(dy), activeDisplayRects(),
	)

	for _, button := range []string{"left", "right", "middle"} {
		if press, ok := r.pressed[button]; ok {
			code, _ := buttonCode(button)
			return postButton(code, 1, x, y, press.eventNumber, press.clickState)
		}
	}
	return postMoved(x, y)
}

func (r *robotGoInjector) MouseDown(button string) error {
	code, ok := buttonCode(button)
	if !ok {
		return fmt.Errorf("unknown mouse button %q", button)
	}
	x, y, err := cursorPosition()
	if err != nil {
		return err
	}
	// Every press gets one event number shared by its down, drag and up
	// events. macOS 27 will not treat a title-bar drag as one gesture if the
	// number or the drag event type changes mid-sequence.
	r.nextEventNumber++
	press := heldMouseButton{eventNumber: r.nextEventNumber, clickState: 1}
	if err := postButton(code, 0, x, y, press.eventNumber, press.clickState); err != nil {
		return err
	}
	r.pressed[button] = press
	return nil
}

func (r *robotGoInjector) MouseUp(button string) error {
	press, ok := r.pressed[button]
	if !ok {
		return nil
	}
	code, valid := buttonCode(button)
	if !valid {
		delete(r.pressed, button)
		return fmt.Errorf("unknown mouse button %q", button)
	}
	x, y, err := cursorPosition()
	if err == nil {
		err = postButton(code, 2, x, y, press.eventNumber, press.clickState)
	}
	// Forget the local press even if posting fails, so the next session cannot
	// inherit a stale held-button state.
	delete(r.pressed, button)
	return err
}

func (r *robotGoInjector) TypeText(text string) error {
	chunks := splitUnicodeText(text, maxTextChunkUnits)
	for i, chunk := range chunks {
		if err := postUnicodeText(chunk); err != nil {
			return err
		}
		if i < len(chunks)-1 {
			time.Sleep(8 * time.Millisecond)
		}
	}
	return nil
}

func (r *robotGoInjector) KeyTap(key string) error {
	if key != "enter" {
		return fmt.Errorf("unsupported key %q", key)
	}
	return postKeyCode(36) // macOS virtual key code for Return.
}

func buttonCode(button string) (int, bool) {
	switch button {
	case "left":
		return 0, true
	case "right":
		return 1, true
	case "middle":
		return 2, true
	default:
		return -1, false
	}
}
