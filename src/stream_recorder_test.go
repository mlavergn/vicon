package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
)

// testSPS is a valid H264 SPS (sourced from mediacommon's own fixtures) so the
// MP4 init segment, which parses the SPS for dimensions, can be written.
var testSPS = []byte{
	0x67, 0x42, 0xc0, 0x28, 0xd9, 0x00, 0x78, 0x02,
	0x27, 0xe5, 0x84, 0x00, 0x00, 0x03, 0x00, 0x04,
	0x00, 0x00, 0x03, 0x00, 0xf0, 0x3c, 0x60, 0xc9,
	0x20,
}

var testPPS = []byte{0x08}

func keyframeAU() [][]byte {
	return [][]byte{testSPS, testPPS, {0x65, 0x11, 0x22, 0x33}} // IDR slice (type 5)
}

func interAU(b byte) [][]byte {
	return [][]byte{{0x41, b, b, b}} // non-IDR slice (type 1)
}

func mulawPacket() []byte {
	return bytes.Repeat([]byte{0x7f}, 160) // 160 µ-law samples = 20ms @ 8kHz
}

func TestRecorderMP4WithAudio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "av.mp4")
	rec, err := NewStreamRecorder(path, false, false)
	if err != nil {
		t.Fatalf("new recorder: %v", err)
	}

	rec.audioSample(mulawPacket()) // before keyframe → dropped (not yet inited)
	rec.sample(keyframeAU(), 0)
	rec.audioSample(mulawPacket()) // recorded
	rec.sample(interAU(1), 3000)
	rec.audioSample(mulawPacket())
	rec.sample(keyframeAU(), 6000)
	if err := rec.close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var init fmp4.Init
	if err := init.Unmarshal(f); err != nil {
		t.Fatalf("init unmarshal: %v", err)
	}
	if len(init.Tracks) != 2 {
		t.Fatalf("tracks = %d; want 2 (video+audio)", len(init.Tracks))
	}
	if _, ok := init.Tracks[0].Codec.(*fmp4.CodecH264); !ok {
		t.Errorf("track 0 = %T; want *CodecH264", init.Tracks[0].Codec)
	}
	lpcm, ok := init.Tracks[1].Codec.(*fmp4.CodecLPCM)
	if !ok {
		t.Fatalf("track 1 = %T; want *CodecLPCM", init.Tracks[1].Codec)
	}
	if lpcm.SampleRate != PCMUSampleRate || lpcm.BitDepth != 16 || lpcm.ChannelCount != 1 {
		t.Errorf("lpcm = %+v; want 8000/16/1", lpcm)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var parts fmp4.Parts
	if err := parts.Unmarshal(data); err != nil {
		t.Fatalf("parts unmarshal: %v", err)
	}
	counts := map[int]int{}
	for _, p := range parts {
		for _, tr := range p.Tracks {
			counts[tr.ID] += len(tr.Samples)
		}
	}
	if counts[1] == 0 {
		t.Error("no video samples")
	}
	if counts[2] != 2 {
		t.Errorf("audio samples = %d; want 2 (1 dropped pre-keyframe)", counts[2])
	}
}

func TestRecorderMP4IsValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.mp4")
	rec, err := NewStreamRecorder(path, false, false)
	if err != nil {
		t.Fatalf("new recorder: %v", err)
	}
	rec.audio = false // this test exercises the video-only muxer path

	// One GOP, then a second keyframe to force a fragment flush.
	rec.sample(keyframeAU(), 0)
	rec.sample(interAU(1), 3000)
	rec.sample(interAU(2), 6000)
	rec.sample(interAU(3), 9000)
	rec.sample(keyframeAU(), 12000)
	if err := rec.close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	for _, box := range []string{"ftyp", "moov", "moof", "mdat"} {
		if !bytes.Contains(data, []byte(box)) {
			t.Errorf("output missing %q box", box)
		}
	}

	// The init segment must parse back to one H264 track carrying our SPS/PPS.
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	var init fmp4.Init
	if err := init.Unmarshal(f); err != nil {
		t.Fatalf("init unmarshal: %v", err)
	}
	if len(init.Tracks) != 1 {
		t.Fatalf("tracks = %d; want 1", len(init.Tracks))
	}
	codec, ok := init.Tracks[0].Codec.(*fmp4.CodecH264)
	if !ok {
		t.Fatalf("codec type = %T; want *CodecH264", init.Tracks[0].Codec)
	}
	if !bytes.Equal(codec.SPS, testSPS) || !bytes.Equal(codec.PPS, testPPS) {
		t.Errorf("SPS/PPS not round-tripped")
	}
	if init.Tracks[0].TimeScale != H264ClockRate {
		t.Errorf("timescale = %d; want %d", init.Tracks[0].TimeScale, H264ClockRate)
	}
}

func TestRecorderMP4WaitsForKeyframe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nokey.mp4")
	rec, err := NewStreamRecorder(path, false, false)
	if err != nil {
		t.Fatalf("new recorder: %v", err)
	}
	// Only inter frames: nothing is written (no init segment), so the empty
	// file is removed on close and wrote() is false.
	rec.sample(interAU(1), 0)
	rec.sample(interAU(2), 3000)
	if err := rec.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if rec.wrote() {
		t.Error("expected wrote()=false without a keyframe")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expected the empty file to be removed; stat err = %v", err)
	}
}

func TestRecorderRaw(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.h264")
	rec, err := NewStreamRecorder(path, true, false)
	if err != nil {
		t.Fatalf("new recorder: %v", err)
	}
	rec.sample([][]byte{{0x65, 0xaa}}, 0)
	rec.sample([][]byte{{0x41, 0xbb}}, 3000)
	if err := rec.close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := []byte{
		0x00, 0x00, 0x00, 0x01, 0x65, 0xaa,
		0x00, 0x00, 0x00, 0x01, 0x41, 0xbb,
	}
	if !bytes.Equal(data, want) {
		t.Errorf("raw output = % x; want % x", data, want)
	}
}

func TestRecorderRefusesOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exists.mp4")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := NewStreamRecorder(path, false, false); err == nil {
		t.Error("expected refusal to overwrite without --force")
	}
	if _, err := NewStreamRecorder(path, false, true); err != nil {
		t.Errorf("force should overwrite: %v", err)
	}
}
