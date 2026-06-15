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

func TestRecorderMP4IsValid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.mp4")
	rec, err := NewStreamRecorder(path, false, false)
	if err != nil {
		t.Fatalf("new recorder: %v", err)
	}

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
	// Only inter frames: nothing should be written (no init segment).
	rec.sample(interAU(1), 0)
	rec.sample(interAU(2), 3000)
	if err := rec.close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() != 0 {
		t.Errorf("expected empty file without a keyframe, got %d bytes", info.Size())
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
