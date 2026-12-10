package ipc

import (
	"bytes"
	"crypto/x509"
	"encoding/gob"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/luskaner/ageServer/common"
	"github.com/luskaner/ageServer/common/executor/exec"
	"github.com/luskaner/ageServer/common/game"
	"github.com/luskaner/ageServer/launcher-common/ipc"
	"github.com/luskaner/ageServer/launcher-config-admin-agent/internal"
)

// Regression: after an undecodable action the loop used to `continue`, and
// since the gob stream state is corrupt it would block/error forever instead
// of dropping the malicious or broken client.
func TestHandleClientReturnsOnUndecodableAction(t *testing.T) {
	server, client := net.Pipe()
	defer func() { _ = client.Close() }()

	done := make(chan bool, 1)
	go func() {
		handleClient("", server)
		done <- true
	}()

	// A complete gob frame with an unexpected type fails Decode immediately
	// (type mismatch, not EOF) after being fully consumed.
	if err := gob.NewEncoder(client).Encode("not-an-action"); err != nil {
		t.Fatal(err)
	}

	// The agent must answer with ErrDecode before dropping the connection.
	_ = client.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	var replyCode int
	if err := gob.NewDecoder(client).Decode(&replyCode); err != nil {
		t.Fatalf("no ErrDecode response: %v", err)
	}
	if replyCode != internal.ErrDecode {
		t.Fatalf("reply = %d, want ErrDecode (%d)", replyCode, internal.ErrDecode)
	}

	select {
	case <-done:
		// Expected: connection dropped right after answering ErrDecode.
	case <-time.After(500 * time.Millisecond):
		t.Fatal("handleClient did not return after an undecodable action (infinite error loop)")
	}
}

func TestHandleClientEOFExitsCleanly(t *testing.T) {
	server, client := net.Pipe()
	defer func() { _ = server.Close() }()

	done := make(chan bool, 1)
	go func() {
		handleClient("", server)
		done <- true
	}()

	_ = client.Close()

	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("handleClient did not return on EOF")
	}
}

// -------------------------------------------------------------------
// helpers
// -------------------------------------------------------------------

func encodeCommand(t *testing.T, cmd any) *gob.Decoder {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(cmd); err != nil {
		t.Fatal(err)
	}
	return gob.NewDecoder(&buf)
}

func sendSetup(t *testing.T, cmd ipc.SetupCommand) int {
	t.Helper()
	return handleSetUp("", encodeCommand(t, cmd))
}

func sendRevert(t *testing.T, cmd ipc.RevertCommand) int {
	t.Helper()
	return handleRevert("", encodeCommand(t, cmd))
}

func successRunSetUpFn() func(string, net.IP, bool, bool, bool, bool, *x509.Certificate, string, io.Writer, func(*exec.Options)) *exec.Result {
	return func(string, net.IP, bool, bool, bool, bool, *x509.Certificate, string, io.Writer, func(*exec.Options)) *exec.Result {
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
}

func successRunRevertFn() func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
	return func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
}

// -------------------------------------------------------------------
// handleSetUp: exit code propagation and flag marking
// -------------------------------------------------------------------

// handleSetUp has to hand the elevated run's exit code back verbatim:
// config.exe maps it to what the journal records, so masking or replacing it
// here would make the undo do the wrong work.
func TestHandleSetUpPropagatesElevatedExitCode(t *testing.T) {
	resetIPCState(t)
	runSetUpFn = func(string, net.IP, bool, bool, bool, bool, *x509.Certificate, string, io.Writer, func(*exec.Options)) *exec.Result {
		return &exec.Result{ExitCode: 42, Err: errors.New("elevated failure")}
	}
	code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, IP: net.ParseIP("127.0.0.2")})
	if code != 42 {
		t.Fatalf("code=%d want the elevated exit code 42", code)
	}
	if mappedIps {
		t.Error("mappedIps must not be marked when the elevated run failed")
	}
	if addedCert {
		t.Error("addedCert must not be marked when the elevated run failed")
	}
}

// Only a SUCCESSFUL elevated run may mark what was applied, and it marks
// exactly the kinds it was asked for; a later failure must not unmark them
// (the revert needs the memory to know what to undo).
func TestHandleSetUpMarksFlagsOnlyOnSuccess(t *testing.T) {
	resetIPCState(t)
	parseCertFn = func([]byte) (*x509.Certificate, error) { return makeValidCert(game.AoE2), nil }
	var calls int
	runSetUpFn = func(string, net.IP, bool, bool, bool, bool, *x509.Certificate, string, io.Writer, func(*exec.Options)) *exec.Result {
		calls++
		if calls == 1 || calls == 3 {
			return &exec.Result{ExitCode: 9, Err: errors.New("elevated failure")}
		}
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
	// A failed certificate pass marks nothing.
	if code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, Certificate: []byte("cert")}); code != 9 {
		t.Fatalf("failing certificate pass = %d, want 9", code)
	}
	if addedCert || mappedIps {
		t.Fatalf("after a failed certificate pass addedCert=%v mappedIps=%v, want both false", addedCert, mappedIps)
	}
	// A successful hosts+certificate pass marks both.
	if code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, IP: net.ParseIP("127.0.0.2"), Certificate: []byte("cert")}); code != common.ErrSuccess {
		t.Fatalf("successful pass = %d, want success", code)
	}
	if !mappedIps || !addedCert {
		t.Fatalf("after a successful pass mappedIps=%v addedCert=%v, want both true", mappedIps, addedCert)
	}
	// A later failed pass must not unmark what earlier successes applied.
	if code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, IP: net.ParseIP("127.0.0.3")}); code != 9 {
		t.Fatalf("failing hosts pass = %d, want 9", code)
	}
	if !mappedIps || !addedCert {
		t.Fatalf("after a failed later pass mappedIps=%v addedCert=%v, want both still true", mappedIps, addedCert)
	}
}

// A setup asked for hosts only marks only the hosts flag.
func TestHandleSetUpSuccessMarksOnlyRequestedKinds(t *testing.T) {
	resetIPCState(t)
	runSetUpFn = successRunSetUpFn()
	if code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, IP: net.ParseIP("127.0.0.2")}); code != common.ErrSuccess {
		t.Fatalf("code=%d want success", code)
	}
	if !mappedIps {
		t.Fatal("mappedIps should be true after a successful hosts setup")
	}
	if addedCert {
		t.Fatal("addedCert should stay false when no certificate was requested")
	}
}

// A buffer failure means the elevated run never happened: nothing may be
// marked (and the nil result must not be dereferenced).
func TestHandleSetUpBufferFailureMarksNothing(t *testing.T) {
	resetIPCState(t)
	parseCertFn = func([]byte) (*x509.Certificate, error) { return makeValidCert(game.AoE2), nil }
	bufferFn = func(string, func(writer io.Writer)) error { return errors.New("buffer fail") }
	runSetUpFn = func(string, net.IP, bool, bool, bool, bool, *x509.Certificate, string, io.Writer, func(*exec.Options)) *exec.Result {
		t.Error("the elevated setup must not run when the buffer fails")
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
	code := sendSetup(t, ipc.SetupCommand{GameId: game.AoE2, IP: net.ParseIP("127.0.0.2"), Certificate: []byte("cert")})
	if code != common.ErrFileLog {
		t.Fatalf("code=%d want ErrFileLog", code)
	}
	if mappedIps || addedCert {
		t.Fatalf("buffer failure marked mappedIps=%v addedCert=%v, want both false", mappedIps, addedCert)
	}
}

// -------------------------------------------------------------------
// handleRevert: nothing to do, and what to do
// -------------------------------------------------------------------

// With no kind requested there is nothing to revert, whatever the agent
// remembers: the elevated side must not run at all and the memory of what was
// applied stays untouched.
func TestHandleRevertNoFlagsRequestedRunsNothing(t *testing.T) {
	resetIPCState(t)
	mappedIps = true
	addedCert = true
	runRevertFn = func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
		t.Error("the elevated revert must not run when neither kind is requested")
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
	code := sendRevert(t, ipc.RevertCommand{})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want success", code)
	}
	if !mappedIps || !addedCert {
		t.Fatalf("memory changed to mappedIps=%v addedCert=%v without a revert, want both still true", mappedIps, addedCert)
	}
}

// Symmetrically, with nothing remembered there is nothing to undo, whatever
// the message asks: "Everything is already reverted." and no elevated run.
func TestHandleRevertNothingRememberedRunsNothing(t *testing.T) {
	resetIPCState(t)
	runRevertFn = func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
		t.Error("the elevated revert must not run when nothing is remembered")
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
	code := sendRevert(t, ipc.RevertCommand{IPs: true, Certificate: true})
	if code != common.ErrSuccess {
		t.Fatalf("code=%d want success", code)
	}
}

// The elevated revert is asked for the intersection of what the message asks
// and what this process remembers doing, and a success clears exactly the
// kinds that were reverted.
func TestHandleRevertRequestsOnlyFlaggedAndRemembered(t *testing.T) {
	cases := []struct {
		name                  string
		mapped, added         bool
		msg                   ipc.RevertCommand
		wantIps, wantCert     bool
		wantMapped, wantAdded bool
	}{
		{
			name:   "both remembered both asked",
			mapped: true, added: true,
			msg:     ipc.RevertCommand{IPs: true, Certificate: true},
			wantIps: true, wantCert: true,
			wantMapped: false, wantAdded: false,
		},
		{
			name:   "both remembered only IPs asked",
			mapped: true, added: true,
			msg:     ipc.RevertCommand{IPs: true},
			wantIps: true, wantCert: false,
			wantMapped: false, wantAdded: true,
		},
		{
			name:   "both remembered only certificate asked",
			mapped: true, added: true,
			msg:     ipc.RevertCommand{Certificate: true},
			wantIps: false, wantCert: true,
			wantMapped: true, wantAdded: false,
		},
		{
			name:   "only IPs remembered",
			mapped: true, added: false,
			msg:     ipc.RevertCommand{IPs: true, Certificate: true},
			wantIps: true, wantCert: false,
			wantMapped: false, wantAdded: false,
		},
		{
			name:   "only certificate remembered",
			mapped: false, added: true,
			msg:     ipc.RevertCommand{IPs: true, Certificate: true},
			wantIps: false, wantCert: true,
			wantMapped: false, wantAdded: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetIPCState(t)
			mappedIps = c.mapped
			addedCert = c.added
			var gotIps, gotCert bool
			runRevertFn = func(ips bool, cert bool, _ bool, _ string, _ io.Writer, _ func(*exec.Options)) *exec.Result {
				gotIps, gotCert = ips, cert
				return &exec.Result{ExitCode: common.ErrSuccess}
			}
			code := sendRevert(t, c.msg)
			if code != common.ErrSuccess {
				t.Fatalf("code=%d want success", code)
			}
			if gotIps != c.wantIps || gotCert != c.wantCert {
				t.Fatalf("elevated revert asked with IPs=%v Certificate=%v, want IPs=%v Certificate=%v", gotIps, gotCert, c.wantIps, c.wantCert)
			}
			if mappedIps != c.wantMapped || addedCert != c.wantAdded {
				t.Fatalf("after success memory is mappedIps=%v addedCert=%v, want mappedIps=%v addedCert=%v", mappedIps, addedCert, c.wantMapped, c.wantAdded)
			}
		})
	}
}

// After a successful revert the agent remembers the work is gone: repeating
// the same revert is a no-op that does not reach the elevated side again.
func TestHandleRevertRemembersAfterSuccess(t *testing.T) {
	resetIPCState(t)
	mappedIps = true
	addedCert = true
	var calls int
	runRevertFn = func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
		calls++
		return &exec.Result{ExitCode: common.ErrSuccess}
	}
	msg := ipc.RevertCommand{IPs: true, Certificate: true}
	if code := sendRevert(t, msg); code != common.ErrSuccess {
		t.Fatalf("first revert = %d, want success", code)
	}
	if code := sendRevert(t, msg); code != common.ErrSuccess {
		t.Fatalf("repeated revert = %d, want success", code)
	}
	if calls != 1 {
		t.Fatalf("elevated revert ran %d times, want 1", calls)
	}
	if mappedIps || addedCert {
		t.Fatalf("after the revert memory is mappedIps=%v addedCert=%v, want both false", mappedIps, addedCert)
	}
}

// A failed revert keeps the memory of what was applied, so a retry actually
// reaches the elevated side again instead of being swallowed as a no-op.
func TestHandleRevertFailureKeepsMemoryForRetry(t *testing.T) {
	resetIPCState(t)
	mappedIps = true
	var calls int
	runRevertFn = func(bool, bool, bool, string, io.Writer, func(*exec.Options)) *exec.Result {
		calls++
		return &exec.Result{ExitCode: 5, Err: errors.New("revert failure")}
	}
	msg := ipc.RevertCommand{IPs: true}
	if code := sendRevert(t, msg); code != 5 {
		t.Fatalf("first revert = %d, want 5", code)
	}
	if !mappedIps {
		t.Fatal("a failed revert must not clear the memory of the mapped IPs")
	}
	if code := sendRevert(t, msg); code != 5 {
		t.Fatalf("retry = %d, want 5", code)
	}
	if calls != 2 {
		t.Fatalf("elevated revert ran %d times, want 2 (the retry must reach it)", calls)
	}
}
