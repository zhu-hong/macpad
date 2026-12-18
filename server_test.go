package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

const testToken = "test-access-token"

func newTestServer(t *testing.T, injector inputInjector, canInject func() bool) *httptest.Server {
	t.Helper()
	web := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>MacPad test</title>")},
		"app.mjs":    {Data: []byte("// test asset")},
	}
	app := newAppServer(testToken, injector, web, canInject)
	ts := httptest.NewServer(app.handler())
	t.Cleanup(ts.Close)
	return ts
}

func wsURL(ts *httptest.Server, token string) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws?token=" + token
}

func dialTestSocket(t *testing.T, ts *httptest.Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, wsURL(ts, testToken), nil)
	if err != nil {
		t.Fatalf("dialing websocket: %v", err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return conn
}

func writeTestMessage(t *testing.T, conn *websocket.Conn, msg message) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("writing websocket message: %v", err)
	}
}

func waitForCalls(t *testing.T, fake *fakeInjector, n int) []injectedCall {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		calls := fake.snapshot()
		if len(calls) >= n {
			return calls
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d injector calls; got %#v", n, calls)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestServerRequiresTokenForPageAndSocket(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	client := &http.Client{Timeout: 2 * time.Second}

	for _, path := range []string{"/", "/?token=wrong"} {
		resp, err := client.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("GET %s status = %d, want 403", path, resp.StatusCode)
		}
	}

	resp, err := client.Get(ts.URL + "/?token=" + testToken)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "MacPad test") {
		t.Fatalf("GET authorized page = %d %q", resp.StatusCode, body)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, wsResp, err := websocket.Dial(ctx, wsURL(ts, "wrong"), nil)
	if conn != nil {
		_ = conn.CloseNow()
	}
	if err == nil {
		t.Fatal("websocket with wrong token was accepted")
	}
	if wsResp == nil || wsResp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong-token websocket response = %#v", wsResp)
	}
}

func TestServerInjectsControllerMessagesInOrder(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "move", DX: 12, DY: -3})
	writeTestMessage(t, conn, message{Type: "scroll", DX: 0, DY: 9})
	writeTestMessage(t, conn, message{Type: "click", Button: "left"})

	calls := waitForCalls(t, fake, 3)
	want := []injectedCall{
		{name: "move", a: 12, b: -3},
		{name: "scroll", a: 0, b: 9},
		{name: "click", button: "left"},
	}
	if got := calls[:3]; !equalCalls(got, want) {
		t.Fatalf("calls = %#v, want %#v", got, want)
	}
}

func TestServerInjectsCompletedTextAndAcknowledges(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)
	const text = "你好，Mac 👋\n第二行"

	writeTestMessage(t, conn, message{Type: "text", Text: text})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading text acknowledgment: %v", err)
	}
	var ack struct {
		Type  string `json:"type"`
		Chars int    `json:"chars"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Type != "typed" || ack.Chars != utf8.RuneCountInString(text) {
		t.Fatalf("text acknowledgment = %#v, want typed with %d chars", ack, utf8.RuneCountInString(text))
	}

	calls := waitForCalls(t, fake, 1)
	if len(calls) != 1 || calls[0].name != "text" || calls[0].text != text {
		t.Fatalf("injector calls = %#v, want one unchanged text", calls)
	}
}

func TestServerAcceptsTextLargerThanTheOldReadLimit(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)
	text := strings.Repeat("你好", 750)

	writeTestMessage(t, conn, message{Type: "text", Text: text})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading long-text acknowledgment: %v", err)
	}
	var ack struct {
		Type  string `json:"type"`
		Chars int    `json:"chars"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Type != "typed" || ack.Chars != 1500 {
		t.Fatalf("long text acknowledgment = %#v, want typed with 1500 chars", ack)
	}
	calls := waitForCalls(t, fake, 1)
	if len(calls) != 1 || calls[0].name != "text" || calls[0].text != text {
		t.Fatalf("long text was not forwarded unchanged")
	}
}

func TestServerInjectsEnterKeyAndAcknowledges(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "key", Key: "enter"})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading key acknowledgment: %v", err)
	}
	var ack struct {
		Type string `json:"type"`
		Key  string `json:"key"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		t.Fatal(err)
	}
	if ack.Type != "keyed" || ack.Key != "enter" {
		t.Fatalf("key acknowledgment = %#v, want keyed/enter", ack)
	}
	calls := waitForCalls(t, fake, 1)
	if len(calls) != 1 || calls[0].name != "key" || calls[0].key != "enter" {
		t.Fatalf("injector calls = %#v, want one enter key", calls)
	}
}

func newTestServerWithDisplayGate(t *testing.T, fake *fakeInjector, gate *displaySleepGate) *httptest.Server {
	t.Helper()
	web := fstest.MapFS{
		"index.html": {Data: []byte("<!doctype html><title>MacPad test</title>")},
		"app.mjs":    {Data: []byte("// test asset")},
	}
	app := newAppServer(testToken, fake, web, func() bool { return true })
	app.displayGate = gate
	ts := httptest.NewServer(app.handler())
	t.Cleanup(ts.Close)
	return ts
}

func readTestAck(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading server acknowledgment: %v", err)
	}
	var ack map[string]any
	if err := json.Unmarshal(data, &ack); err != nil {
		t.Fatal(err)
	}
	return ack
}

func TestServerDisplaySleepSuppressesTheWakingClickThenAllowsTheNextBurst(t *testing.T) {
	fake := &fakeInjector{}
	var mu sync.Mutex
	now := time.Unix(10_000, 0)
	asleep := true
	wakeCalls := 0
	gate := &displaySleepGate{
		allAsleep: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return asleep
		},
		declareUserActivity: func() error {
			mu.Lock()
			defer mu.Unlock()
			wakeCalls++
			asleep = false
			return nil
		},
		now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
	}
	ts := newTestServerWithDisplayGate(t, fake, gate)
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "click", Button: "left"})
	if ack := readTestAck(t, conn); ack["type"] != "awake" {
		t.Fatalf("sleeping-display acknowledgment = %#v, want awake", ack)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("the waking click was injected: %#v", calls)
	}
	mu.Lock()
	gotWakes := wakeCalls
	now = now.Add(displayInputBurstGap)
	mu.Unlock()
	if gotWakes != 1 {
		t.Fatalf("wake calls = %d, want 1", gotWakes)
	}

	writeTestMessage(t, conn, message{Type: "click", Button: "left"})
	calls := waitForCalls(t, fake, 1)
	if !equalCalls(calls, []injectedCall{{name: "click", button: "left"}}) {
		t.Fatalf("calls after display wake = %#v, want one left click", calls)
	}
}

func TestServerDisplaySleepTextGetsAwakeAckAndKeepsQueuedTextPendingOnTheClient(t *testing.T) {
	fake := &fakeInjector{}
	var mu sync.Mutex
	now := time.Unix(20_000, 0)
	asleep := true
	gate := &displaySleepGate{
		allAsleep: func() bool {
			mu.Lock()
			defer mu.Unlock()
			return asleep
		},
		declareUserActivity: func() error {
			mu.Lock()
			defer mu.Unlock()
			asleep = false
			return nil
		},
		now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
	}
	ts := newTestServerWithDisplayGate(t, fake, gate)
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "text", Text: "唤醒后重发"})
	if ack := readTestAck(t, conn); ack["type"] != "awake" {
		t.Fatalf("sleeping-display text acknowledgment = %#v, want awake", ack)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("text was injected while the display slept: %#v", calls)
	}

	mu.Lock()
	now = now.Add(displayInputBurstGap)
	mu.Unlock()
	writeTestMessage(t, conn, message{Type: "text", Text: "唤醒后重发"})
	if ack := readTestAck(t, conn); ack["type"] != "typed" {
		t.Fatalf("text acknowledgment after display wake = %#v, want typed", ack)
	}
	calls := waitForCalls(t, fake, 1)
	if len(calls) != 1 || calls[0].name != "text" || calls[0].text != "唤醒后重发" {
		t.Fatalf("calls after display wake = %#v, want the resubmitted text", calls)
	}
}

func TestServerRejectsInjectionWithoutAccessibilityPermission(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return false })
	conn := dialTestSocket(t, ts)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading permission error: %v", err)
	}
	var got struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Type != "error" || !strings.Contains(got.Message, "设备控制和数据访问") {
		t.Fatalf("permission response = %#v", got)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("injector calls = %#v, want none", calls)
	}
}

func TestServerReleasesHeldButtonsWhenControllerDisconnects(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "down", Button: "left"})
	waitForCalls(t, fake, 1)
	if err := conn.Close(websocket.StatusNormalClosure, "bye"); err != nil {
		t.Fatal(err)
	}

	calls := waitForCalls(t, fake, 2)
	want := []injectedCall{
		{name: "down", button: "left"},
		{name: "up", button: "left"},
	}
	if got := calls[:2]; !equalCalls(got, want) {
		t.Fatalf("calls = %#v, want %#v", got, want)
	}
}

func TestServerNewControllerReplacesOldControllerAndReleasesItsButtons(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	first := dialTestSocket(t, ts)

	writeTestMessage(t, first, message{Type: "down", Button: "left"})
	waitForCalls(t, fake, 1)

	second := dialTestSocket(t, ts)
	writeTestMessage(t, second, message{Type: "click", Button: "right"})
	calls := waitForCalls(t, fake, 3)
	want := []injectedCall{
		{name: "down", button: "left"},
		{name: "up", button: "left"},
		{name: "click", button: "right"},
	}
	if !equalCalls(calls[:3], want) {
		t.Fatalf("calls = %#v, want %#v", calls[:3], want)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := first.Read(ctx); err == nil {
		t.Fatal("old controller connection remained readable after replacement")
	}
}

func TestServerSendsErrorForInvalidMessageAndCloses(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "move", DX: maxDelta + 1})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("reading validation error: %v", err)
	}
	if !strings.Contains(string(data), `"type":"error"`) {
		t.Fatalf("validation response = %s", data)
	}

	_, _, err = conn.Read(ctx)
	if err == nil {
		t.Fatal("invalid message did not close the connection")
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("invalid message reached injector: %#v", calls)
	}
}

func TestServerServesWebAssets(t *testing.T) {
	fake := &fakeInjector{}
	ts := newTestServer(t, fake, func() bool { return true })

	resp, err := http.Get(ts.URL + "/assets/app.mjs")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "// test asset" {
		t.Fatalf("asset response = %d %q", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("asset Cache-Control = %q, want no-store", got)
	}

	resp, err = http.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", resp.StatusCode)
	}
}

func TestEmbeddedWebAssetsAreServedButNodeTestsAreNot(t *testing.T) {
	fake := &fakeInjector{}
	app := newAppServer(testToken, fake, webAssets(), func() bool { return true })
	ts := httptest.NewServer(app.handler())
	t.Cleanup(ts.Close)
	client := &http.Client{Timeout: 2 * time.Second}

	resp, err := client.Get(ts.URL + "/?token=" + testToken)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	for _, needle := range []string{
		"MacPad",
		"/assets/app.mjs",
		"/assets/style.css",
		`id="pad"`,
		`id="inertiaEnabled"`,
		`id="gestureSheet"`,
		`id="keyboardSheet"`,
		`id="keyboardText"`,
		`id="openKeyboard"`,
	} {
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), needle) {
			t.Fatalf("embedded index missing %q (status %d)", needle, resp.StatusCode)
		}
	}
	for _, oldButton := range []string{`id="leftButton"`, `id="rightButton"`} {
		if strings.Contains(string(page), oldButton) {
			t.Fatalf("embedded index still contains removed on-screen button %q", oldButton)
		}
	}

	for path, needle := range map[string]string{
		"/assets/app.mjs":      "new WebSocket",
		"/assets/trackpad.mjs": "class TrackpadGestures",
		"/assets/style.css":    "touch-action: none",
	} {
		resp, err := client.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), needle) {
			t.Fatalf("GET %s = %d, missing %q", path, resp.StatusCode, needle)
		}
	}

	resp, err = client.Get(ts.URL + "/assets/trackpad.test.mjs")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("Node test file status = %d, want 404", resp.StatusCode)
	}
}

func TestServerShutdownReleasesHeldButtonAndClosesActiveSocket(t *testing.T) {
	fake := &fakeInjector{}
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	app := newAppServer(testToken, fake, web, func() bool { return true })
	ts := httptest.NewServer(app.handler())
	t.Cleanup(ts.Close)
	conn := dialTestSocket(t, ts)

	writeTestMessage(t, conn, message{Type: "down", Button: "left"})
	waitForCalls(t, fake, 1)

	app.shutdown()
	calls := waitForCalls(t, fake, 2)
	want := []injectedCall{
		{name: "down", button: "left"},
		{name: "up", button: "left"},
	}
	if !equalCalls(calls[:2], want) {
		t.Fatalf("calls = %#v, want %#v", calls[:2], want)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil {
		t.Fatal("active controller socket remained readable after shutdown")
	}
}

func equalCalls(a, b []injectedCall) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
