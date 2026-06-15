package main

import (
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/g711"
	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
)

// H264ClockRate is the RTP/MP4 timescale for H264 (90 kHz).
const H264ClockRate = 90000

// DefaultLastDuration is the fallback duration (~30fps) for the final access
// unit at close, whose real duration is unknown (no following timestamp).
const DefaultLastDuration = H264ClockRate / 30

// PCMUSampleRate is the G.711 µ-law clock (8 kHz, mono) — the live audio track.
const PCMUSampleRate = 8000

// AudioFragmentSamples flushes an audio fragment every N packets (~1s at 20ms).
const AudioFragmentSamples = 50

// StreamRecorder writes incoming H264 access units to disk, either as a
// fragmented .mp4 (default, via mediacommon) or as raw Annex-B .h264 (--raw).
//
// MP4 timing: each access unit's duration is the delta to the next unit's RTP
// timestamp, so one unit is always held pending until its successor arrives.
// Fragments are flushed at each keyframe (GOP-aligned).
type StreamRecorder struct {
	file *os.File
	path string
	raw  bool

	mu      sync.Mutex
	closed  bool
	started bool // true once real content (init segment / raw NALs) is written

	// MP4 muxing state (unused in raw mode).
	inited     bool
	sps        []byte
	pps        []byte
	seq        uint32
	decodeTime uint64
	fragBase   uint64
	frag       []*fmp4.Sample

	havePending  bool
	pendingAU    [][]byte
	pendingTs    uint32
	pendingKey   bool
	lastDuration uint32

	// Audio muxing state (LPCM track 2; mp4 + audio only). Shares id.seq.
	audio           bool
	audioFrag       []*fmp4.Sample
	audioDecodeTime uint64
}

// NewStreamRecorder opens the output file, refusing to overwrite unless force.
func NewStreamRecorder(path string, raw, force bool) (*StreamRecorder, error) {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return nil, fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create %s: %w", path, err)
	}
	return &StreamRecorder{file: file, path: path, raw: raw, audio: !raw}, nil
}

// sample is the WebRTCPeer sample callback: it records one access unit captured
// at RTP timestamp ts.
func (id *StreamRecorder) sample(au [][]byte, ts uint32) {
	id.mu.Lock()
	defer id.mu.Unlock()
	if id.closed {
		return
	}
	if id.raw {
		id.writeRaw(au)
		return
	}
	if err := id.writeMP4(au, ts); err != nil {
		log.Printf("[recorder] %v", err)
	}
}

// close finalizes the file: in MP4 mode it flushes the pending unit and the last
// fragment so the container is valid, then closes the file.
func (id *StreamRecorder) close() error {
	id.mu.Lock()
	defer id.mu.Unlock()
	if id.closed {
		return nil
	}
	id.closed = true

	if !id.raw && id.inited && id.havePending {
		dur := id.lastDuration
		if dur == 0 {
			dur = DefaultLastDuration
		}
		if err := id.appendSample(id.pendingAU, dur, id.pendingKey); err != nil {
			log.Printf("[recorder] final sample: %v", err)
		}
		id.havePending = false
	}
	if !id.raw {
		if err := id.flushFragment(); err != nil {
			log.Printf("[recorder] final fragment: %v", err)
		}
		if err := id.flushAudioFragment(); err != nil {
			log.Printf("[recorder] final audio fragment: %v", err)
		}
	}
	err := id.file.Close()
	if !id.started {
		// Nothing was recorded (e.g. the stream never connected): don't leave a
		// misleading zero-length file behind.
		os.Remove(id.path)
	}
	return err
}

// wrote reports whether any media was actually recorded (vs. an empty session).
func (id *StreamRecorder) wrote() bool {
	id.mu.Lock()
	defer id.mu.Unlock()
	return id.started
}

// writeRaw appends each NAL unit in Annex-B framing.
func (id *StreamRecorder) writeRaw(au [][]byte) {
	startCode := []byte{0x00, 0x00, 0x00, 0x01}
	for _, nalu := range au {
		if len(nalu) == 0 {
			continue
		}
		id.started = true
		if _, err := id.file.Write(startCode); err != nil {
			log.Printf("[recorder] write: %v", err)
			return
		}
		if _, err := id.file.Write(nalu); err != nil {
			log.Printf("[recorder] write: %v", err)
			return
		}
	}
}

// writeMP4 ingests one access unit, capturing parameter sets, writing the init
// segment once available, and buffering samples with computed durations.
func (id *StreamRecorder) writeMP4(au [][]byte, ts uint32) error {
	for _, nalu := range au {
		if len(nalu) == 0 {
			continue
		}
		switch nalu[0] & 0x1f {
		case 7: // SPS
			id.sps = append([]byte(nil), nalu...)
		case 8: // PPS
			id.pps = append([]byte(nil), nalu...)
		}
	}

	sample := id.sampleNALs(au)
	if len(sample) == 0 {
		return nil // parameter-set-only unit; nothing to record yet
	}
	isKey := h264.IsRandomAccess(au)

	if !id.inited {
		if id.sps == nil || id.pps == nil || !isKey {
			return nil // wait for a keyframe with parameter sets to start
		}
		if err := id.writeInit(); err != nil {
			return err
		}
		id.inited = true
	}

	// The pending unit's duration is the delta to this unit's timestamp.
	if id.havePending {
		dur := ts - id.pendingTs // uint32 subtraction handles RTP wrap
		id.lastDuration = dur
		if err := id.appendSample(id.pendingAU, dur, id.pendingKey); err != nil {
			return err
		}
	}
	id.pendingAU = sample
	id.pendingTs = ts
	id.pendingKey = isKey
	id.havePending = true
	return nil
}

// writeInit writes the fMP4 initialization segment (ftyp + moov), declaring the
// H264 video track and, when audio is enabled, the LPCM audio track.
func (id *StreamRecorder) writeInit() error {
	tracks := []*fmp4.InitTrack{{
		ID:        1,
		TimeScale: H264ClockRate,
		Codec:     &fmp4.CodecH264{SPS: id.sps, PPS: id.pps},
	}}
	if id.audio {
		// PCMU decodes to big-endian 16-bit PCM (LittleEndian defaults false).
		tracks = append(tracks, &fmp4.InitTrack{
			ID:        2,
			TimeScale: PCMUSampleRate,
			Codec:     &fmp4.CodecLPCM{BitDepth: 16, SampleRate: PCMUSampleRate, ChannelCount: 1},
		})
	}
	if err := (fmp4.Init{Tracks: tracks}).Marshal(id.file); err != nil {
		return fmt.Errorf("write init segment: %w", err)
	}
	id.started = true
	return nil
}

// audioSample records one PCMU packet as an LPCM sample. Audio is dropped until
// the first video keyframe (init written) so both tracks start aligned.
func (id *StreamRecorder) audioSample(payload []byte) {
	id.mu.Lock()
	defer id.mu.Unlock()
	if id.closed || !id.audio || !id.inited {
		return
	}
	id.audioFrag = append(id.audioFrag, &fmp4.Sample{
		Payload:  g711.DecodeMulaw(payload),
		Duration: uint32(len(payload)),
	})
	if len(id.audioFrag) >= AudioFragmentSamples {
		if err := id.flushAudioFragment(); err != nil {
			log.Printf("[recorder] %v", err)
		}
	}
}

// flushAudioFragment writes the buffered audio samples as one fMP4 part (track 2),
// sharing the global fragment sequence counter with the video track.
func (id *StreamRecorder) flushAudioFragment() error {
	if len(id.audioFrag) == 0 {
		return nil
	}
	id.seq++
	part := fmp4.Part{
		SequenceNumber: id.seq,
		Tracks: []*fmp4.PartTrack{{
			ID:       2,
			BaseTime: id.audioDecodeTime,
			Samples:  id.audioFrag,
		}},
	}
	if err := part.Marshal(id.file); err != nil {
		return fmt.Errorf("write audio fragment: %w", err)
	}
	for _, sample := range id.audioFrag {
		id.audioDecodeTime += uint64(sample.Duration)
	}
	id.audioFrag = nil
	return nil
}

// appendSample adds one sample to the current fragment, flushing the fragment at
// a GOP boundary (a keyframe after existing samples).
func (id *StreamRecorder) appendSample(au [][]byte, dur uint32, isKey bool) error {
	sample := &fmp4.Sample{}
	if err := sample.FillH264(0, au); err != nil {
		return fmt.Errorf("fill sample: %w", err)
	}
	sample.Duration = dur

	if isKey && len(id.frag) > 0 {
		if err := id.flushFragment(); err != nil {
			return err
		}
	}
	if len(id.frag) == 0 {
		id.fragBase = id.decodeTime
	}
	id.frag = append(id.frag, sample)
	id.decodeTime += uint64(dur)
	return nil
}

// flushFragment writes the buffered samples as one fMP4 part (moof + mdat).
func (id *StreamRecorder) flushFragment() error {
	if len(id.frag) == 0 {
		return nil
	}
	id.seq++
	part := fmp4.Part{
		SequenceNumber: id.seq,
		Tracks: []*fmp4.PartTrack{{
			ID:       1,
			BaseTime: id.fragBase,
			Samples:  id.frag,
		}},
	}
	if err := part.Marshal(id.file); err != nil {
		return fmt.Errorf("write fragment: %w", err)
	}
	id.frag = nil
	return nil
}

// sampleNALs drops parameter sets and access-unit delimiters from a unit; SPS
// and PPS live in the init segment's avcC, not in samples.
func (id *StreamRecorder) sampleNALs(au [][]byte) [][]byte {
	out := make([][]byte, 0, len(au))
	for _, nalu := range au {
		if len(nalu) == 0 {
			continue
		}
		switch nalu[0] & 0x1f {
		case 7, 8, 9: // SPS, PPS, AUD
			continue
		}
		out = append(out, nalu)
	}
	return out
}
