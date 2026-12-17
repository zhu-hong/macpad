package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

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
