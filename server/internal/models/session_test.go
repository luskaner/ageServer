package models

import (
	"testing"
	"time"

	"github.com/luskaner/ageServer/server/internal"
)

func TestAddMessageNonBlockingWhenFull(t *testing.T) {
	sess := &SessionData{
		messageChan: make(chan internal.A, 2),
	}

	// Fill the buffer.
	for i := range 2 {
		sess.AddMessage(internal.A{int32(i)})
	}

	// This must NOT block even though the channel is full.
	done := make(chan struct{})
	go func() {
		sess.AddMessage(internal.A{99})
		close(done)
	}()

	select {
	case <-done:
		// Non-blocking send completed (message was dropped).
	case <-time.After(time.Second):
		t.Fatal("AddMessage blocked on full channel — goroutine leak")
	}
}

func TestWaitForMessagesDrainsChannel(t *testing.T) {
	sess := &SessionData{
		messageChan: make(chan internal.A, 10),
	}
	expected := []internal.A{{1}, {2}, {3}}
	for _, msg := range expected {
		sess.AddMessage(msg)
	}

	ackNum, results := sess.WaitForMessages(0)
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	if ackNum != 3 {
		t.Fatalf("ackNum = %d, want 3 (one per message read)", ackNum)
	}
}

func TestWaitForMessagesAckAdvancesPerMessage(t *testing.T) {
	for _, count := range []int{0, 1, 2, 3} {
		sess := &SessionData{
			messageChan: make(chan internal.A, 10),
		}
		for i := range count {
			sess.AddMessage(internal.A{i})
		}

		ackNum, results := sess.waitForMessages(7, 20*time.Millisecond)
		if len(results) != count {
			t.Fatalf("count %d: results = %d, want %d", count, len(results), count)
		}
		if want := uint(7 + count); ackNum != want {
			t.Fatalf("count %d: ackNum = %d, want %d", count, ackNum, want)
		}
		for i, msg := range results {
			if msg[0] != i {
				t.Fatalf("count %d: results[%d] = %v, want [%d] (order preserved)", count, i, msg, i)
			}
		}
	}
}

func TestWaitForMessagesAckAtChannelCapacity(t *testing.T) {
	sess := &SessionData{
		messageChan: make(chan internal.A, 3),
	}
	for i := range 3 {
		sess.AddMessage(internal.A{i})
	}

	// A full channel takes the timer path; the acknowledgement must still
	// advance by every message in the batch.
	ackNum, results := sess.waitForMessages(7, 20*time.Millisecond)
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	if ackNum != 10 {
		t.Fatalf("ackNum = %d, want 10", ackNum)
	}
}

func TestWaitForMessagesConsecutivePolls(t *testing.T) {
	sess := &SessionData{
		messageChan: make(chan internal.A, 10),
	}
	sess.AddMessage(internal.A{1})
	sess.AddMessage(internal.A{2})

	ackNum, results := sess.waitForMessages(7, 20*time.Millisecond)
	if ackNum != 9 || len(results) != 2 {
		t.Fatalf("first poll: ackNum = %d, results = %d, want 9 and 2", ackNum, len(results))
	}

	// An empty poll leaves the acknowledgement unchanged.
	ackNum, results = sess.waitForMessages(ackNum, 20*time.Millisecond)
	if ackNum != 9 || len(results) != 0 {
		t.Fatalf("empty poll: ackNum = %d, results = %d, want 9 and 0", ackNum, len(results))
	}

	sess.AddMessage(internal.A{3})
	ackNum, results = sess.waitForMessages(ackNum, 20*time.Millisecond)
	if ackNum != 10 || len(results) != 1 || results[0][0] != 3 {
		t.Fatalf("third poll: ackNum = %d, results = %v, want 10 and [[3]]", ackNum, results)
	}
}

func TestSessionOfficial(t *testing.T) {
	sessions := &MainSessions{}
	sessions.Initialize()

	sid := sessions.Create(1, 200)
	sess, ok := sessions.GetById(sid)
	if !ok {
		t.Fatal("session not found")
	}
	if sess.Official() {
		t.Fatal("official should default to false")
	}

	sess.SetOfficial(true)
	if !sess.Official() {
		t.Fatal("official was not stored in the session")
	}
}
