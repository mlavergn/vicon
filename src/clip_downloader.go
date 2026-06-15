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
// derived default name). It refuses to overwrite an existing file unless force.
// Returns the path written.
func (id ClipDownloader) download(traceID, output string, force bool) (string, error) {
	event, err := id.client.event(traceID)
	if err != nil {
		return "", err
	}
	if event.VideoURL == "" {
		return "", fmt.Errorf("event %s has no video clip", traceID)
	}

	path := output
	if path == "" {
		path = traceID + id.extension(event.VideoURL)
	}
	if !force {
		if _, err := os.Stat(path); err == nil {
			return "", fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}

	resp, err := http.Get(event.VideoURL)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: unexpected status %s", resp.Status)
	}

	file, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", path, err)
	}
	defer file.Close()
	if _, err := io.Copy(file, resp.Body); err != nil {
		return "", fmt.Errorf("write %s: %w", path, err)
	}
	return path, nil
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
