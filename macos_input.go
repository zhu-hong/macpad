package main

/*
#cgo darwin LDFLAGS: -framework ApplicationServices -framework IOKit

#include <ApplicationServices/ApplicationServices.h>
#include <IOKit/pwr_mgt/IOPMLib.h>

static int macpadCursorLocation(double *x, double *y) {
	CGEventRef event = CGEventCreate(NULL);
	if (event == NULL) {
		return -1;
	}
	CGPoint location = CGEventGetLocation(event);
	CFRelease(event);
	*x = location.x;
	*y = location.y;
	return 0;
}

// Return one rectangle per active display as minX, minY, maxX, maxY.
static int macpadFillDisplayRects(double *out, int capacity) {
	if (capacity > 32) {
		capacity = 32;
	}
	CGDirectDisplayID ids[32];
	uint32_t count = 0;
	if (CGGetActiveDisplayList((uint32_t)capacity, ids, &count) != kCGErrorSuccess) {
		return 0;
	}
	for (uint32_t i = 0; i < count; i++) {
		CGRect bounds = CGDisplayBounds(ids[i]);
		out[i * 4 + 0] = bounds.origin.x;
		out[i * 4 + 1] = bounds.origin.y;
		out[i * 4 + 2] = bounds.origin.x + bounds.size.width;
		out[i * 4 + 3] = bounds.origin.y + bounds.size.height;
	}
	return (int)count;
}

// Post one chunk of direct Unicode text. This is a keyboard event pair, not a
// clipboard operation, so the Mac's clipboard is never read or written.
static int macpadPostUnicodeText(const uint16_t *units, int length) {
	if (length <= 0) {
		return 0;
	}
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (source != NULL) {
		CGEventSourceSetLocalEventsSuppressionInterval(source, 0.0);
	}
	for (int down = 1; down >= 0; down--) {
		CGEventRef event = CGEventCreateKeyboardEvent(source, 0, down == 1);
		if (event == NULL) {
			if (source != NULL) {
				CFRelease(source);
			}
			return -1;
		}
		CGEventKeyboardSetUnicodeString(event, (UniCharCount)length, (const UniChar *)units);
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
		if (down == 1) {
			usleep(1000);
		}
	}
	if (source != NULL) {
		CFRelease(source);
	}
	return 0;
}

// Post a real Return key press (virtual key code 36), not a Unicode newline.
static int macpadPostKeyCode(int keyCode) {
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (source != NULL) {
		CGEventSourceSetLocalEventsSuppressionInterval(source, 0.0);
	}
	for (int down = 1; down >= 0; down--) {
		CGEventRef event = CGEventCreateKeyboardEvent(source, (CGKeyCode)keyCode, down == 1);
		if (event == NULL) {
			if (source != NULL) {
				CFRelease(source);
			}
			return -1;
		}
		CGEventPost(kCGHIDEventTap, event);
		CFRelease(event);
		if (down == 1) {
			usleep(1000);
		}
	}
	if (source != NULL) {
		CFRelease(source);
	}
	return 0;
}

// Read the online display list and count which of those displays are asleep.
// A disconnected or disabled display is not "asleep"; all online displays must
// report asleep before the wake-only path is allowed to run.
static int macpadReadDisplaySleepState(int *online, int *asleep) {
	CGDirectDisplayID ids[32];
	uint32_t count = 0;
	CGError err = CGGetOnlineDisplayList(32, ids, &count);
	if (err != kCGErrorSuccess) {
		return (int)err;
	}
	int sleeping = 0;
	for (uint32_t i = 0; i < count; i++) {
		if (CGDisplayIsAsleep(ids[i])) {
			sleeping++;
		}
	}
	*online = (int)count;
	*asleep = sleeping;
	return 0;
}

static IOPMAssertionID macpadUserActivityAssertionID = 0;

// Declare a remote user active. macOS powers the display on and starts its
// normal display-sleep timer again; it does not unlock the screen.
static int macpadDeclareUserActivity(void) {
	IOPMAssertionID id = macpadUserActivityAssertionID;
	IOReturn result = IOPMAssertionDeclareUserActivity(
		CFSTR("MacPad remote input"), kIOPMUserActiveRemote, &id);
	if (result == kIOReturnSuccess) {
		macpadUserActivityAssertionID = id;
	}
	return (int)result;
}

static int macpadPostMouse(CGEventType type, double x, double y, CGMouseButton button,
						   long long eventNumber, long long clickState) {
	CGEventSourceRef source = CGEventSourceCreate(kCGEventSourceStateHIDSystemState);
	if (source != NULL) {
		CGEventSourceSetLocalEventsSuppressionInterval(source, 0.0);
	}
	CGEventRef event = CGEventCreateMouseEvent(source, type, CGPointMake(x, y), button);
	if (event == NULL) {
		if (source != NULL) {
			CFRelease(source);
		}
		return -1;
	}
	CGEventSetIntegerValueField(event, kCGMouseEventNumber, eventNumber);
	CGEventSetIntegerValueField(event, kCGMouseEventClickState, clickState);
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
	if (source != NULL) {
		CFRelease(source);
	}
	return 0;
}

static int macpadPostMoved(double x, double y) {
	return macpadPostMouse(kCGEventMouseMoved, x, y, kCGMouseButtonLeft, 0, 0);
}

// buttonCode: 0 = left, 1 = right, 2 = other/middle.
// phase: 0 = down, 1 = dragged, 2 = up.
static int macpadPostButton(int buttonCode, int phase, double x, double y,
							long long eventNumber, long long clickState) {
	CGEventType type;
	CGMouseButton button;
	if (buttonCode == 1) {
		button = kCGMouseButtonRight;
		type = phase == 0 ? kCGEventRightMouseDown
			: (phase == 1 ? kCGEventRightMouseDragged : kCGEventRightMouseUp);
	} else if (buttonCode == 2) {
		button = kCGMouseButtonCenter;
		type = phase == 0 ? kCGEventOtherMouseDown
			: (phase == 1 ? kCGEventOtherMouseDragged : kCGEventOtherMouseUp);
	} else {
		button = kCGMouseButtonLeft;
		type = phase == 0 ? kCGEventLeftMouseDown
			: (phase == 1 ? kCGEventLeftMouseDragged : kCGEventLeftMouseUp);
	}
	return macpadPostMouse(type, x, y, button, eventNumber, clickState);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"log"
	"math"
	"unsafe"
)

type displayRect struct {
	MinX, MinY, MaxX, MaxY float64
}

// clampPointToDisplays keeps synthetic movement inside the real desktop.
// RobotGo otherwise leaves the cursor at a coordinate beyond the display
// after overshooting an edge; the Dock hit-test does not trigger there.
func clampPointToDisplays(x, y float64, displays []displayRect) (float64, float64) {
	if len(displays) == 0 {
		return x, y
	}
	bestX, bestY := x, y
	bestDistance := math.Inf(1)
	found := false
	for _, display := range displays {
		cx := math.Min(math.Max(x, display.MinX), display.MaxX-1)
		cy := math.Min(math.Max(y, display.MinY), display.MaxY-1)
		dx, dy := x-cx, y-cy
		distance := dx*dx + dy*dy
		if distance < bestDistance {
			bestX, bestY, bestDistance, found = cx, cy, distance, true
		}
	}
	if !found {
		return x, y
	}
	return bestX, bestY
}

func cursorPosition() (float64, float64, error) {
	var x, y C.double
	if C.macpadCursorLocation(&x, &y) != 0 {
		return 0, 0, errors.New("unable to read the mouse cursor position")
	}
	return float64(x), float64(y), nil
}

func activeDisplayRects() []displayRect {
	const maxDisplays = 32
	var buffer [maxDisplays * 4]C.double
	count := int(C.macpadFillDisplayRects(&buffer[0], maxDisplays))
	if count <= 0 {
		return nil
	}
	if count > maxDisplays {
		count = maxDisplays
	}
	rects := make([]displayRect, 0, count)
	for i := 0; i < count; i++ {
		offset := i * 4
		rects = append(rects, displayRect{
			MinX: float64(buffer[offset+0]),
			MinY: float64(buffer[offset+1]),
			MaxX: float64(buffer[offset+2]),
			MaxY: float64(buffer[offset+3]),
		})
	}
	return rects
}

func postMoved(x, y float64) error {
	if C.macpadPostMoved(C.double(x), C.double(y)) != 0 {
		return errors.New("unable to post the mouse move event")
	}
	return nil
}

// phase is 0 = down, 1 = dragged, 2 = up. buttonCode is 0 = left, 1 = right,
// 2 = middle. Matching down, drag and up events get the same event number;
// macOS 27 requires that for a native window title-bar drag.
func postButton(buttonCode, phase int, x, y float64, eventNumber, clickState int64) error {
	if C.macpadPostButton(C.int(buttonCode), C.int(phase), C.double(x), C.double(y),
		C.longlong(eventNumber), C.longlong(clickState)) != 0 {
		return errors.New("unable to post the mouse button event")
	}
	return nil
}

func postUnicodeText(units []uint16) error {
	if len(units) == 0 {
		return nil
	}
	if C.macpadPostUnicodeText((*C.uint16_t)(unsafe.Pointer(&units[0])), C.int(len(units))) != 0 {
		return errors.New("unable to post the Unicode text event")
	}
	return nil
}

func postKeyCode(keyCode int) error {
	if C.macpadPostKeyCode(C.int(keyCode)) != 0 {
		return errors.New("unable to post the key event")
	}
	return nil
}

func allDisplaysAsleep() bool {
	online, asleep, err := readDisplaySleepCounts()
	if err != nil {
		log.Printf("read display sleep state: %v", err)
		return false
	}
	return allOnlineDisplaysAsleep(online, asleep)
}

func readDisplaySleepCounts() (online, asleep int, err error) {
	var onlineCount, asleepCount C.int
	if code := C.macpadReadDisplaySleepState(&onlineCount, &asleepCount); code != 0 {
		return 0, 0, fmt.Errorf("CGGetOnlineDisplayList returned CGError %d", int(code))
	}
	return int(onlineCount), int(asleepCount), nil
}

func declareUserActivity() error {
	if code := C.macpadDeclareUserActivity(); code != 0 {
		return fmt.Errorf("IOPMAssertionDeclareUserActivity returned 0x%x", uint32(code))
	}
	return nil
}
