package wss

import (
	"crypto/sha512"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/luskaner/ageServer/common/logger/serverCommunication"
	"github.com/luskaner/ageServer/common/logger/serverCommunication/wss"
	i "github.com/luskaner/ageServer/server/internal"
	"github.com/luskaner/ageServer/server/internal/logger"
	"github.com/luskaner/ageServer/server/internal/models"
	"github.com/lxzan/gws"
)

var (
	connections = i.NewSafeMap[string, *gws.Conn]()

	maxWSSMessageBytes    = 64 * 1024
	wssPreAuthReadTimeout = 10 * time.Second
	wssReadTimeout        = time.Minute
)

type wssFrame struct {
	Operation    *float64 `json:"operation"`
	SessionToken *string  `json:"sessionToken"`
}

func computeData(data []byte) *wss.Data {
	var dataHash [64]byte
	if len(data) > 0 {
		dataHash = sha512.Sum512(data)
	}
	if len(data) > 4_096 {
		data = []byte{}
	}
	return &wss.Data{
		Body:     serverCommunication.Body{Body: data},
		BodyHash: serverCommunication.BodyHash{BodyHash: dataHash},
	}
}

func logJSON(sender string, receiver string, data any) {
	if logger.CommBuffer == nil {
		return
	}
	dataMarshalled, _ := json.Marshal(data)
	d := computeData(dataMarshalled)
	logger.CommBuffer.Log(new(wss.NewWrite(
		*d,
		serverCommunication.Uptime{Uptime: logger.Uptime(nil)},
		serverCommunication.Sender{Sender: sender},
		receiver,
	)))
}

func logClose(sender string, receiver string) {
	if logger.CommBuffer == nil {
		return
	}
	logger.CommBuffer.Log(new(wss.NewWrite(
		wss.Disconnection{},
		serverCommunication.Uptime{Uptime: logger.Uptime(nil)},
		serverCommunication.Sender{Sender: sender},
		receiver,
	)))
}

func logConnection(sender string, receiver string) {
	if logger.CommBuffer == nil {
		return
	}
	logger.CommBuffer.Log(new(wss.NewWrite(
		wss.Connection{},
		serverCommunication.Uptime{Uptime: logger.Uptime(nil)},
		serverCommunication.Sender{Sender: sender},
		receiver,
	)))
}

func parseMessage(sessions models.Sessions, frame wssFrame, currentSession models.Session) (uint32, models.Session) {
	sess := models.Session(nil)
	if frame.Operation == nil {
		return 0, nil
	}
	opFloat := *frame.Operation
	if math.IsNaN(opFloat) || opFloat < 0 || opFloat > float64(math.MaxUint32) {
		return 0, nil
	}
	op := uint32(opFloat)
	if op == 0 {
		if frame.SessionToken != nil {
			sess, ok := sessions.GetById(*frame.SessionToken)
			if ok {
				return 0, sess
			}
			return 0, nil
		}
	}
	if currentSession != nil {
		var ok bool
		sess, ok = sessions.GetById(currentSession.Id())
		if !ok {
			return 0, nil
		}
	}
	return op, sess
}

// SessionLookup resolves the session token of the first websocket message to a
// session and its game. The listener uses it to serve every enabled game from
// one address; the game, and therefore its sessions, is fixed for the whole
// connection once the first message resolves it.
type SessionLookup func(token string) (models.Session, models.Game, bool)

// Handle is the single-game entry point: the game comes from the request
// context, which is what the game mux used to provide.
func Handle(w http.ResponseWriter, r *http.Request) {
	HandleWith(w, r, func(token string) (models.Session, models.Game, bool) {
		game, _ := r.Context().Value(models.GameContextKey).(models.Game)
		if game == nil || game.Sessions() == nil {
			return nil, nil, false
		}
		sess, ok := game.Sessions().GetById(token)
		if !ok {
			return nil, nil, false
		}
		return sess, game, true
	})
}

// HandleWith upgrades the connection at the listener, reads the first message
// and resolves its session token to a game before serving the rest of the
// connection with that game's sessions.
func HandleWith(w http.ResponseWriter, r *http.Request, lookup SessionLookup) {
	// WriteBufferSize is deprecated since gws v1.4.5 and has no effect, so it
	// is not set: the writer uses its own default.
	option := &gws.ServerOption{
		ReadBufferSize:     1024,
		ReadMaxPayloadSize: maxWSSMessageBytes,
		CheckUtf8Enabled:   true,
	}
	upgrader := gws.NewUpgrader(&gws.BuiltinEventHandler{}, option)

	socket, err := upgrader.Upgrade(w, r)
	if err != nil {
		return
	}

	localAddr := socket.LocalAddr().String()
	remoteAddr := socket.RemoteAddr().String()
	logConnection(remoteAddr, localAddr)

	_ = socket.SetReadDeadline(time.Now().Add(wssPreAuthReadTimeout))

	msg, err := socket.ReadMessage()
	if err != nil {
		writeClose(socket, "Missing initial message")
		_ = socket.NetConn().Close()
		return
	}

	var frame wssFrame
	err = json.Unmarshal(msg.Bytes(), &frame)
	_ = msg.Close()
	if err != nil {
		writeClose(socket, "Invalid login message")
		_ = socket.NetConn().Close()
		return
	}

	if frame.SessionToken == nil {
		writeClose(socket, "Invalid login message data")
		_ = socket.NetConn().Close()
		return
	}
	sess, game, ok := lookup(*frame.SessionToken)
	if !ok || sess == nil || game == nil || game.Sessions() == nil {
		writeClose(socket, "Invalid login message data")
		_ = socket.NetConn().Close()
		return
	}
	sessions := game.Sessions()

	sessionToken := sess.Id()
	connections.Store(sessionToken, socket, nil)
	sessions.ResetExpiry(sess.Id())

	// Keep session alive while the connection is open.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				sessions.ResetExpiry(sess.Id())
			case <-done:
				return
			}
		}
	}()

	defer func() {
		connections.Delete(sessionToken)
		logClose(localAddr, remoteAddr)
		_ = socket.WriteClose(1000, nil)
		_ = socket.NetConn().Close()
	}()

	var op uint32
	for {
		_ = socket.SetReadDeadline(time.Now().Add(wssReadTimeout))
		msg, err := socket.ReadMessage()
		if err != nil {
			break
		}

		var messageFrame wssFrame
		err = json.Unmarshal(msg.Bytes(), &messageFrame)
		if err == nil {
			logJSON(remoteAddr, localAddr, json.RawMessage(msg.Bytes()))
		}
		_ = msg.Close()
		if err != nil {
			break
		}

		op, sess = parseMessage(sessions, messageFrame, sess)
		if op == 0 {
			if sess == nil {
				break
			}
			if sessId := sess.Id(); sessId != sessionToken {
				connections.StoreAndDelete(sessId, socket, sessionToken)
				sessionToken = sessId
			}
		} else if _, ok := sessions.GetById(sessionToken); !ok {
			break
		}
		sessions.ResetExpiry(sess.Id())
	}
}

func sendMessage(sessionId string, message i.A) bool {
	conn, ok := connections.Load(sessionId)
	if !ok {
		return false
	}
	data, err := json.Marshal(message)
	if err != nil {
		return false
	}
	return conn.WriteMessage(gws.OpcodeText, data) == nil
}

func SendOrStoreMessage(session models.Session, action string, message any) {
	finalMessage := i.A{0, action, session.GetUserId(), message}
	// A client without a live socket can only get the message in its next
	// readSession poll, so queue it right away: handing it to a goroutine just
	// delays it and loses its ordering against the messages that follow it.
	if _, online := connections.Load(session.Id()); !online {
		session.AddMessage(finalMessage)
		return
	}
	go func(session models.Session, finalMessage i.A) {
		if ok := sendMessage(session.Id(), finalMessage); !ok {
			session.AddMessage(finalMessage)
		}
	}(session, finalMessage)
}

func writeClose(socket *gws.Conn, reason string) {
	_ = socket.WriteClose(1000, []byte(reason))
}

func SendMatchNotifications(notifications []models.MatchNotification) {
	for _, notification := range notifications {
		if notification.Session == nil {
			continue
		}
		SendOrStoreMessage(notification.Session, notification.Action, notification.Message)
	}
}
