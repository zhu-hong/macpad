package main

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
)

type injectedCall struct {
	name   string
	a, b   int
	button string
	text   string
	key    string
}

type fakeInjector struct {
	mu    sync.Mutex
	calls []injectedCall
	fail  map[string]error
}

func (f *fakeInjector) record(name string, a, b int, button string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, injectedCall{name: name, a: a, b: b, button: button})
	return f.fail[name]
}

func (f *fakeInjector) snapshot() []injectedCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]injectedCall(nil), f.calls...)
}

func (f *fakeInjector) MoveRelative(dx, dy int) error { return f.record("move", dx, dy, "") }
func (f *fakeInjector) Scroll(dx, dy int) error       { return f.record("scroll", dx, dy, "") }
func (f *fakeInjector) Click(button string) error     { return f.record("click", 0, 0, button) }
func (f *fakeInjector) MouseDown(button string) error { return f.record("down", 0, 0, button) }
func (f *fakeInjector) MouseUp(button string) error   { return f.record("up", 0, 0, button) }
func (f *fakeInjector) TypeText(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, injectedCall{name: "text", text: text})
	return f.fail["text"]
}
func (f *fakeInjector) KeyTap(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, injectedCall{name: "key", key: key})
	return f.fail["key"]
}

func TestControllerMovesWithAccumulatedFractionalDeltas(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)

	for range 3 {
		if err := c.handle(message{Type: "move", DX: 0.25, DY: -0.25}); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.handle(message{Type: "move", DX: 0.25, DY: -0.25}); err != nil {
		t.Fatal(err)
	}

	want := []injectedCall{{name: "move", a: 1, b: -1}}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerKeepsMovementAndScrollRemaindersSeparate(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)

	for range 4 {
		if err := c.handle(message{Type: "move", DX: 0.5, DY: 0}); err != nil {
			t.Fatal(err)
		}
		if err := c.handle(message{Type: "scroll", DX: 0, DY: 0.5}); err != nil {
			t.Fatal(err)
		}
	}

	want := []injectedCall{
		{name: "move", a: 1, b: 0},
		{name: "scroll", a: 0, b: 1},
		{name: "move", a: 1, b: 0},
		{name: "scroll", a: 0, b: 1},
	}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerButtonDownIsIdempotentAndReleaseAllReleasesPressedButtons(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)

	if err := c.handle(message{Type: "down", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.handle(message{Type: "down", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.handle(message{Type: "down", Button: "right"}); err != nil {
		t.Fatal(err)
	}
	if err := c.handle(message{Type: "up", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.handle(message{Type: "up", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.releaseAll(); err != nil {
		t.Fatal(err)
	}

	want := []injectedCall{
		{name: "down", button: "left"},
		{name: "down", button: "right"},
		{name: "up", button: "left"},
		{name: "up", button: "right"},
	}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerClickAndScrollAreForwardedImmediately(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)

	if err := c.handle(message{Type: "click", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.handle(message{Type: "scroll", DX: -12, DY: 34}); err != nil {
		t.Fatal(err)
	}

	want := []injectedCall{
		{name: "click", button: "left"},
		{name: "scroll", a: -12, b: 34},
	}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerForwardsCompletedTextUnchanged(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)
	const text = "你好，Mac 👋\n第二行"

	if err := c.handle(message{Type: "text", Text: text}); err != nil {
		t.Fatal(err)
	}
	want := []injectedCall{{name: "text", text: text}}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerForwardsEnterKey(t *testing.T) {
	fake := &fakeInjector{}
	c := newInputController(fake)

	if err := c.handle(message{Type: "key", Key: "enter"}); err != nil {
		t.Fatal(err)
	}
	want := []injectedCall{{name: "key", key: "enter"}}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %#v, want %#v", fake.calls, want)
	}
}

func TestControllerStillForgetsButtonWhenReleaseFails(t *testing.T) {
	fake := &fakeInjector{fail: map[string]error{"up": errors.New("release failed")}}
	c := newInputController(fake)

	if err := c.handle(message{Type: "down", Button: "left"}); err != nil {
		t.Fatal(err)
	}
	if err := c.releaseAll(); err == nil {
		t.Fatal("releaseAll() error = nil, want release error")
	}
	if len(c.pressed) != 0 {
		t.Fatalf("pressed = %v, want empty after release attempt", c.pressed)
	}
}

func TestValidateMessage(t *testing.T) {
	tests := []struct {
		name    string
		msg     message
		wantErr bool
	}{
		{name: "valid move", msg: message{Type: "move", DX: 1.5, DY: -2}},
		{name: "valid scroll", msg: message{Type: "scroll", DX: 0, DY: 8}},
		{name: "valid click", msg: message{Type: "click", Button: "left"}},
		{name: "valid button down", msg: message{Type: "down", Button: "right"}},
		{name: "valid button up", msg: message{Type: "up", Button: "middle"}},
		{name: "unknown type", msg: message{Type: "keyboard"}, wantErr: true},
		{name: "missing button", msg: message{Type: "click"}, wantErr: true},
		{name: "unknown button", msg: message{Type: "down", Button: "back"}, wantErr: true},
		{name: "too large", msg: message{Type: "move", DX: 5000}, wantErr: true},
		{name: "NaN", msg: message{Type: "move", DX: math.NaN()}, wantErr: true},
		{name: "Infinity", msg: message{Type: "scroll", DY: math.Inf(1)}, wantErr: true},
		{name: "button on move", msg: message{Type: "move", DX: 1, Button: "left"}, wantErr: true},
		{name: "valid text", msg: message{Type: "text", Text: "你好，Mac 👋\n第二行"}},
		{name: "empty text", msg: message{Type: "text"}, wantErr: true},
		{name: "text with NUL", msg: message{Type: "text", Text: "a\x00b"}, wantErr: true},
		{name: "overlong text", msg: message{Type: "text", Text: strings.Repeat("a", maxTextUnits+1)}, wantErr: true},
		{name: "emojis count as UTF-16 units", msg: message{Type: "text", Text: strings.Repeat("😀", maxTextUnits/2)}},
		{name: "emoji text over limit", msg: message{Type: "text", Text: strings.Repeat("😀", maxTextUnits/2+1)}, wantErr: true},
		{name: "text with delta", msg: message{Type: "text", Text: "hello", DX: 1}, wantErr: true},
		{name: "text with button", msg: message{Type: "text", Text: "hello", Button: "left"}, wantErr: true},
		{name: "move with text", msg: message{Type: "move", DX: 1, Text: "hello"}, wantErr: true},
		{name: "valid enter key", msg: message{Type: "key", Key: "enter"}},
		{name: "missing key", msg: message{Type: "key"}, wantErr: true},
		{name: "unknown key", msg: message{Type: "key", Key: "tab"}, wantErr: true},
		{name: "key with text", msg: message{Type: "key", Key: "enter", Text: "hello"}, wantErr: true},
		{name: "key with delta", msg: message{Type: "key", Key: "enter", DY: 1}, wantErr: true},
		{name: "key with button", msg: message{Type: "key", Key: "enter", Button: "left"}, wantErr: true},
		{name: "text with key", msg: message{Type: "text", Text: "hello", Key: "enter"}, wantErr: true},
		{name: "move with key", msg: message{Type: "move", DX: 1, Key: "enter"}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMessage(tt.msg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateMessage(%#v) error = %v, wantErr = %v", tt.msg, err, tt.wantErr)
			}
		})
	}
}

func TestDecodeMessageRejectsMalformedAndUnknownJSON(t *testing.T) {
	if _, err := decodeMessage([]byte(`{"type":"move","dx":1,"oops":true}`)); err == nil {
		t.Fatal("decodeMessage() accepted an unknown field")
	}
	if _, err := decodeMessage([]byte(`not json`)); err == nil {
		t.Fatal("decodeMessage() accepted invalid JSON")
	}
	msg, err := decodeMessage([]byte(`{"type":"move","dx":1,"dy":-2}`))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Type != "move" || msg.DX != 1 || msg.DY != -2 {
		t.Fatalf("decodeMessage() = %#v", msg)
	}
}
