package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// TicketURL is the live-streaming WebRTC ticket endpoint (vicoo.tech host).
const TicketURL = "https://api-us.vicoo.tech/device/getWebrtcTicket"

// ICEServer holds STUN/TURN server configuration from a ticket.
type ICEServer struct {
	URL        string `json:"url"`
	Username   string `json:"username"`
	Credential string `json:"credential"`
	IPAddress  string `json:"ipAddress"`
}

// Ticket holds signaling credentials and ICE configuration returned by the API.
type Ticket struct {
	TraceID            string      `json:"traceId"`
	GroupID            string      `json:"groupId"`
	Role               string      `json:"role"`
	ID                 string      `json:"id"`
	ICEServers         []ICEServer `json:"iceServer"`
	SignalServer       string      `json:"signalServer"`
	SignalServerIP     string      `json:"signalServerIpAddress"`
	Sign               string      `json:"sign"`
	SignalPingInterval int         `json:"signalPingInterval"`
	MaxAllocationLimit int         `json:"maxAllocationLimit"`
	AppStopLiveTimeout int         `json:"appStopLiveTimeout"`
	DeviceSleepTimeout int         `json:"deviceSleepTimeout"`
	Time               int64       `json:"time"`
	ExpirationTime     int64       `json:"expirationTime"`
	WebsocketPath      string      `json:"websocketPath"`
	AccessToken        string      `json:"accessToken"`
	RealCxSerialNumber *string     `json:"realCxSerialNumber"`
	CountryNo          *string     `json:"countryNo"`
}

// appMetadata is the app identity block expected by the ticket endpoint.
type appMetadata struct {
	VersionName string `json:"versionName"`
	Bundle      string `json:"bundle"`
	TimeZone    string `json:"timeZone"`
	AppName     string `json:"appName"`
	TenantID    string `json:"tenantId"`
	Env         string `json:"env"`
	Version     int    `json:"version"`
	AppType     string `json:"appType"`
}

// ticketRequest is the body POSTed to the ticket endpoint.
type ticketRequest struct {
	SerialNumber              string        `json:"serialNumber"`
	CountryNo                 string        `json:"countryNo"`
	RequestID                 string        `json:"requestId"`
	Language                  string        `json:"language"`
	SupportUnlimitedWebsocket bool          `json:"supportUnlimitedWebsocket"`
	List                      []interface{} `json:"list"`
	App                       appMetadata   `json:"app"`
}

// ticketResponse wraps the ticket payload with the API result envelope.
type ticketResponse struct {
	Result int    `json:"result"`
	Msg    string `json:"msg"`
	Data   Ticket `json:"data"`
}

// TicketAuthError reports that the ticket endpoint rejected the token with an
// auth-refresh result code (account kicked / token missing|invalid|expired).
// Unlike the data API, the ticket path has no built-in refresh, so the caller
// re-logs in and retries once when it sees this (see CLI.stream).
type TicketAuthError struct {
	result int
	msg    string
}

// Error renders the underlying API result.
func (id TicketAuthError) Error() string {
	return fmt.Sprintf("ticket API auth error (result=%d): %s", id.result, id.msg)
}

// TicketClient fetches WebRTC signaling tickets from the live-streaming API.
// It authenticates with the same JWT used by the data API, sent as a Bearer
// token to the vicoo.tech host.
type TicketClient struct{}

// NewTicketClient returns a TicketClient.
func NewTicketClient() TicketClient {
	return TicketClient{}
}

// fetchTicket obtains signaling credentials and ICE servers for a camera.
func (id TicketClient) fetchTicket(jwt, serialNumber string) (Ticket, error) {
	req := ticketRequest{
		SerialNumber:              serialNumber,
		CountryNo:                 "US",
		RequestID:                 id.requestID(),
		Language:                  "en",
		SupportUnlimitedWebsocket: true,
		List:                      []interface{}{},
		App: appMetadata{
			VersionName: "3.50.0(2f68e2)",
			Bundle:      "addx.ai.vicoo",
			TimeZone:    "America/New_York",
			AppName:     "VicoHome",
			TenantID:    "vicoo",
			Env:         "prod-k8s",
			Version:     14148,
			AppType:     "iOS",
		},
	}

	body, err := json.Marshal(req)
	if err != nil {
		return Ticket{}, fmt.Errorf("marshal ticket request: %w", err)
	}
	httpReq, err := http.NewRequest(http.MethodPost, TicketURL, bytes.NewReader(body))
	if err != nil {
		return Ticket{}, fmt.Errorf("build ticket request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+jwt)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return Ticket{}, fmt.Errorf("ticket request: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return Ticket{}, fmt.Errorf("read ticket response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Ticket{}, fmt.Errorf("ticket: http %d: %s", resp.StatusCode, string(respBody))
	}

	var parsed ticketResponse
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return Ticket{}, fmt.Errorf("parse ticket response: %w", err)
	}
	if parsed.Result != 0 {
		switch parsed.Result {
		case ErrorAccountKicked, ErrorTokenMissing, ErrorTokenInvalid, ErrorTokenExpired:
			return Ticket{}, TicketAuthError{result: parsed.Result, msg: parsed.Msg}
		}
		return Ticket{}, fmt.Errorf("ticket API error (result=%d): %s", parsed.Result, parsed.Msg)
	}
	return parsed.Data, nil
}

// requestID returns a random 32-char hex request identifier.
func (id TicketClient) requestID() string {
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	h := sha1.Sum(buf)
	return fmt.Sprintf("%x", h)[:32]
}
