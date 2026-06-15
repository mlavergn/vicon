package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/pion/interceptor"
	pion "github.com/pion/webrtc/v4"
)

// startLiveCommand is the JSON command sent over the DataChannel to start the
// live stream.
type startLiveCommand struct {
	Action       string `json:"action"`
	RequestID    string `json:"requestID"`
	ConnectionID string `json:"connectionID"`
	TimeStamp    string `json:"timeStamp"`
	Size         string `json:"size"`
	Resolution   string `json:"resolution"`
}

// WebRTCPeer wraps a Pion PeerConnection and DataChannel. It assembles incoming
// H264 RTP into access units and hands each (NAL set, RTP timestamp) to a sample
// callback, keeping the recorder/format concern separate from the transport.
type WebRTCPeer struct {
	pc            *pion.PeerConnection
	dc            *pion.DataChannel
	serialNumber  string
	size          string
	resolution    string
	remoteDescSet chan struct{}
	onSample      func(au [][]byte, ts uint32)
	onAudio       func(payload []byte)
	onFailed      func()
}

// NewWebRTCPeer creates a PeerConnection (H264 + PCMU codecs) and a DataChannel.
// size/resolution are the requested live quality sent in startLive (the camera's
// auto-bitrate may still downgrade them).
func NewWebRTCPeer(iceServers []ICEServer, serialNumber, size, resolution string) (*WebRTCPeer, error) {
	m := &pion.MediaEngine{}

	h264Codec := pion.RTPCodecParameters{
		RTPCodecCapability: pion.RTPCodecCapability{
			MimeType:    pion.MimeTypeH264,
			ClockRate:   90000,
			SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=0;profile-level-id=64001f",
		},
		PayloadType: 121,
	}
	if err := m.RegisterCodec(h264Codec, pion.RTPCodecTypeVideo); err != nil {
		return nil, fmt.Errorf("register H264: %w", err)
	}

	pcmuCodec := pion.RTPCodecParameters{
		RTPCodecCapability: pion.RTPCodecCapability{
			MimeType:  pion.MimeTypePCMU,
			ClockRate: 8000,
			Channels:  1,
		},
		PayloadType: 0,
	}
	if err := m.RegisterCodec(pcmuCodec, pion.RTPCodecTypeAudio); err != nil {
		return nil, fmt.Errorf("register PCMU: %w", err)
	}

	i := &interceptor.Registry{}
	if err := pion.RegisterDefaultInterceptors(m, i); err != nil {
		return nil, fmt.Errorf("register default interceptors: %w", err)
	}

	api := pion.NewAPI(pion.WithMediaEngine(m), pion.WithInterceptorRegistry(i))

	var servers []pion.ICEServer
	for _, s := range iceServers {
		servers = append(servers, pion.ICEServer{
			URLs:       []string{s.URL},
			Username:   s.Username,
			Credential: s.Credential,
		})
	}

	pc, err := api.NewPeerConnection(pion.Configuration{
		ICEServers:   servers,
		BundlePolicy: pion.BundlePolicyMaxBundle,
	})
	if err != nil {
		return nil, fmt.Errorf("create peer connection: %w", err)
	}

	dc, err := pc.CreateDataChannel(serialNumber, nil)
	if err != nil {
		pc.Close()
		return nil, fmt.Errorf("create data channel: %w", err)
	}

	id := &WebRTCPeer{
		pc:            pc,
		dc:            dc,
		serialNumber:  serialNumber,
		size:          size,
		resolution:    resolution,
		remoteDescSet: make(chan struct{}),
	}

	dc.OnOpen(func() {
		log.Printf("[webrtc] data channel opened")
		id.sendStartLive()
	})
	dc.OnMessage(func(msg pion.DataChannelMessage) {
		log.Printf("[webrtc] data channel message: %s", string(msg.Data))
	})
	dc.OnClose(func() {
		log.Printf("[webrtc] data channel closed")
	})
	pc.OnICEConnectionStateChange(func(state pion.ICEConnectionState) {
		log.Printf("[webrtc] ICE connection state: %s", state.String())
	})
	pc.OnConnectionStateChange(func(state pion.PeerConnectionState) {
		log.Printf("[webrtc] peer connection state: %s", state.String())
		if state == pion.PeerConnectionStateFailed && id.onFailed != nil {
			id.onFailed()
		}
	})

	return id, nil
}

// addTransceivers adds audio (sendrecv) and video (recvonly) transceivers.
func (id *WebRTCPeer) addTransceivers() error {
	if _, err := id.pc.AddTransceiverFromKind(pion.RTPCodecTypeAudio, pion.RTPTransceiverInit{
		Direction: pion.RTPTransceiverDirectionSendrecv,
	}); err != nil {
		return fmt.Errorf("add audio transceiver: %w", err)
	}
	if _, err := id.pc.AddTransceiverFromKind(pion.RTPCodecTypeVideo, pion.RTPTransceiverInit{
		Direction: pion.RTPTransceiverDirectionRecvonly,
	}); err != nil {
		return fmt.Errorf("add video transceiver: %w", err)
	}
	return nil
}

// setOnSample registers the access-unit sample callback and the track handler.
// Video tracks are assembled into access units; audio is drained.
func (id *WebRTCPeer) setOnSample(onSample func(au [][]byte, ts uint32)) {
	id.onSample = onSample
	id.pc.OnTrack(func(track *pion.TrackRemote, receiver *pion.RTPReceiver) {
		codec := track.Codec()
		log.Printf("[webrtc] got track: kind=%s codec=%s pt=%d", track.Kind(), codec.MimeType, codec.PayloadType)
		if track.Kind() == pion.RTPCodecTypeVideo {
			go id.readVideoTrack(track)
			return
		}
		go id.readAudioTrack(track)
	})
}

// setOnAudio registers the audio payload callback (raw PCMU per RTP packet).
func (id *WebRTCPeer) setOnAudio(onAudio func(payload []byte)) {
	id.onAudio = onAudio
}

// setOnFailed registers a callback invoked when the peer connection fails, so
// the session can shut down instead of waiting for a PEER_OUT or Ctrl-C.
func (id *WebRTCPeer) setOnFailed(onFailed func()) {
	id.onFailed = onFailed
}

// readAudioTrack reads RTP audio packets and emits each PCMU payload to onAudio
// (the track is still drained when no callback is set).
func (id *WebRTCPeer) readAudioTrack(track *pion.TrackRemote) {
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		if id.onAudio != nil && len(pkt.Payload) > 0 {
			id.onAudio(append([]byte(nil), pkt.Payload...))
		}
	}
}

// readVideoTrack reads RTP packets, depacketizes NAL units, groups them into
// access units by RTP timestamp, and emits each completed unit to onSample.
func (id *WebRTCPeer) readVideoTrack(track *pion.TrackRemote) {
	log.Printf("[webrtc] reading H264 video track")
	depack := NewH264Depacketizer()

	var au [][]byte
	var curTs uint32
	var have bool
	flush := func() {
		if have && len(au) > 0 && id.onSample != nil {
			id.onSample(au, curTs)
		}
		au = nil
	}

	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			flush()
			log.Printf("[webrtc] video track read error: %v", err)
			return
		}
		nalus := depack.depacketize(pkt.SequenceNumber, pkt.Payload)
		if len(nalus) == 0 {
			continue
		}
		if have && pkt.Timestamp != curTs {
			flush()
		}
		curTs = pkt.Timestamp
		have = true
		au = append(au, nalus...)
	}
}

// setOnICECandidate registers the callback for locally discovered candidates,
// filtering loopback addresses.
func (id *WebRTCPeer) setOnICECandidate(send func(sdpMid string, sdpMLineIndex int, candidate string)) {
	id.pc.OnICECandidate(func(c *pion.ICECandidate) {
		if c == nil {
			log.Printf("[webrtc] ICE gathering complete")
			return
		}
		candidateStr := c.ToJSON().Candidate
		if id.isLoopback(candidateStr) {
			log.Printf("[webrtc] filtering loopback ICE candidate")
			return
		}
		sdpMid := ""
		if c.ToJSON().SDPMid != nil {
			sdpMid = *c.ToJSON().SDPMid
		}
		sdpMLineIndex := 0
		if c.ToJSON().SDPMLineIndex != nil {
			sdpMLineIndex = int(*c.ToJSON().SDPMLineIndex)
		}
		log.Printf("[webrtc] local ICE candidate: %s", candidateStr)
		send(sdpMid, sdpMLineIndex, candidateStr)
	})
}

// createOffer creates an SDP offer and sets it as the local description.
func (id *WebRTCPeer) createOffer() (string, error) {
	offer, err := id.pc.CreateOffer(nil)
	if err != nil {
		return "", fmt.Errorf("create offer: %w", err)
	}
	if err := id.pc.SetLocalDescription(offer); err != nil {
		return "", fmt.Errorf("set local description: %w", err)
	}
	log.Printf("[webrtc] local SDP offer set")
	return offer.SDP, nil
}

// setRemoteDescription sets the SDP answer and unblocks remote ICE addition.
func (id *WebRTCPeer) setRemoteDescription(sdp SDPPayload) error {
	answer := pion.SessionDescription{Type: pion.SDPTypeAnswer, SDP: sdp.SDP}
	if err := id.pc.SetRemoteDescription(answer); err != nil {
		return fmt.Errorf("set remote description: %w", err)
	}
	log.Printf("[webrtc] remote SDP answer set")
	close(id.remoteDescSet)
	return nil
}

// addRemoteICECandidate waits for the remote description, then adds a candidate.
func (id *WebRTCPeer) addRemoteICECandidate(candidate ICECandidatePayload) error {
	<-id.remoteDescSet
	sdpMLineIndex := uint16(candidate.SDPMLineIndex)
	init := pion.ICECandidateInit{
		Candidate:     candidate.Candidate,
		SDPMid:        &candidate.SDPMid,
		SDPMLineIndex: &sdpMLineIndex,
	}
	if err := id.pc.AddICECandidate(init); err != nil {
		return fmt.Errorf("add ice candidate: %w", err)
	}
	log.Printf("[webrtc] added remote ICE candidate")
	return nil
}

// close shuts down the DataChannel and PeerConnection.
func (id *WebRTCPeer) close() {
	if id.dc != nil {
		id.dc.Close()
	}
	if id.pc != nil {
		id.pc.Close()
	}
}

// sendStartLive sends the startLive command over the DataChannel.
func (id *WebRTCPeer) sendStartLive() {
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	cmd := startLiveCommand{
		Action:       "startLive",
		RequestID:    ts,
		ConnectionID: "",
		TimeStamp:    ts,
		Size:         id.size,
		Resolution:   id.resolution,
	}
	data, _ := json.Marshal(cmd)
	log.Printf("[webrtc] sending startLive: %s", string(data))
	if err := id.dc.SendText(string(data)); err != nil {
		log.Printf("[webrtc] sendStartLive error: %v", err)
	}
}

// isLoopback reports whether an ICE candidate is a loopback address.
func (id *WebRTCPeer) isLoopback(candidate string) bool {
	return strings.Contains(candidate, "127.0.0.1") || strings.Contains(candidate, "::1 ")
}
