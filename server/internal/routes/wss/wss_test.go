package wss

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/lxzan/gws"
)

//go:fix inline
func float64Ptr(v float64) *float64 { return new(v) }

//go:fix inline
func stringPtr(v string) *string { return new(v) }

// Regression: parseMessage used unchecked type assertions that panicked on
// malformed JSON from unauthenticated clients.
func TestParseMessageMalformedInput(t *testing.T) {
	cases := []struct {
		name  string
		frame wssFrame
	}{
		{"missing operation", wssFrame{}},
		{"operation is null", wssFrame{Operation: nil, SessionToken: new("x")}},
		{"operation is NaN", wssFrame{Operation: new(math.NaN())}},
		{"operation is negative", wssFrame{Operation: float64Ptr(-1)}},
		{"operation above uint32", wssFrame{Operation: float64Ptr(float64(math.MaxUint32) + 1)}},
		{"zero operation without token", wssFrame{Operation: float64Ptr(0)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("panicked: %v", r)
				}
			}()
			op, sess := parseMessage(nil, tc.frame, nil)
			if op != 0 || sess != nil {
				t.Fatalf("parseMessage = (%d, %v), want (0, nil)", op, sess)
			}
		})
	}
}

// TestParseMessageValidSession cubre las ramas de parseMessage que requieren una
// infraestructura real de sesiones: login válido, sessionToken inválido y
// operación no-cero con/sin sesión actual.
func TestParseMessageValidSession(t *testing.T) {
	i.InitializeRng(42)
	sessions := &models.MainSessions{}
	sessions.Initialize()
	sid := sessions.Create(1, 200)

	t.Run("validLogin", func(t *testing.T) {
		op, sess := parseMessage(sessions, wssFrame{Operation: float64Ptr(0), SessionToken: new(sid)}, nil)
		if op != 0 {
			t.Fatalf("op = %d, want 0", op)
		}
		if sess == nil {
			t.Fatal("expected a session")
		}
	})

	t.Run("invalidSessionToken", func(t *testing.T) {
		op, sess := parseMessage(sessions, wssFrame{Operation: float64Ptr(0), SessionToken: new("does-not-exist")}, nil)
		if op != 0 {
			t.Fatalf("op = %d, want 0", op)
		}
		if sess != nil {
			t.Fatal("expected nil session")
		}
	})

	t.Run("nonZeroNoCurrent", func(t *testing.T) {
		op, sess := parseMessage(sessions, wssFrame{Operation: float64Ptr(5)}, nil)
		if op != 5 {
			t.Fatalf("op = %d, want 5", op)
		}
		if sess != nil {
			t.Fatal("expected nil session")
		}
	})

	t.Run("nonZeroWithCurrent", func(t *testing.T) {
		current, _ := sessions.GetById(sid)
		op, sess := parseMessage(sessions, wssFrame{Operation: float64Ptr(3)}, current)
		if op != 3 {
			t.Fatalf("op = %d, want 3", op)
		}
		if sess == nil {
			t.Fatal("expected a session")
		}
	})
}

// TestComputeData cubre la función pura computeData: data vacía, pequeña (con
// hash) y grande (truncada por encima del umbral de 4096 bytes).
func TestComputeData(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		d := computeData(nil)
		if len(d.Body.Body) != 0 {
			t.Fatalf("expected empty body, got %d bytes", len(d.Body.Body))
		}
	})

	t.Run("small", func(t *testing.T) {
		d := computeData([]byte("hello"))
		if string(d.Body.Body) != "hello" {
			t.Fatalf("body = %q, want hello", string(d.Body.Body))
		}
		var zero [64]byte
		if d.BodyHash.BodyHash == zero {
			t.Fatal("expected non-zero hash")
		}
	})

	t.Run("large", func(t *testing.T) {
		large := bytes.Repeat([]byte("a"), 5000)
		d := computeData(large)
		if len(d.Body.Body) != 0 {
			t.Fatalf("large body should be truncated, got %d bytes", len(d.Body.Body))
		}
	})
}

// fakeGame satisface models.Game embebiendo la interfaz y sobrescribiendo
// únicamente Sessions(), que es lo único que usa wss.Handle.
type fakeGame struct {
	models.Game
	sessions models.Sessions
}

func (f *fakeGame) Sessions() models.Sessions {
	return f.sessions
}

func buildMaskedFrame(opcode gws.Opcode, fin bool, payload []byte) []byte {
	var frame bytes.Buffer
	frame.Grow(len(payload) + 14)
	first := byte(opcode) & 0x0f
	if fin {
		first |= 0x80
	}
	frame.WriteByte(first)
	n := len(payload)
	switch {
	case n <= 125:
		frame.WriteByte(0x80 | byte(n))
	case n <= 0xffff:
		frame.WriteByte(0x80 | 126)
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(n))
		frame.Write(b[:])
	default:
		frame.WriteByte(0x80 | 127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		frame.Write(b[:])
	}
	mask := [4]byte{0x12, 0x34, 0x56, 0x78}
	frame.Write(mask[:])
	masked := make([]byte, n)
	for idx, ch := range payload {
		masked[idx] = ch ^ mask[idx&3]
	}
	frame.Write(masked)
	return frame.Bytes()
}

func buildMaskedTextFrame(payload []byte, fin bool) []byte {
	return buildMaskedFrame(gws.OpcodeText, fin, payload)
}

// buildMaskedFrameHeader devuelve solo la cabecera (con clave de máscara) de un
// frame que declara payloadLen bytes de contenido, sin enviar el contenido. gws
// rechaza un frame sobredimensionado desde la cabecera, así que el servidor
// cierra sin dejar datos sin leer en el socket (que provocarían un RST y
// podrían perder el frame de cierre 1009).
func buildMaskedFrameHeader(opcode gws.Opcode, fin bool, payloadLen uint64) []byte {
	var frame bytes.Buffer
	first := byte(opcode) & 0x0f
	if fin {
		first |= 0x80
	}
	frame.WriteByte(first)
	switch {
	case payloadLen <= 125:
		frame.WriteByte(0x80 | byte(payloadLen))
	case payloadLen <= 0xffff:
		frame.WriteByte(0x80 | 126)
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(payloadLen))
		frame.Write(b[:])
	default:
		frame.WriteByte(0x80 | 127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], payloadLen)
		frame.Write(b[:])
	}
	frame.Write([]byte{0x12, 0x34, 0x56, 0x78})
	return frame.Bytes()
}

// readServerCloseFrame lee un frame de cierre del servidor (sin máscara) y
// devuelve su código y motivo.
func readServerCloseFrame(t *testing.T, conn net.Conn, timeout time.Duration) (uint16, string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	var header [2]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		t.Fatalf("read close frame header: %v", err)
	}
	if header[0]&0x0f != 0x8 {
		t.Fatalf("unexpected opcode %d, want close", header[0]&0x0f)
	}
	length := uint64(header[1] & 0x7f)
	switch length {
	case 126:
		var b [2]byte
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			t.Fatalf("read close frame length: %v", err)
		}
		length = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err := io.ReadFull(conn, b[:]); err != nil {
			t.Fatalf("read close frame length: %v", err)
		}
		length = binary.BigEndian.Uint64(b[:])
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(conn, payload); err != nil {
		t.Fatalf("read close frame payload: %v", err)
	}
	if len(payload) < 2 {
		t.Fatalf("close frame payload too short: %d bytes", len(payload))
	}
	return binary.BigEndian.Uint16(payload[:2]), string(payload[2:])
}

func waitHandleDone(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for server handler")
	}
}

type testWSSServer struct {
	server   *httptest.Server
	sessions *models.MainSessions
	done     chan struct{}
}

func newTestWSSServer(t *testing.T) *testWSSServer {
	t.Helper()
	i.InitializeRng(42)
	sessions := &models.MainSessions{}
	sessions.Initialize()
	g := &fakeGame{sessions: sessions}
	done := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), models.GameContextKey, g)
		Handle(w, r.WithContext(ctx))
		select {
		case done <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(server.Close)
	return &testWSSServer{server: server, sessions: sessions, done: done}
}

func (s *testWSSServer) dial(t *testing.T) *gws.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(s.server.URL, "http")
	client, _, err := gws.NewClient(new(gws.BuiltinEventHandler), &gws.ClientOption{Addr: wsURL})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = client.NetConn().Close() })
	return client
}

// TestHandleWebSocketFullFlow cubre el flujo completo de wss.Handle usando un
// cliente WebSocket real (gws) contra un httptest.Server: handshake, login con
// sessionToken, almacenamiento de conexión y limpieza al cerrar.
func TestHandleWebSocketFullFlow(t *testing.T) {
	i.InitializeRng(42)
	sessions := &models.MainSessions{}
	sessions.Initialize()
	sid := sessions.Create(1, 200)
	g := &fakeGame{sessions: sessions}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), models.GameContextKey, g)
		Handle(w, r.WithContext(ctx))
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")

	client, _, err := gws.NewClient(new(gws.BuiltinEventHandler), &gws.ClientOption{Addr: wsURL})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = client.NetConn().Close() }()

	// Login con sessionToken válido.
	login := fmt.Sprintf(`{"operation":0,"sessionToken":"%s"}`, sid)
	if err := client.WriteMessage(gws.OpcodeText, []byte(login)); err != nil {
		t.Fatalf("write login: %v", err)
	}

	// Esperar a que el servidor almacene la conexión.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := connections.Load(sid); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := connections.Load(sid); !ok {
		t.Fatal("connection not stored after login")
	}

	// Mensaje adicional con operación no-cero para ejercitar el bucle.
	_ = client.WriteMessage(gws.OpcodeText, []byte(`{"operation":3}`))

	// Cerrar el cliente; el servidor debe romper el bucle y limpiar la conexión.
	_ = client.NetConn().Close()

	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := connections.Load(sid); !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestHandleRejectsOversizedPreAuthFrame(t *testing.T) {
	origMax := maxWSSMessageBytes
	t.Cleanup(func() { maxWSSMessageBytes = origMax })
	maxWSSMessageBytes = 4 * 1024

	srv := newTestWSSServer(t)
	client := srv.dial(t)

	rawFrame := buildMaskedFrameHeader(gws.OpcodeText, true, 8*1024)

	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := client.NetConn().Write(rawFrame); err != nil {
		t.Fatalf("write frame: %v", err)
	}

	code, _ := readServerCloseFrame(t, client.NetConn(), 5*time.Second)
	if code != 1009 {
		t.Fatalf("close code = %d, want 1009", code)
	}
	waitHandleDone(t, srv.done)

	runtime.ReadMemStats(&after)
	if delta := after.TotalAlloc - before.TotalAlloc; delta > 1*1024*1024 {
		t.Fatalf("excessive server allocation: %d bytes", delta)
	}
	if n := connections.Len(); n != 0 {
		t.Fatalf("connections not empty: %d", n)
	}
}

func TestHandleRejectsFragmentedOversizedFrame(t *testing.T) {
	origMax := maxWSSMessageBytes
	t.Cleanup(func() { maxWSSMessageBytes = origMax })
	// La suma de ambos frames (616 bytes con cabeceras) cabe en el buffer de
	// lectura de gws (1024 bytes), así que el socket no deja datos sin leer al
	// cerrar y el frame 1009 llega de forma fiable.
	maxWSSMessageBytes = 512

	srv := newTestWSSServer(t)
	client := srv.dial(t)

	first := buildMaskedTextFrame(bytes.Repeat([]byte("a"), 300), false)
	second := buildMaskedFrame(gws.OpcodeContinuation, true, bytes.Repeat([]byte("b"), 300))
	raw := append(first, second...)
	if _, err := client.NetConn().Write(raw); err != nil {
		t.Fatalf("write frames: %v", err)
	}

	code, _ := readServerCloseFrame(t, client.NetConn(), 5*time.Second)
	if code != 1009 {
		t.Fatalf("close code = %d, want 1009", code)
	}
	waitHandleDone(t, srv.done)
	if n := connections.Len(); n != 0 {
		t.Fatalf("connections not empty: %d", n)
	}
}

func TestHandlePreAuthReadTimeout(t *testing.T) {
	origTimeout := wssPreAuthReadTimeout
	t.Cleanup(func() { wssPreAuthReadTimeout = origTimeout })
	wssPreAuthReadTimeout = 200 * time.Millisecond

	srv := newTestWSSServer(t)
	client := srv.dial(t)

	start := time.Now()
	code, _ := readServerCloseFrame(t, client.NetConn(), time.Second)
	elapsed := time.Since(start)
	if elapsed >= time.Second {
		t.Fatalf("server did not close before 1s (elapsed %v, code %d)", elapsed, code)
	}
	waitHandleDone(t, srv.done)
	if n := connections.Len(); n != 0 {
		t.Fatalf("connections not empty: %d", n)
	}
}

func TestHandleRejectsMalformedLogin(t *testing.T) {
	cases := []struct {
		name       string
		message    string
		wantReason string
	}{
		{"invalidJSON", `{"operation":0`, "Invalid login message"},
		{"operationNotNumber", `{"operation":"zero","sessionToken":"x"}`, "Invalid login message"},
		{"unknownToken", `{"operation":0,"sessionToken":"does-not-exist"}`, "Invalid login message data"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newTestWSSServer(t)
			client := srv.dial(t)

			if err := client.WriteMessage(gws.OpcodeText, []byte(tc.message)); err != nil {
				t.Fatalf("write login: %v", err)
			}
			code, reason := readServerCloseFrame(t, client.NetConn(), 5*time.Second)
			if code != 1000 {
				t.Fatalf("close code = %d, want 1000", code)
			}
			if reason != tc.wantReason {
				t.Fatalf("close reason = %q, want %q", reason, tc.wantReason)
			}
			waitHandleDone(t, srv.done)
			if n := connections.Len(); n != 0 {
				t.Fatalf("connections not empty: %d", n)
			}
		})
	}
}

func TestHandleRejectsOversizedPostAuthFrame(t *testing.T) {
	origMax := maxWSSMessageBytes
	t.Cleanup(func() { maxWSSMessageBytes = origMax })
	maxWSSMessageBytes = 4 * 1024

	srv := newTestWSSServer(t)
	sid := srv.sessions.Create(1, 200)
	client := srv.dial(t)

	login := fmt.Sprintf(`{"operation":0,"sessionToken":"%s"}`, sid)
	if err := client.WriteMessage(gws.OpcodeText, []byte(login)); err != nil {
		t.Fatalf("write login: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := connections.Load(sid); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, ok := connections.Load(sid); !ok {
		t.Fatal("connection not stored after login")
	}

	rawFrame := buildMaskedFrameHeader(gws.OpcodeText, true, 8*1024)
	if _, err := client.NetConn().Write(rawFrame); err != nil {
		t.Fatalf("write oversized frame: %v", err)
	}

	code, _ := readServerCloseFrame(t, client.NetConn(), 5*time.Second)
	if code != 1009 {
		t.Fatalf("close code = %d, want 1009", code)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if connections.Len() == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if n := connections.Len(); n != 0 {
		t.Fatalf("connections not empty: %d", n)
	}
	waitHandleDone(t, srv.done)
}
