package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// SDPPayload is the JSON structure for SDP offer/answer messages.
type SDPPayload struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// ICECandidatePayload is the JSON structure for ICE candidate messages.
type ICECandidatePayload struct {
	SDPMid        string `json:"sdpMid"`
	SDPMLineIndex int    `json:"sdpMLineIndex"`
	Candidate     string `json:"candidate"`
}

// message is the generic WebSocket signaling envelope.
type message struct {
	Method            string `json:"method"`
	Code              *int   `json:"code,omitempty"`
	Message           string `json:"message,omitempty"`
	ClientType        string `json:"clientType,omitempty"`
	ClientID          string `json:"clientId,omitempty"`
	Status            string `json:"status,omitempty"`
	AccessToken       string `json:"accessToken,omitempty"`
	ID                string `json:"id,omitempty"`
	Role              string `json:"role,omitempty"`
	Name              string `json:"name,omitempty"`
	Group             string `json:"group,omitempty"`
	TraceID           string `json:"traceId,omitempty"`
	RecipientClientID string `json:"recipientClientId,omitempty"`
	SenderClientID    string `json:"senderClientId,omitempty"`
	SessionID         string `json:"sessionId,omitempty"`
	MessageType       string `json:"messageType,omitempty"`
	MessagePayload    string `json:"messagePayload,omitempty"`
	Mode              string `json:"mode,omitempty"`
	ViewerType        string `json:"viewerType,omitempty"`
	Resolution        string `json:"resolution,omitempty"`
	Version           string `json:"version,omitempty"`
	Timestamp         int64  `json:"timestamp,omitempty"`
	Reason            int    `json:"reason,omitempty"`
}

// SignalClient manages the WebSocket signaling connection and dispatches events
// to a StreamViewer.
type SignalClient struct {
	conn      *websocket.Conn
	ticket    Ticket
	serial    string
	sessionID string
	handler   *StreamViewer

	mu     sync.Mutex
	closed chan struct{}
}

// NewSignalClient returns a signaling client for the given ticket and camera.
func NewSignalClient(ticket Ticket, serialNumber string, handler *StreamViewer) *SignalClient {
	return &SignalClient{
		ticket:    ticket,
		serial:    serialNumber,
		sessionID: fmt.Sprintf("Android-%s-%d", ticket.ID, time.Now().UnixMilli()),
		handler:   handler,
		closed:    make(chan struct{}),
	}
}

// connect dials the signaling WebSocket and starts the read and ping loops.
func (id *SignalClient) connect() error {
	u, err := url.Parse(id.ticket.SignalServer)
	if err != nil {
		return fmt.Errorf("parse signal server: %w", err)
	}
	u.Path = id.ticket.WebsocketPath
	log.Printf("[signal] connecting to %s", u.String())

	conn, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	if err != nil {
		return fmt.Errorf("websocket dial: %w", err)
	}
	id.conn = conn

	id.sendAuth()
	go id.readLoop()
	go id.pingLoop()
	return nil
}

// close shuts down the WebSocket connection.
func (id *SignalClient) close() {
	select {
	case <-id.closed:
		return
	default:
		close(id.closed)
	}
	if id.conn != nil {
		id.conn.Close()
	}
}

// sendJoinLive sends the JOIN_LIVE message.
func (id *SignalClient) sendJoinLive() {
	id.sendJSON(message{
		Method:            "JOIN_LIVE",
		Role:              "viewer",
		Name:              id.ticket.ID,
		Group:             id.ticket.GroupID,
		TraceID:           id.ticket.TraceID,
		RecipientClientID: id.serial,
	})
}

// sendSDPOffer sends the SDP offer via a TRANSMIT message.
func (id *SignalClient) sendSDPOffer(sdp string) {
	payload, _ := json.Marshal(SDPPayload{Type: "offer", SDP: sdp})
	id.sendJSON(message{
		Method:            "TRANSMIT",
		MessageType:       "SDP_OFFER",
		MessagePayload:    base64.StdEncoding.EncodeToString(payload),
		Mode:              "vicoo",
		RecipientClientID: id.serial,
		SenderClientID:    id.ticket.ID,
		SessionID:         id.sessionID,
		ViewerType:        "a4x_sdk",
		Resolution:        "1280x720",
		Version:           "0.0.1",
	})
}

// sendICECandidate sends a local ICE candidate via a TRANSMIT message.
func (id *SignalClient) sendICECandidate(sdpMid string, sdpMLineIndex int, candidate string) {
	payload, _ := json.Marshal(ICECandidatePayload{
		SDPMid:        sdpMid,
		SDPMLineIndex: sdpMLineIndex,
		Candidate:     candidate,
	})
	id.sendJSON(message{
		Method:            "TRANSMIT",
		MessageType:       "ICE_CANDIDATE",
		MessagePayload:    base64.StdEncoding.EncodeToString(payload),
		RecipientClientID: id.serial,
		SenderClientID:    id.ticket.ID,
		SessionID:         id.sessionID,
		Version:           "0.0.1",
	})
}

// sendAuth sends the initial AUTH message.
func (id *SignalClient) sendAuth() {
	id.sendJSON(message{
		Method:      "AUTH",
		ClientType:  "app",
		Status:      "normal",
		AccessToken: id.ticket.AccessToken,
		ID:          id.ticket.ID,
	})
}

// sendJSON marshals and writes a message under the write lock.
func (id *SignalClient) sendJSON(msg interface{}) {
	id.mu.Lock()
	defer id.mu.Unlock()
	data, err := json.Marshal(msg)
	if err != nil {
		log.Printf("[signal] marshal error: %v", err)
		return
	}
	log.Printf("[signal] >>> %s", string(data))
	if err := id.conn.WriteMessage(websocket.TextMessage, data); err != nil {
		log.Printf("[signal] write error: %v", err)
	}
}

// readLoop reads and dispatches signaling messages until the connection closes.
func (id *SignalClient) readLoop() {
	defer id.close()
	for {
		select {
		case <-id.closed:
			return
		default:
		}
		_, data, err := id.conn.ReadMessage()
		if err != nil {
			select {
			case <-id.closed:
				return
			default:
				log.Printf("[signal] read error: %v", err)
				return
			}
		}
		log.Printf("[signal] <<< %s", string(data))
		var msg message
		if err := json.Unmarshal(data, &msg); err != nil {
			log.Printf("[signal] unmarshal error: %v", err)
			continue
		}
		id.dispatch(msg)
	}
}

// dispatch routes a parsed signaling message to the handler.
func (id *SignalClient) dispatch(msg message) {
	switch msg.Method {
	case "AUTH_RESPONSE":
		if msg.Code != nil && *msg.Code == 0 {
			log.Printf("[signal] auth successful")
			id.handler.onAuthSuccess()
		} else {
			code := -1
			if msg.Code != nil {
				code = *msg.Code
			}
			log.Printf("[signal] auth failed: code=%d msg=%s", code, msg.Message)
		}
	case "JOIN_LIVE_RESPONSE":
		log.Printf("[signal] join_live response: code=%v msg=%s", msg.Code, msg.Message)
	case "PEER_IN":
		log.Printf("[signal] peer in: clientId=%s", msg.ClientID)
		id.handler.onPeerIn()
	case "PEER_OUT":
		log.Printf("[signal] peer out: clientId=%s", msg.ClientID)
		id.handler.onPeerOut()
	case "TRANSMIT":
		id.dispatchTransmit(msg)
	case "TRANSMIT_RESPONSE", "RESPONSE":
		// no-op
	default:
		log.Printf("[signal] unhandled method: %s", msg.Method)
	}
}

// dispatchTransmit handles the SDP answer and remote ICE candidate payloads.
func (id *SignalClient) dispatchTransmit(msg message) {
	switch msg.MessageType {
	case "SDP_ANSWER":
		decoded, err := base64.StdEncoding.DecodeString(msg.MessagePayload)
		if err != nil {
			log.Printf("[signal] decode SDP_ANSWER: %v", err)
			return
		}
		var sdp SDPPayload
		if err := json.Unmarshal(decoded, &sdp); err != nil {
			log.Printf("[signal] unmarshal SDP_ANSWER: %v", err)
			return
		}
		log.Printf("[signal] received SDP answer")
		id.handler.onSDPAnswer(sdp)
	case "ICE_CANDIDATE":
		decoded, err := base64.StdEncoding.DecodeString(msg.MessagePayload)
		if err != nil {
			log.Printf("[signal] decode ICE_CANDIDATE: %v", err)
			return
		}
		var candidate ICECandidatePayload
		if err := json.Unmarshal(decoded, &candidate); err != nil {
			log.Printf("[signal] unmarshal ICE_CANDIDATE: %v", err)
			return
		}
		log.Printf("[signal] received remote ICE candidate")
		id.handler.onRemoteICECandidate(candidate)
	}
}

// pingLoop sends WebSocket keep-alive pings at the ticket's interval.
func (id *SignalClient) pingLoop() {
	interval := id.ticket.SignalPingInterval
	if interval <= 0 {
		interval = 30
	}
	ticker := time.NewTicker(time.Duration(interval) * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-id.closed:
			return
		case <-ticker.C:
			id.mu.Lock()
			err := id.conn.WriteControl(websocket.PingMessage, []byte{}, time.Now().Add(5*time.Second))
			id.mu.Unlock()
			if err != nil {
				select {
				case <-id.closed:
					return
				default:
					log.Printf("[signal] ping error: %v", err)
					return
				}
			}
		}
	}
}
