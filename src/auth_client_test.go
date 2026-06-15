package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTokenCacheRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cache := TokenCache{dir: dir, file: filepath.Join(dir, "auth.json")}

	if _, ok := cache.get(); ok {
		t.Fatal("expected no token before save")
	}
	if err := cache.save("tok-123", 24); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, ok := cache.get()
	if !ok || got != "tok-123" {
		t.Fatalf("get = %q, %v; want \"tok-123\", true", got, ok)
	}
	if err := cache.clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, ok := cache.get(); ok {
		t.Fatal("expected no token after clear")
	}
	// Clearing an absent cache is not an error.
	if err := cache.clear(); err != nil {
		t.Fatalf("clear (absent): %v", err)
	}
}

func TestTokenCacheExpired(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "auth.json")
	cache := TokenCache{dir: dir, file: file}

	// Write a record that expired an hour ago.
	rec := tokenRecord{Token: "stale", ExpiresAt: time.Now().Add(-time.Hour)}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, ok := cache.get(); ok {
		t.Fatal("expired token should not be returned")
	}
}

func TestParseTokenSuccess(t *testing.T) {
	body := []byte(`{"result":0,"data":{"token":{"token":"jwt-abc"}}}`)
	token, err := AuthClient{}.parseToken(body)
	if err != nil {
		t.Fatalf("parseToken: %v", err)
	}
	if token != "jwt-abc" {
		t.Fatalf("token = %q; want jwt-abc", token)
	}
}

func TestParseTokenErrors(t *testing.T) {
	cases := map[string]string{
		"api error":   `{"result":-1,"msg":"bad creds"}`,
		"no data":     `{"result":0}`,
		"no token":    `{"result":0,"data":{"x":1}}`,
		"empty token": `{"result":0,"data":{"token":{"token":""}}}`,
		"not json":    `<html>nope</html>`,
	}
	for name, body := range cases {
		if _, err := (AuthClient{}).parseToken([]byte(body)); err == nil {
			t.Errorf("%s: expected error, got nil", name)
		}
	}
}

func TestValidateResponse(t *testing.T) {
	c := AuthClient{}

	if needs, err := c.validateResponse([]byte(`{"result":0,"data":{}}`)); needs || err != nil {
		t.Errorf("success: needs=%v err=%v; want false,nil", needs, err)
	}
	if needs, err := c.validateResponse([]byte(`{"result":-1027,"msg":"token expired"}`)); !needs || err == nil {
		t.Errorf("auth code: needs=%v err=%v; want true,err", needs, err)
	}
	if needs, err := c.validateResponse([]byte(`{"code":-1024,"msg":"kicked"}`)); !needs || err == nil {
		t.Errorf("code field: needs=%v err=%v; want true,err", needs, err)
	}
	if needs, err := c.validateResponse([]byte(`{"result":5,"msg":"token missing somewhere"}`)); !needs || err == nil {
		t.Errorf("auth message: needs=%v err=%v; want true,err", needs, err)
	}
	if needs, err := c.validateResponse([]byte(`{"result":42,"msg":"quota exceeded"}`)); needs || err == nil {
		t.Errorf("non-auth API error: needs=%v err=%v; want false,err", needs, err)
	}
	if needs, err := c.validateResponse([]byte("<html>")); !needs || err == nil {
		t.Errorf("non-json: needs=%v err=%v; want true,err", needs, err)
	}
}
