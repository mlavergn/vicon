package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// tokenRecord is the on-disk shape of the token cache file.
type tokenRecord struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TokenCache persists a single auth token under ~/.vicon/auth.json with an
// expiry, so a valid token can be reused instead of logging in on every run.
type TokenCache struct {
	dir  string
	file string
}

// NewTokenCache returns a TokenCache pointed at ~/.vicon/auth.json. If the
// home directory can't be resolved the paths stay empty and every method becomes
// a safe no-op (get reports no token, save returns an error).
func NewTokenCache() TokenCache {
	id := TokenCache{}
	if home, err := os.UserHomeDir(); err == nil {
		id.dir = filepath.Join(home, ".vicon")
		id.file = filepath.Join(id.dir, "auth.json")
	}
	return id
}

// get returns the cached token when the cache file is present and unexpired.
func (id TokenCache) get() (string, bool) {
	if id.file == "" {
		return "", false
	}
	data, err := os.ReadFile(id.file)
	if err != nil {
		return "", false
	}
	var rec tokenRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return "", false
	}
	if time.Now().After(rec.ExpiresAt) {
		return "", false
	}
	return rec.Token, true
}

// save writes the token with an expiry durationHours from now (default 24h),
// creating the cache directory (0700) and file (0600) as needed.
func (id TokenCache) save(token string, durationHours int) error {
	if id.file == "" {
		return fmt.Errorf("token cache: home directory unavailable")
	}
	if durationHours <= 0 {
		durationHours = 24
	}
	rec := tokenRecord{
		Token:     token,
		ExpiresAt: time.Now().Add(time.Duration(durationHours) * time.Hour),
	}
	data, err := json.Marshal(rec)
	if err != nil {
		return fmt.Errorf("token cache: marshal: %w", err)
	}
	if err := os.MkdirAll(id.dir, 0700); err != nil {
		return fmt.Errorf("token cache: mkdir: %w", err)
	}
	if err := os.WriteFile(id.file, data, 0600); err != nil {
		return fmt.Errorf("token cache: write: %w", err)
	}
	return nil
}

// clear removes the cache file; absence is not an error.
func (id TokenCache) clear() error {
	if id.file == "" {
		return nil
	}
	if err := os.Remove(id.file); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("token cache: remove: %w", err)
	}
	return nil
}
