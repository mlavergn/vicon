package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/h264"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
)

// TestVerifyCapture validates a real recorded .mp4 when VICON_MP4 is set,
// reporting every track (video + audio) and its sample count/duration.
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

	var parts fmp4.Parts
	if err := parts.Unmarshal(data); err != nil {
		t.Fatalf("parse fragments: %v", err)
	}
	samples := map[int]int{}
	durations := map[int]uint64{}
	for _, p := range parts {
		for _, tr := range p.Tracks {
			for _, s := range tr.Samples {
				samples[tr.ID]++
				durations[tr.ID] += uint64(s.Duration)
			}
		}
	}

	var haveVideo, haveAudio bool
	for _, track := range init.Tracks {
		desc := describeCodec(track.Codec)
		switch c := track.Codec.(type) {
		case *fmp4.CodecH264:
			haveVideo = true
			var sps h264.SPS
			if err := sps.Unmarshal(c.SPS); err == nil {
				desc = fmt.Sprintf("H264 %dx%d", sps.Width(), sps.Height())
			}
		case *fmp4.CodecLPCM:
			haveAudio = true
		case *fmp4.CodecMPEG4Audio:
			haveAudio = true
		}
		seconds := float64(durations[track.ID]) / float64(track.TimeScale)
		t.Logf("track %d: %-16s timescale=%-6d samples=%-5d duration=%.2fs",
			track.ID, desc, track.TimeScale, samples[track.ID], seconds)
	}

	if !haveVideo {
		t.Error("no video track")
	}
	if !haveAudio {
		t.Error("no audio track")
	}
}

func describeCodec(c fmp4.Codec) string {
	switch c.(type) {
	case *fmp4.CodecH264:
		return "H264"
	case *fmp4.CodecLPCM:
		return "LPCM (G.711)"
	case *fmp4.CodecMPEG4Audio:
		return "AAC"
	default:
		return fmt.Sprintf("%T", c)
	}
}
