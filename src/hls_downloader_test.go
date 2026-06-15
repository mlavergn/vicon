package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/bluenviron/mediacommon/v2/pkg/codecs/mpeg4audio"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
)

// syntheticTS builds an in-memory MPEG-TS with one H264 and one AAC track.
func syntheticTS(t *testing.T) []byte {
	t.Helper()
	video := &mpegts.Track{Codec: &mpegts.CodecH264{}}
	audio := &mpegts.Track{Codec: &mpegts.CodecMPEG4Audio{
		Config: mpeg4audio.AudioSpecificConfig{Type: 2, SampleRate: 48000, ChannelConfig: 2},
	}}

	var buf bytes.Buffer
	w := mpegts.NewWriter(&buf, []*mpegts.Track{video, audio})
	if err := w.Initialize(); err != nil {
		t.Fatalf("ts writer init: %v", err)
	}

	keyframe := [][]byte{testSPS, testPPS, {0x65, 0x11, 0x22, 0x33}} // IDR
	inter := func(b byte) [][]byte { return [][]byte{{0x41, b, b}} } // non-IDR
	for i, au := range [][][]byte{keyframe, inter(1), inter(2), keyframe} {
		ts := int64(i) * 3000
		if err := w.WriteH264(video, ts, ts, au); err != nil {
			t.Fatalf("write h264: %v", err)
		}
	}
	aac := []byte{0x01, 0x02, 0x03, 0x04}
	for i := 0; i < 4; i++ {
		ts := int64(i) * 1920 // 1024 samples @ 48kHz in 90kHz units
		if err := w.WriteMPEG4Audio(audio, ts, [][]byte{aac}); err != nil {
			t.Fatalf("write aac: %v", err)
		}
	}
	return buf.Bytes()
}

func TestHLSRemuxToMP4(t *testing.T) {
	ts := syntheticTS(t)
	out := filepath.Join(t.TempDir(), "clip.mp4")
	if err := NewHLSDownloader().remux(ts, out); err != nil {
		t.Fatalf("remux: %v", err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, box := range []string{"ftyp", "moov", "moof", "mdat"} {
		if !bytes.Contains(data, []byte(box)) {
			t.Errorf("output missing %q box", box)
		}
	}

	f, err := os.Open(out)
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
	if _, ok := init.Tracks[1].Codec.(*fmp4.CodecMPEG4Audio); !ok {
		t.Errorf("track 1 = %T; want *CodecMPEG4Audio", init.Tracks[1].Codec)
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
	if counts[2] == 0 {
		t.Error("no audio samples")
	}
	t.Logf("video samples=%d audio samples=%d", counts[1], counts[2])
}

func TestHLSSegmentsResolution(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/clip.m3u8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXTINF:2.0,\nseg0.ts\n#EXTINF:2.0,\nseg1.ts\n#EXT-X-ENDLIST\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	segs, err := NewHLSDownloader().segments(srv.URL + "/clip.m3u8?token=abc")
	if err != nil {
		t.Fatalf("segments: %v", err)
	}
	want := []string{srv.URL + "/seg0.ts?token=abc", srv.URL + "/seg1.ts?token=abc"}
	if len(segs) != len(want) {
		t.Fatalf("segs = %v; want %v", segs, want)
	}
	for i := range want {
		if segs[i] != want[i] {
			t.Errorf("seg[%d] = %q; want %q", i, segs[i], want[i])
		}
	}
}
