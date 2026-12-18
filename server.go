package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

var errSuperseded = errors.New("controller superseded by a newer connection")

type activeSession struct {
	id   uint64
	conn *websocket.Conn
}

type appServer struct {
	token       string
	web         fs.FS
	canInject   func() bool
	controller  *inputController
	displayGate *displaySleepGate

	mu      sync.Mutex // serializes session state and input injection
	nextID  uint64
	current *activeSession
}

func newAppServer(token string, injector inputInjector, web fs.FS, canInject func() bool) *appServer {
	s := &appServer{
		token:      token,
		web:        web,
		canInject:  canInject,
		controller: newInputController(injector),
	}
	return s
}

func (s *appServer) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /ws", s.handleWebSocket)
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(s.web)))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
				"connect-src 'self' ws: wss:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
}

func (s *appServer) tokenMatches(r *http.Request) bool {
	got := r.URL.Query().Get("token")
	return len(got) == len(s.token) &&
		subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *appServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if !s.tokenMatches(r) {
		http.Error(w, "访问链接无效，请扫描 Mac 终端中的二维码。", http.StatusForbidden)
		return
	}
	page, err := fs.ReadFile(s.web, "index.html")
	if err != nil {
		http.Error(w, "网页资源缺失", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page)
}

func (s *appServer) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if !s.tokenMatches(r) {
		http.Error(w, "invalid access token", http.StatusForbidden)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		log.Printf("websocket accept: %v", err)
		return
	}
	defer conn.CloseNow()
	// A 2000 UTF-16-unit text message can be several kilobytes once JSON
	// escaped; validation below still enforces the much smaller text limit.
	conn.SetReadLimit(64 << 10)

	if s.canInject != nil && !s.canInject() {
		_ = writeError(conn, "尚未获得辅助控制权限。请在 系统设置 → 隐私与安全性 → 设备控制和数据访问（旧版 macOS 叫“辅助功能”）中允许本程序或终端，然后重新打开此页面。")
		_ = conn.Close(websocket.StatusPolicyViolation, "Accessibility permission required")
		return
	}

	sessionID := s.beginSession(conn)
	defer func() {
		if err := s.endSession(sessionID); err != nil {
			log.Printf("release held buttons: %v", err)
		}
	}()

	for {
		typ, data, err := conn.Read(context.Background())
		if err != nil {
			return
		}
		if typ != websocket.MessageText {
			_ = writeError(conn, "只接受文本输入消息")
			_ = conn.Close(websocket.StatusUnsupportedData, "text messages only")
			return
		}

		msg, err := decodeMessage(data)
		if err != nil {
			_ = writeError(conn, fmt.Sprintf("消息格式错误：%v", err))
			_ = conn.Close(websocket.StatusPolicyViolation, "invalid message")
			return
		}

		wokeOnly, err := s.handleSessionMessage(sessionID, msg)
		if errors.Is(err, errSuperseded) {
			return
		}
		if err != nil {
			log.Printf("input injection failed: %v", err)
			_ = writeError(conn, "输入注入失败，请检查 macOS 的辅助控制权限。")
			_ = conn.Close(websocket.StatusInternalError, "input injection failed")
			return
		}
		if wokeOnly {
			if err := writeAwake(conn); err != nil {
				return
			}
			continue
		}
		var ackErr error
		switch msg.Type {
		case "text":
			ackErr = writeTyped(conn, utf8.RuneCountInString(msg.Text))
		case "key":
			ackErr = writeKeyed(conn, msg.Key)
		}
		if ackErr != nil {
			return
		}
	}
}

func (s *appServer) beginSession(conn *websocket.Conn) uint64 {
	s.mu.Lock()
	previous := s.current
	if err := s.controller.releaseAll(); err != nil {
		log.Printf("release previous controller's buttons: %v", err)
	}
	s.nextID++
	s.current = &activeSession{id: s.nextID, conn: conn}
	id := s.nextID
	s.mu.Unlock()

	if previous != nil && previous.conn != conn {
		// Do not wait for the old phone to finish a close handshake before the
		// newest controller can start sending input.
		go func() {
			_ = previous.conn.Close(websocket.StatusPolicyViolation, "replaced by another controller")
		}()
	}
	return id
}

func (s *appServer) endSession(id uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.current.id != id {
		return nil
	}
	s.current = nil
	return s.controller.releaseAll()
}

func (s *appServer) handleSessionMessage(id uint64, msg message) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.current.id != id {
		return false, errSuperseded
	}
	if err := validateMessage(msg); err != nil {
		return false, err
	}
	if s.displayGate != nil && s.displayGate.shouldSuppressInput() {
		return true, nil
	}
	return false, s.controller.handle(msg)
}

// shutdown is called on Ctrl+C, before the process exits. It releases buttons
// held through the active controller and closes that controller's WebSocket.
func (s *appServer) shutdown() {
	s.mu.Lock()
	active := s.current
	if active != nil {
		if err := s.controller.releaseAll(); err != nil {
			log.Printf("release buttons on shutdown: %v", err)
		}
		s.current = nil
	}
	s.mu.Unlock()

	if active != nil {
		_ = active.conn.CloseNow()
	}
}

func writeError(conn *websocket.Conn, text string) error {
	return writeJSON(conn, struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}{Type: "error", Message: text})
}

func writeTyped(conn *websocket.Conn, chars int) error {
	return writeJSON(conn, struct {
		Type  string `json:"type"`
		Chars int    `json:"chars"`
	}{Type: "typed", Chars: chars})
}

func writeKeyed(conn *websocket.Conn, key string) error {
	return writeJSON(conn, struct {
		Type string `json:"type"`
		Key  string `json:"key"`
	}{Type: "keyed", Key: key})
}

func writeAwake(conn *websocket.Conn) error {
	return writeJSON(conn, struct {
		Type string `json:"type"`
	}{Type: "awake"})
}

func writeJSON(conn *websocket.Conn, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}
