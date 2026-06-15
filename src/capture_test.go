package main

import (
	"os"
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
)

// TestVerifyCapture validates a real recorded .mp4 when VICON_MP4 is set.
func TestVerifyCapture(t *testing.T) {
	path := os.Getenv("VICON_MP4")
	if path == "" {
		t.Skip("set VICON_MP4=<file> to verify a real capture")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var init fmp4.Init
	if err := init.Unmarshal(f); err != nil {
		t.Fatalf("init segment: %v", err)
	}
	codec, ok := init.Tracks[0].Codec.(*fmp4.CodecH264)
	if !ok {
		t.Fatalf("track 0 codec = %T; want *CodecH264", init.Tracks[0].Codec)
	}
	var sps h264.SPS
	if err := sps.Unmarshal(codec.SPS); err != nil {
		t.Fatalf("parse SPS: %v", err)
	}
	ts := init.Tracks[0].TimeScale
	t.Logf("track: H264 %dx%d  timescale=%d  declared-fps=%.1f", sps.Width(), sps.Height(), ts, sps.FPS())

	var parts fmp4.Parts
	if err := parts.Unmarshal(data); err != nil {
		t.Fatalf("parse fragments: %v", err)
	}
	samples, keyframes := 0, 0
	var dur uint64
	for _, p := range parts {
		for _, tr := range p.Tracks {
			for _, s := range tr.Samples {
				samples++
				dur += uint64(s.Duration)
				if !s.IsNonSyncSample {
					keyframes++
				}
			}
		}
	}
	seconds := float64(dur) / float64(ts)
	t.Logf("fragments=%d samples=%d keyframes=%d duration=%.2fs avg-fps=%.1f",
		len(parts), samples, keyframes, seconds, float64(samples)/seconds)
	if samples == 0 {
		t.Fatal("no video samples in file")
	}
}
