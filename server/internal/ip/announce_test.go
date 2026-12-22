package ip

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/uuid"
	i "github.com/luskaner/ageServer/server/internal"
)

// Regression: ListenQueryConnections' goroutine used to `continue` on every
// ReadFromUDP error, hot-spinning at 100% CPU when the socket was closed.
// The fix checks for net.ErrClosed and returns instead.
func TestListenQueryConnectionsExitsOnClosedSocket(t *testing.T) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}

	done := make(chan struct{})
	go func() {
		ListenQueryConnections([]*net.UDPConn{conn})
		close(done)
	}()

	// Close the socket: the goroutine should detect ErrClosed and exit
	// rather than spinning forever.
	_ = conn.Close()

	select {
	case <-done:
		// Goroutine exited correctly after detecting closed socket.
	case <-time.After(2 * time.Second):
		t.Fatal("goroutine did not exit after socket was closed (hot-spin)")
	}
}

// Criteria 2 and 3: the responder reads up to header+id bytes but answers only
// datagrams that are EXACTLY the bare announce header, and its answer is the
// shared announcement payload (header + textual id). A launcher announce
// (header + 36 bytes of id, 45 bytes) must not be answered, otherwise servers
// on the same host would answer each other.
func TestListenQueryConnectionsOnlyAnswersTheBareHeader(t *testing.T) {
	testId := uuid.MustParse("f81d4fae-7dec-11d0-a765-00a0c91e6bf6")
	previousId := i.Id
	i.Id = testId
	t.Cleanup(func() { i.Id = previousId })

	listener, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = listener.Close() }()

	ListenQueryConnections([]*net.UDPConn{listener})

	client, err := net.DialUDP("udp4", nil, listener.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = client.Close() }()

	idText, err := testId.MarshalText()
	if err != nil {
		t.Fatalf("marshalling the test id: %v", err)
	}
	payload := make([]byte, 0, len(common.AnnounceHeader)+len(idText))
	payload = append(payload, []byte(common.AnnounceHeader)...)
	payload = append(payload, idText...)
	if len(payload) != len(common.AnnounceHeader)+common.AnnounceIdLength {
		t.Fatalf("test payload = %d bytes, want %d", len(payload), len(common.AnnounceHeader)+common.AnnounceIdLength)
	}

	read := func(timeout time.Duration) ([]byte, error) {
		buf := make([]byte, 256)
		if err := client.SetReadDeadline(time.Now().Add(timeout)); err != nil {
			return nil, err
		}
		n, err := client.Read(buf)
		if err != nil {
			return nil, err
		}
		return buf[:n], nil
	}

	silent := []struct {
		name    string
		payload []byte
	}{
		{name: "announce of header+id (45 bytes)", payload: payload},
		{name: "header plus one extra byte", payload: append(append([]byte{}, []byte(common.AnnounceHeader)...), 'x')},
		{name: "nine bytes that are not the header", payload: []byte("notTheHdr")},
	}
	for _, testCase := range silent {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := client.Write(testCase.payload); err != nil {
				t.Fatalf("writing %d bytes: %v", len(testCase.payload), err)
			}
			answer, err := read(500 * time.Millisecond)
			if err == nil {
				t.Fatalf("a %d-byte datagram %q was answered with %d bytes %q; only the bare %d-byte header may be answered",
					len(testCase.payload), testCase.payload, len(answer), answer, len(common.AnnounceHeader))
			}
			var netErr net.Error
			if !errors.As(err, &netErr) || !netErr.Timeout() {
				t.Fatalf("unexpected read error: %v", err)
			}
		})
	}

	t.Run("bare header is answered with the shared payload", func(t *testing.T) {
		if _, err := client.Write([]byte(common.AnnounceHeader)); err != nil {
			t.Fatalf("writing the %d-byte header: %v", len(common.AnnounceHeader), err)
		}
		answer, err := read(3 * time.Second)
		if err != nil {
			t.Fatalf("no answer to the bare %d-byte header %q: %v", len(common.AnnounceHeader), common.AnnounceHeader, err)
		}
		if len(answer) != len(payload) {
			t.Fatalf("answer = %d bytes %q, want %d bytes %q", len(answer), answer, len(payload), payload)
		}
		if !bytes.Equal(answer, payload) {
			t.Fatalf("answer = %q, want the shared payload %q", answer, payload)
		}
	})
}
