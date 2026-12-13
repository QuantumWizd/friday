package webrtc

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	pionwebrtc "github.com/pion/webrtc/v3"
	"go.uber.org/zap"
)

// signalingMsg is the JSON envelope exchanged over the signaling WebSocket.
type signalingMsg struct {
	Type      string                      `json:"type"`                // offer|answer|ice|transcript|answer_text|answer_done
	// NOTE: "answer" is already the WebRTC SDP negotiation message — the
	// spoken reply's text uses "answer_text" specifically to avoid colliding
	// with pc.setRemoteDescription({type:'answer', ...}) on the frontend.
	SDP       string                      `json:"sdp,omitempty"`
	Candidate *pionwebrtc.ICECandidateInit `json:"candidate,omitempty"`
	Text      string                      `json:"text,omitempty"` // used for transcript message
}

// SignalingHandler upgrades HTTP to WebSocket and runs the SDP+ICE exchange per client.
type SignalingHandler struct {
	factory  *PeerFactory
	upgrader websocket.Upgrader
	logger   *zap.Logger
}

func NewSignalingHandler(factory *PeerFactory, logger *zap.Logger) *SignalingHandler {
	return &SignalingHandler{
		factory: factory,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
			// Allow all origins — this runs on localhost only
			CheckOrigin: func(r *http.Request) bool { return true },
		},
		logger: logger,
	}
}

// Handle is the HTTP handler for GET /ws/voice.
// Optional query param: ?session=<uuid>  (new UUID created if absent or invalid)
func (h *SignalingHandler) Handle(w http.ResponseWriter, r *http.Request) {
	sessionID := uuid.New()
	if sid := r.URL.Query().Get("session"); sid != "" {
		if parsed, err := uuid.Parse(sid); err == nil {
			sessionID = parsed
		}
	}

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.logger.Warn("websocket upgrade failed", zap.Error(err))
		return
	}

	h.logger.Info("webrtc: signaling connected", zap.String("session", sessionID.String()))
	go h.runSignaling(conn, sessionID)
}

func (h *SignalingHandler) runSignaling(conn *websocket.Conn, sessionID uuid.UUID) {
	defer conn.Close()

	// First message must be the SDP offer from the browser.
	var offerMsg signalingMsg
	if err := conn.ReadJSON(&offerMsg); err != nil {
		h.logger.Warn("webrtc: failed to read offer", zap.Error(err))
		return
	}
	if offerMsg.Type != "offer" || offerMsg.SDP == "" {
		h.logger.Warn("webrtc: expected offer, got", zap.String("type", offerMsg.Type))
		return
	}

	// Create peer connection with the signaling WebSocket so it can send back
	// transcript and answer_done messages.
	peer, err := h.factory.New(sessionID, conn)
	if err != nil {
		h.logger.Error("webrtc: failed to create peer", zap.Error(err))
		return
	}
	defer peer.Close()

	// Set remote description (the browser's offer).
	offer := pionwebrtc.SessionDescription{
		Type: pionwebrtc.SDPTypeOffer,
		SDP:  offerMsg.SDP,
	}
	if err := peer.pc.SetRemoteDescription(offer); err != nil {
		h.logger.Error("webrtc: SetRemoteDescription failed", zap.Error(err))
		return
	}

	// Create and set local description (our answer).
	answer, err := peer.pc.CreateAnswer(nil)
	if err != nil {
		h.logger.Error("webrtc: CreateAnswer failed", zap.Error(err))
		return
	}
	if err := peer.pc.SetLocalDescription(answer); err != nil {
		h.logger.Error("webrtc: SetLocalDescription failed", zap.Error(err))
		return
	}

	// Send answer to browser.
	peer.sendSig(signalingMsg{Type: "answer", SDP: answer.SDP})

	// Register outbound ICE candidate trickle.
	peer.pc.OnICECandidate(func(c *pionwebrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		peer.sendSig(signalingMsg{Type: "ice", Candidate: &init})
	})

	// Read inbound ICE candidates from browser.
	for {
		var msg signalingMsg
		if err := conn.ReadJSON(&msg); err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseNormalClosure) {
				h.logger.Warn("webrtc: signaling ws closed unexpectedly", zap.Error(err))
			}
			return
		}
		if msg.Type == "ice" && msg.Candidate != nil {
			if err := peer.pc.AddICECandidate(*msg.Candidate); err != nil {
				h.logger.Warn("webrtc: AddICECandidate failed", zap.Error(err))
			}
		}
	}
}

// marshalSig serialises a signalingMsg to JSON bytes (used in peer.go sendSig).
func marshalSig(msg signalingMsg) ([]byte, error) {
	return json.Marshal(msg)
}
