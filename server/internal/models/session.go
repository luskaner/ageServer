package models

import (
	"net/http"
	"sync/atomic"
	"time"

	"github.com/luskaner/ageServer/server/internal"
)

type Session interface {
	Id() SessionKey
	GetUserId() int32
	GetClientLibVersion() uint16
	GetLanguage() string
	SetLanguage(language string)
	AddMessage(message internal.A)
	WaitForMessages(ackNum uint) (uint, []internal.A)
	// Official reports whether this session was opened by an official
	// platform login (Xbox Live, or a Steam ticket that is not plaintext).
	Official() bool
	SetOfficial(official bool)
}

const sessionDuration = 5 * time.Minute

var sessionLetters = []rune("abcdefghijklmnopqrstuvwxyz0123456789")

func generateSessionId() string {
	sessionId := make([]rune, 30)
	internal.WithRng(func(rand *internal.RandReader) {
		for j := range sessionId {
			sessionId[j] = sessionLetters[rand.IntN(len(sessionLetters))]
		}
	})
	return string(sessionId)
}

type SessionData struct {
	id               SessionKey
	clientLibVersion uint16
	userId           int32
	messageChan      chan internal.A
	// official is set by Platformlogin: true for Xbox Live and for Steam
	// unless the last Steam ticket was plaintext (emulated).
	official atomic.Bool
	// language is the login language sent by the client; presence labels are
	// resolved per recipient session language.
	language atomic.Pointer[string]
}

func (s *SessionData) Id() SessionKey {
	return s.id
}

func (s *SessionData) GetUserId() int32 {
	return s.userId
}

func (s *SessionData) GetClientLibVersion() uint16 {
	return s.clientLibVersion
}

func (s *SessionData) GetLanguage() string {
	if language := s.language.Load(); language != nil {
		return *language
	}
	return ""
}

func (s *SessionData) SetLanguage(language string) {
	s.language.Store(&language)
}

func (s *SessionData) Official() bool {
	return s.official.Load()
}

func (s *SessionData) SetOfficial(official bool) {
	s.official.Store(official)
}

func (s *SessionData) AddMessage(message internal.A) {
	// Non-blocking send: if the channel is full (client stopped polling),
	// drop the message instead of blocking the caller's goroutine forever.
	select {
	case s.messageChan <- message:
	default:
	}
}

// waitForMessagesTimeout is how long readSession long-polls for a message
// before returning whatever it has (possibly nothing).
const waitForMessagesTimeout = 19 * time.Second

func (s *SessionData) WaitForMessages(ackNum uint) (uint, []internal.A) {
	return s.waitForMessages(ackNum, waitForMessagesTimeout)
}

func (s *SessionData) waitForMessages(ackNum uint, timeout time.Duration) (uint, []internal.A) {
	var results []internal.A
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case msg := <-s.messageChan:
			results = append(results, msg)
			for len(results) < cap(s.messageChan) {
				select {
				case msg = <-s.messageChan:
					results = append(results, msg)
				default:
					// The acknowledgement advances once per message
					// handed to the client, not once per batch.
					return ackNum + uint(len(results)), results
				}
			}
		case <-timer.C:
			return ackNum + uint(len(results)), results
		}
	}
}

type SessionKey = string

type Sessions interface {
	Create(userId int32, clientLibVersion uint16) string
	GetById(id string) (Session, bool)
	GetByUserId(userId int32) (Session, bool)
	Delete(id string)
	ResetExpiry(id string)
	Initialize()
}

type MainSessions struct {
	baseSessions *BaseSessions[SessionKey, SessionData]
}

func (s *MainSessions) Initialize() {
	s.baseSessions = NewBaseSessions[SessionKey, SessionData](sessionDuration)
}

func (s *MainSessions) Create(userId int32, clientLibVersion uint16) string {
	newId := generateSessionId()
	sess := &SessionData{
		id:               newId,
		userId:           userId,
		clientLibVersion: clientLibVersion,
		messageChan:      make(chan internal.A, 100),
	}
	s.baseSessions.CreateSession(func() string { return newId }, sess)
	return newId
}

func (s *MainSessions) GetById(id string) (Session, bool) {
	baseSess, exists := s.baseSessions.Get(id)
	if !exists {
		return nil, false
	}
	return baseSess.Data(), true
}

func (s *MainSessions) getFirstByCondition(fn func(sess Session) bool) (Session, bool) {
	for sess := range s.baseSessions.Values() {
		if data := sess.Data(); fn(sess.Data()) {
			return data, true
		}
	}
	return nil, false
}

func (s *MainSessions) GetByUserId(userId int32) (Session, bool) {
	for sess := range s.baseSessions.Values() {
		if data := sess.Data(); data.GetUserId() == userId {
			return data, true
		}
	}
	return nil, false
}

func (s *MainSessions) Delete(id string) {
	s.baseSessions.Delete(id)
}

func (s *MainSessions) ResetExpiry(id string) {
	s.baseSessions.ResetExpiryTimer(id)
}

// SessionOf returns the session attached to the request, if any.
//
// It is the non-panicking counterpart of SessionOrPanic and exists for the
// public /community API, which is served without SessionMiddleware: those
// handlers must never assume a session is present (docs/community-api-implementation.md
// §D3). It cannot be called Session because that name is the type itself.
func SessionOf(r *http.Request) (Session, bool) {
	return session(r)
}

func SessionOrPanic(r *http.Request) Session {
	sessAny, ok := session(r)
	if !ok {
		panic("Session should have been set already")
	}
	return sessAny
}

func session(r *http.Request) (Session, bool) {
	sess, ok := r.Context().Value("session").(Session)
	return sess, ok
}
