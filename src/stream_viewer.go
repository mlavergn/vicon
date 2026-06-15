package main

import (
	"context"
	"log"
)

// StreamViewer coordinates the signaling and WebRTC flows for a live session:
// it drives the AUTH → JOIN_LIVE → offer → answer → ICE handshake and shuts the
// session down when the camera drops (onPeerOut).
type StreamViewer struct {
	peer   *WebRTCPeer
	signal *SignalClient
	cancel context.CancelFunc
}

// NewStreamViewer returns a coordinator for the given peer; call setSignaler to
// inject the signaler before connecting (resolving the mutual dependency).
func NewStreamViewer(peer *WebRTCPeer, cancel context.CancelFunc) *StreamViewer {
	return &StreamViewer{peer: peer, cancel: cancel}
}

// setSignaler injects the signaler after construction.
func (id *StreamViewer) setSignaler(signal *SignalClient) {
	id.signal = signal
}

// onAuthSuccess joins the live session once authenticated.
func (id *StreamViewer) onAuthSuccess() {
	log.Printf("[viewer] authenticated, joining live")
	id.signal.sendJoinLive()
}

// onPeerIn creates and sends an SDP offer when the camera comes online.
func (id *StreamViewer) onPeerIn() {
	log.Printf("[viewer] camera peer in, creating offer")
	sdp, err := id.peer.createOffer()
	if err != nil {
		log.Printf("[viewer] create offer: %v", err)
		id.cancel()
		return
	}
	id.signal.sendSDPOffer(sdp)
}

// onPeerOut shuts the session down when the camera drops.
func (id *StreamViewer) onPeerOut() {
	log.Printf("[viewer] camera peer out, shutting down")
	id.cancel()
}

// onSDPAnswer applies the camera's SDP answer.
func (id *StreamViewer) onSDPAnswer(sdp SDPPayload) {
	if err := id.peer.setRemoteDescription(sdp); err != nil {
		log.Printf("[viewer] set remote description: %v", err)
	}
}

// onRemoteICECandidate adds a remote ICE candidate (off the read loop, since it
// blocks until the remote description is set).
func (id *StreamViewer) onRemoteICECandidate(candidate ICECandidatePayload) {
	go func() {
		if err := id.peer.addRemoteICECandidate(candidate); err != nil {
			log.Printf("[viewer] add remote ICE candidate: %v", err)
		}
	}()
}
