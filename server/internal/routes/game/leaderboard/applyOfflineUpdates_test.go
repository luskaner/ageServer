package leaderboard

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestApplyOfflineUpdatesDoesNotLogFormBody(t *testing.T) {
	originalStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("create stdout pipe: %v", err)
	}
	os.Stdout = writer
	outputCh := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(reader)
		outputCh <- string(data)
	}()
	restored := false
	restore := func() {
		if restored {
			return
		}
		restored = true
		os.Stdout = originalStdout
		_ = writer.Close()
		_ = reader.Close()
	}
	defer restore()

	const marker = "SENSITIVE_LOG_MARKER"
	form := url.Values{}
	form.Set("updates", marker+"_"+strings.Repeat("A", 4096))
	req := httptest.NewRequest(http.MethodPost, "/game/leaderboard/applyOfflineUpdates", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	recorder := httptest.NewRecorder()
	ApplyOfflineUpdates(recorder, req)

	os.Stdout = originalStdout
	_ = writer.Close()
	output := <-outputCh
	_ = reader.Close()
	restored = true

	if strings.Contains(output, marker) {
		t.Fatalf("request body leaked into logs: %q", output)
	}
	var response []any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("response is not JSON: %v (body %q)", err, recorder.Body.String())
	}
	if len(response) != 3 {
		t.Fatalf("response has %d fields, want 3: %q", len(response), recorder.Body.String())
	}
}
