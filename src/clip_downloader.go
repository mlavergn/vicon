package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// ClipDownloader resolves an event's recorded clip URL and saves it to disk.
type ClipDownloader struct {
	client VicoClient
}

// NewClipDownloader returns a ClipDownloader backed by the given VicoClient.
func NewClipDownloader(client VicoClient) ClipDownloader {
	return ClipDownloader{client: client}
}

// download fetches the clip for an event trace ID and writes it to output (or a
// derived default name). HLS (.m3u8) clips are remuxed to a single .mp4; other
// URLs are saved directly. It refuses to overwrite unless force. Returns the
// path written.
func (id ClipDownloader) download(traceID, output string, force bool) (string, error) {
	event, err := id.client.event(traceID)
	if err != nil {
		return "", err
	}
	if event.VideoURL == "" {
		return "", fmt.Errorf("event %s has no video clip", traceID)
	}

	hls := id.extension(event.VideoURL) == ".m3u8"
	path := output
	if path == "" {
		if hls {
			path = traceID + ".mp4"
		} else {
			path = traceID + id.extension(event.VideoURL)
		}
	}
	if !force {
		if _, err := os.Stat(path); err == nil {
			return "", fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}

	if hls {
		if err := NewHLSDownloader().toMP4(event.VideoURL, path); err != nil {
			return "", err
		}
		return path, nil
	}
	return path, id.saveDirect(event.VideoURL, path)
}

// saveDirect streams a non-HLS clip URL straight to a file.
func (id ClipDownloader) saveDirect(rawURL, path string) error {
	resp, err := http.Get(rawURL)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: unexpected status %s", resp.Status)
	}

	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer file.Close()
	if _, err := io.Copy(file, resp.Body); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// extension returns the file extension implied by a clip URL, defaulting to
// ".mp4" when the URL path has none.
func (id ClipDownloader) extension(rawURL string) string {
	if u, err := url.Parse(rawURL); err == nil {
		if ext := filepath.Ext(u.Path); ext != "" {
			return ext
		}
	}
	return ".mp4"
}
