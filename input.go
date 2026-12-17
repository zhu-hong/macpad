package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf16"
)

const maxDelta = 4096
const maxTextUnits = 2000

// message is one input command sent by the browser to the Mac.
type message struct {
	Type   string  `json:"type"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	Button string  `json:"button,omitempty"`
	Text   string  `json:"text,omitempty"`
	Key    string  `json:"key,omitempty"`
}

func decodeMessage(data []byte) (message, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	var msg message
	if err := dec.Decode(&msg); err != nil {
		return msg, err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return msg, errors.New("unexpected data after JSON message")
	}
	return msg, nil
}

func validateMessage(msg message) error {
	switch msg.Type {
	case "move", "scroll":
		if msg.Button != "" || msg.Text != "" || msg.Key != "" {
			return fmt.Errorf("%s does not accept a button or text", msg.Type)
		}
		if math.IsNaN(msg.DX) || math.IsInf(msg.DX, 0) ||
			math.IsNaN(msg.DY) || math.IsInf(msg.DY, 0) {
			return errors.New("delta must be a finite number")
		}
		if math.Abs(msg.DX) > maxDelta || math.Abs(msg.DY) > maxDelta {
			return fmt.Errorf("delta exceeds %d", maxDelta)
		}
	case "click", "down", "up":
		if msg.Text != "" || msg.Key != "" {
			return fmt.Errorf("%s does not accept text", msg.Type)
		}
		if !validButton(msg.Button) {
			return fmt.Errorf("unknown mouse button %q", msg.Button)
		}
	case "text":
		if msg.Button != "" || msg.DX != 0 || msg.DY != 0 || msg.Key != "" {
			return errors.New("text accepts only a text field")
		}
		if msg.Text == "" {
			return errors.New("text is empty")
		}
		if strings.ContainsRune(msg.Text, '\x00') {
			return errors.New("text contains a NUL character")
		}
		if len(utf16.Encode([]rune(msg.Text))) > maxTextUnits {
			return fmt.Errorf("text exceeds %d UTF-16 code units", maxTextUnits)
		}
	case "key":
		if msg.Button != "" || msg.DX != 0 || msg.DY != 0 || msg.Text != "" {
			return errors.New("key accepts only a key field")
		}
		if msg.Key != "enter" {
			return fmt.Errorf("unsupported key %q", msg.Key)
		}
	default:
		return fmt.Errorf("unknown message type %q", msg.Type)
	}
	return nil
}

func validButton(button string) bool {
	switch button {
	case "left", "right", "middle":
		return true
	default:
		return false
	}
}

// inputInjector is the small part of RobotGo the controller needs. Tests use a
// fake implementation so they never move the real cursor.
type inputInjector interface {
	MoveRelative(dx, dy int) error
	Scroll(dx, dy int) error
	Click(button string) error
	MouseDown(button string) error
	MouseUp(button string) error
	TypeText(text string) error
	KeyTap(key string) error
}

// inputController preserves fractional deltas between messages and remembers
// which mouse buttons are held so they can be released on disconnect.
type inputController struct {
	injector inputInjector
	moveX    float64
	moveY    float64
	scrollX  float64
	scrollY  float64
	pressed  map[string]bool
}

func newInputController(injector inputInjector) *inputController {
	return &inputController{
		injector: injector,
		pressed:  make(map[string]bool),
	}
}

func (c *inputController) handle(msg message) error {
	if err := validateMessage(msg); err != nil {
		return err
	}

	switch msg.Type {
	case "move":
		c.moveX += msg.DX
		c.moveY += msg.DY
		return c.flushMove()
	case "scroll":
		c.scrollX += msg.DX
		c.scrollY += msg.DY
		return c.flushScroll()
	case "click":
		return c.injector.Click(msg.Button)
	case "down":
		if c.pressed[msg.Button] {
			return nil
		}
		if err := c.injector.MouseDown(msg.Button); err != nil {
			return err
		}
		c.pressed[msg.Button] = true
		return nil
	case "up":
		if !c.pressed[msg.Button] {
			return nil
		}
		err := c.injector.MouseUp(msg.Button)
		delete(c.pressed, msg.Button)
		return err
	case "text":
		return c.injector.TypeText(msg.Text)
	case "key":
		return c.injector.KeyTap(msg.Key)
	default:
		return fmt.Errorf("unsupported message type %q", msg.Type)
	}
}

func (c *inputController) flushMove() error {
	dx, dy := int(c.moveX), int(c.moveY)
	if dx == 0 && dy == 0 {
		return nil
	}
	c.moveX -= float64(dx)
	c.moveY -= float64(dy)
	return c.injector.MoveRelative(dx, dy)
}

func (c *inputController) flushScroll() error {
	dx, dy := int(c.scrollX), int(c.scrollY)
	if dx == 0 && dy == 0 {
		return nil
	}
	c.scrollX -= float64(dx)
	c.scrollY -= float64(dy)
	return c.injector.Scroll(dx, dy)
}

// releaseAll releases every button the current controller session pressed.
// It always forgets a button after attempting its release, even if the OS
// call fails, so a later session cannot inherit stale pressed state.
func (c *inputController) releaseAll() error {
	var errs []error
	for _, button := range []string{"left", "middle", "right"} {
		if !c.pressed[button] {
			continue
		}
		if err := c.injector.MouseUp(button); err != nil {
			errs = append(errs, err)
		}
		delete(c.pressed, button)
	}
	return errors.Join(errs...)
}
