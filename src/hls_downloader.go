package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/bluenviron/mediacommon/v2/pkg/formats/fmp4"
	"github.com/bluenviron/mediacommon/v2/pkg/formats/mpegts"
)

// videoSample is a demuxed H264 access unit with its TS timestamps (90 kHz).
type videoSample struct {
	au  [][]byte
	pts int64
	dts int64
}

// audioSample is a demuxed AAC frame with its TS timestamp (90 kHz).
type audioSample struct {
	frame []byte
	pts   int64
}

// HLSDownloader fetches an HLS (.m3u8) clip — playlist + MPEG-TS segments — and
// remuxes it into a single fragmented .mp4 (H264 video + AAC audio), pure Go.
type HLSDownloader struct{}

// NewHLSDownloader returns an HLSDownloader.
func NewHLSDownloader() HLSDownloader {
	return HLSDownloader{}
}

// toMP4 downloads the playlist's segments and remuxes them to outPath as .mp4.
func (id HLSDownloader) toMP4(playlistURL, outPath string) error {
	segs, err := id.segments(playlistURL)
	if err != nil {
		return err
	}
	if len(segs) == 0 {
		return fmt.Errorf("hls: playlist has no segments")
	}

	var ts bytes.Buffer
	for _, seg := range segs {
		data, err := id.fetch(seg)
		if err != nil {
			return err
		}
		ts.Write(data)
	}
	return id.remux(ts.Bytes(), outPath)
}

// segments fetches a media (or master) playlist and returns absolute segment
// URLs. A master playlist (variants are .m3u8) recurses into its first variant.
func (id HLSDownloader) segments(playlistURL string) ([]string, error) {
	body, err := id.fetch(playlistURL)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(playlistURL)
	if err != nil {
		return nil, fmt.Errorf("hls: parse playlist url: %w", err)
	}

	var uris []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ref, err := url.Parse(line)
		if err != nil {
			continue
		}
		abs := base.ResolveReference(ref)
		// Relative segments inherit the playlist's auth query (e.g. ?token=).
		if abs.RawQuery == "" && base.RawQuery != "" {
			abs.RawQuery = base.RawQuery
		}
		uris = append(uris, abs.String())
	}

	if len(uris) > 0 && strings.Contains(strings.ToLower(uris[0]), ".m3u8") {
		return id.segments(uris[0]) // master playlist → first variant
	}
	return uris, nil
}

// fetch GETs a URL and returns its body.
func (id HLSDownloader) fetch(rawURL string) ([]byte, error) {
	resp, err := http.Get(rawURL)
	if err != nil {
		return nil, fmt.Errorf("hls: get %s: %w", rawURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hls: get %s: status %s", rawURL, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// remux demuxes the concatenated MPEG-TS and writes a fragmented .mp4 with the
// H264 video track and, when present, the AAC audio track.
func (id HLSDownloader) remux(ts []byte, outPath string) error {
	reader, err := mpegts.NewReader(bytes.NewReader(ts))
	if err != nil {
		return fmt.Errorf("hls: ts reader: %w", err)
	}

	var videoTrack, audioTrack *mpegts.Track
	for _, track := range reader.Tracks() {
		switch track.Codec.(type) {
		case *mpegts.CodecH264:
			videoTrack = track
		case *mpegts.CodecMPEG4Audio:
			audioTrack = track
		}
	}
	if videoTrack == nil {
		return fmt.Errorf("hls: no H264 video track in stream")
	}

	var videos []videoSample
	var audios []audioSample
	var sps, pps []byte

	reader.OnDataH264(videoTrack, func(pts, dts int64, au [][]byte) error {
		for _, nalu := range au {
			if len(nalu) == 0 {
				continue
			}
			switch nalu[0] & 0x1f {
			case 7:
				sps = append([]byte(nil), nalu...)
			case 8:
				pps = append([]byte(nil), nalu...)
			}
		}
		videos = append(videos, videoSample{au: au, pts: pts, dts: dts})
		return nil
	})
	if audioTrack != nil {
		sampleRate := int64(audioTrack.Codec.(*mpegts.CodecMPEG4Audio).Config.SampleRate)
		reader.OnDataMPEG4Audio(audioTrack, func(pts int64, aus [][]byte) error {
			for i, frame := range aus {
				framePTS := pts
				if sampleRate > 0 {
					framePTS += int64(i) * 1024 * H264ClockRate / sampleRate
				}
				audios = append(audios, audioSample{frame: frame, pts: framePTS})
			}
			return nil
		})
	}

	for {
		if err := reader.Read(); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("hls: ts read: %w", err)
		}
	}

	if len(videos) == 0 {
		return fmt.Errorf("hls: no video frames decoded")
	}
	if sps == nil || pps == nil {
		return fmt.Errorf("hls: no SPS/PPS in stream")
	}

	return id.writeMP4(outPath, audioTrack, sps, pps, videos, audios)
}

// writeMP4 builds the fMP4 init and a single multi-track part from the demuxed
// samples, normalizing both tracks to a common zero time for A/V sync.
func (id HLSDownloader) writeMP4(outPath string, audioTrack *mpegts.Track, sps, pps []byte, videos []videoSample, audios []audioSample) error {
	// Both tracks share the MPEG-TS 90 kHz clock (H264ClockRate).

	// Common t0 so the two tracks share a zero (baseMediaDecodeTime).
	t0 := videos[0].dts
	if len(audios) > 0 && audios[0].pts < t0 {
		t0 = audios[0].pts
	}

	videoSamples := make([]*fmp4.Sample, 0, len(videos))
	for i, v := range videos {
		nalus := id.sampleNALs(v.au)
		if len(nalus) == 0 {
			continue
		}
		sample := &fmp4.Sample{}
		if err := sample.FillH264(int32(v.pts-v.dts), nalus); err != nil {
			return fmt.Errorf("hls: fill video sample: %w", err)
		}
		if i+1 < len(videos) {
			sample.Duration = uint32(videos[i+1].dts - v.dts)
		} else {
			sample.Duration = H264ClockRate / 30
		}
		videoSamples = append(videoSamples, sample)
	}

	tracks := []*fmp4.InitTrack{{
		ID:        1,
		TimeScale: H264ClockRate,
		Codec:     &fmp4.CodecH264{SPS: sps, PPS: pps},
	}}
	partTracks := []*fmp4.PartTrack{{
		ID:       1,
		BaseTime: uint64(videos[0].dts - t0),
		Samples:  videoSamples,
	}}

	if audioTrack != nil && len(audios) > 0 {
		audioCodec := audioTrack.Codec.(*mpegts.CodecMPEG4Audio)
		sampleRate := int64(audioCodec.Config.SampleRate)
		audioSamples := make([]*fmp4.Sample, 0, len(audios))
		for i, a := range audios {
			sample := &fmp4.Sample{Payload: a.frame}
			if i+1 < len(audios) {
				sample.Duration = uint32(audios[i+1].pts - a.pts)
			} else if sampleRate > 0 {
				sample.Duration = uint32(1024 * H264ClockRate / sampleRate)
			}
			audioSamples = append(audioSamples, sample)
		}
		tracks = append(tracks, &fmp4.InitTrack{
			ID:        2,
			TimeScale: H264ClockRate,
			Codec:     &fmp4.CodecMPEG4Audio{Config: audioCodec.Config},
		})
		partTracks = append(partTracks, &fmp4.PartTrack{
			ID:       2,
			BaseTime: uint64(audios[0].pts - t0),
			Samples:  audioSamples,
		})
	}

	file, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("hls: create %s: %w", outPath, err)
	}
	defer file.Close()

	init := fmp4.Init{Tracks: tracks}
	if err := init.Marshal(file); err != nil {
		return fmt.Errorf("hls: write init: %w", err)
	}
	part := fmp4.Part{SequenceNumber: 1, Tracks: partTracks}
	if err := part.Marshal(file); err != nil {
		return fmt.Errorf("hls: write fragment: %w", err)
	}
	return nil
}

// sampleNALs drops parameter sets and AUDs; SPS/PPS live in the init avcC.
func (id HLSDownloader) sampleNALs(au [][]byte) [][]byte {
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
