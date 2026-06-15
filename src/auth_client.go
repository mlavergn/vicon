package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// Vicohome API result codes that indicate the auth token must be refreshed.
const (
	ErrorAccountKicked = -1024 // account kicked offline
	ErrorTokenMissing  = -1025 // token missing
	ErrorTokenInvalid  = -1026 // token invalid
	ErrorTokenExpired  = -1027 // token expired
)

// LoginURL is the Vicohome credential-login endpoint.
const LoginURL = "https://api-us.vicohome.io/account/login"

// loginRequest is the JSON body POSTed to the login endpoint.
type loginRequest struct {
	Email     string `json:"email"`
	Password  string `json:"password"`
	LoginType int    `json:"loginType"`
}

// AuthClient logs in to the Vicohome API with email/password, caches the
// resulting JWT, and runs authenticated requests with one transparent re-login
// and retry on an auth error. The same JWT is reused for the live-streaming API
// (different host and header style — see TicketClient), so a single login covers
// both halves of the app.
type AuthClient struct {
	email    string
	password string
	cache    TokenCache
}

// NewAuthClient returns an AuthClient bound to the given credentials.
func NewAuthClient(email, password string) AuthClient {
	return AuthClient{
		email:    email,
		password: password,
		cache:    NewTokenCache(),
	}
}

// authenticate returns a valid token, using the cache when possible and falling
// back to a fresh login (which it then caches for 24h).
func (id AuthClient) authenticate() (string, error) {
	if token, ok := id.cache.get(); ok {
		return token, nil
	}
	return id.login()
}

// execute runs an authenticated request against the Vicohome data API
// (Authorization: <token>). On an auth error it clears the cache, re-logs in,
// and retries once. Returns the response body.
func (id AuthClient) execute(req *http.Request) ([]byte, error) {
	token, err := id.authenticate()
	if err != nil {
		return nil, err
	}

	// Buffer the body so the request can be replayed on retry.
	var body []byte
	if req.Body != nil {
		body, err = io.ReadAll(req.Body)
		if err != nil {
			return nil, fmt.Errorf("auth: read request body: %w", err)
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	req.Header.Set("Authorization", token)

	respBody, err := id.do(req)
	if err != nil {
		return nil, err
	}

	needsRefresh, apiErr := id.validateResponse(respBody)
	if !needsRefresh {
		if apiErr != nil {
			return nil, apiErr
		}
		return respBody, nil
	}

	// Auth error: drop the cached token, re-login, and retry the request once.
	_ = id.cache.clear()
	token, err = id.login()
	if err != nil {
		return nil, fmt.Errorf("auth: token refresh failed: %w", err)
	}

	retry, err := http.NewRequest(req.Method, req.URL.String(), bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("auth: build retry request: %w", err)
	}
	for key, values := range req.Header {
		for _, value := range values {
			retry.Header.Add(key, value)
		}
	}
	retry.Header.Set("Authorization", token)

	respBody, err = id.do(retry)
	if err != nil {
		return nil, err
	}
	if needs, apiErr := id.validateResponse(respBody); needs || apiErr != nil {
		return nil, fmt.Errorf("auth: request failed after token refresh: %v", apiErr)
	}
	return respBody, nil
}

// forceLogin discards any cached token and performs a fresh credential login.
// Used by paths that don't run through execute's auto-refresh (e.g. the live
// ticket fetch) when a cached token is rejected server-side, such as after the
// account is kicked offline by a newer session.
func (id AuthClient) forceLogin() (string, error) {
	_ = id.cache.clear()
	return id.login()
}

// login performs a direct credential login and caches the token on success.
func (id AuthClient) login() (string, error) {
	if id.email == "" || id.password == "" {
		return "", fmt.Errorf("auth: --email and --password are required")
	}
	body, err := json.Marshal(loginRequest{Email: id.email, Password: id.password, LoginType: 0})
	if err != nil {
		return "", fmt.Errorf("auth: marshal login: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, LoginURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("auth: build login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	respBody, err := id.do(req)
	if err != nil {
		return "", err
	}

	token, err := id.parseToken(respBody)
	if err != nil {
		return "", err
	}
	if err := id.cache.save(token, 24); err != nil {
		// Non-fatal: a cache failure shouldn't block using the token.
		fmt.Fprintf(os.Stderr, "warning: %v\n", err)
	}
	return token, nil
}

// do executes a request and returns the response body.
func (id AuthClient) do(req *http.Request) ([]byte, error) {
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read response: %w", err)
	}
	return body, nil
}

// parseToken extracts the JWT from a login response body.
func (id AuthClient) parseToken(body []byte) (string, error) {
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", fmt.Errorf("auth: parse login response: %w (body: %s)", err, string(body))
	}
	if result, ok := resp["result"].(float64); ok && result != 0 {
		msg, _ := resp["msg"].(string)
		return "", fmt.Errorf("auth: login failed: %s (code %.0f)", msg, result)
	}
	data, ok := resp["data"].(map[string]interface{})
	if !ok || len(data) == 0 {
		return "", fmt.Errorf("auth: login failed: no data in response")
	}
	tokenObj, ok := data["token"].(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("auth: login failed: no token in response")
	}
	token, ok := tokenObj["token"].(string)
	if !ok || token == "" {
		return "", fmt.Errorf("auth: login failed: empty token in response")
	}
	return token, nil
}

// validateResponse inspects a data-API response for an auth error (needing a
// token refresh) or a regular API error. Returns (needsRefresh, err).
func (id AuthClient) validateResponse(body []byte) (bool, error) {
	if len(body) > 0 && (body[0] == '<' || body[0] == '\r' || body[0] == '\n') {
		return true, fmt.Errorf("auth: non-JSON response (likely an auth issue)")
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(body, &resp); err != nil {
		return false, fmt.Errorf("auth: parse response: %w", err)
	}

	// The API is inconsistent: most endpoints use "result", some use "code".
	var code float64
	var hasError bool
	var msg string
	if v, ok := resp["result"].(float64); ok {
		code, hasError = v, v != 0
		msg, _ = resp["msg"].(string)
	}
	if v, ok := resp["code"].(float64); ok {
		code, hasError = v, v != 0
		msg, _ = resp["msg"].(string)
	}
	if !hasError {
		return false, nil
	}

	if id.isAuthErrorCode(code) || id.isAuthErrorMessage(msg) {
		return true, fmt.Errorf("auth: %s (code %.0f)", msg, code)
	}
	return false, fmt.Errorf("API error: %s (code %.0f)", msg, code)
}

// isAuthErrorCode reports whether code is one of the auth-refresh result codes.
func (id AuthClient) isAuthErrorCode(code float64) bool {
	switch int(code) {
	case ErrorAccountKicked, ErrorTokenMissing, ErrorTokenInvalid, ErrorTokenExpired:
		return true
	}
	return false
}

// isAuthErrorMessage reports whether an error message looks auth-related.
func (id AuthClient) isAuthErrorMessage(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "token") ||
		strings.Contains(m, "auth") ||
		strings.Contains(m, "login") ||
		strings.Contains(m, "账号") || // "account" (Chinese)
		strings.Contains(m, "踢下线") // "kicked offline" (Chinese)
}
