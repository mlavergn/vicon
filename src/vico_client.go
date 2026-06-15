package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Vicohome saved-data API endpoints.
const (
	DevicesListURL = "https://api-us.vicohome.io/device/listuserdevices"
	DeviceGetURL   = "https://api-us.vicohome.io/device/selectsingledevice"
	EventsListURL  = "https://api-us.vicohome.io/library/newselectlibrary"
	EventGetURL    = "https://api-us.vicohome.io/library/newselectsinglelibrary"
)

// deviceListRequest is the body for listing devices.
type deviceListRequest struct {
	Language  string `json:"language"`
	CountryNo string `json:"countryNo"`
}

// deviceGetRequest is the body for fetching a single device.
type deviceGetRequest struct {
	SerialNumber string `json:"serialNumber"`
	Language     string `json:"language"`
	CountryNo    string `json:"countryNo"`
}

// eventsListRequest is the body for listing events in a time range.
type eventsListRequest struct {
	StartTimestamp string `json:"startTimestamp"`
	EndTimestamp   string `json:"endTimestamp"`
	Language       string `json:"language"`
	CountryNo      string `json:"countryNo"`
}

// eventGetRequest is the body for fetching a single event.
type eventGetRequest struct {
	TraceID   string `json:"traceId"`
	Language  string `json:"language"`
	CountryNo string `json:"countryNo"`
}

// VicoClient is the typed saved-data client over the Vicohome API. It delegates
// authentication, token refresh, and retry to an AuthClient.
type VicoClient struct {
	auth AuthClient
}

// NewVicoClient returns a VicoClient backed by the given AuthClient.
func NewVicoClient(auth AuthClient) VicoClient {
	return VicoClient{auth: auth}
}

// devices lists all cameras on the account.
func (id VicoClient) devices() ([]Device, error) {
	resp, err := id.post(DevicesListURL, deviceListRequest{Language: "en", CountryNo: "US"})
	if err != nil {
		return nil, err
	}
	list := id.dataList(resp)
	devices := make([]Device, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]interface{}); ok {
			devices = append(devices, NewDevice(m))
		}
	}
	return devices, nil
}

// device fetches a single camera by serial number.
func (id VicoClient) device(serial string) (Device, error) {
	resp, err := id.post(DeviceGetURL, deviceGetRequest{SerialNumber: serial, Language: "en", CountryNo: "US"})
	if err != nil {
		return Device{}, err
	}
	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		return Device{}, fmt.Errorf("no device data for %s", serial)
	}
	return NewDevice(data), nil
}

// events lists events between the given start/end times. Empty strings default
// to the last 24 hours. Times accept "2006-01-02 15:04:05" or RFC3339.
func (id VicoClient) events(startStr, endStr string) ([]Event, error) {
	start, end, err := id.timeRange(startStr, endStr)
	if err != nil {
		return nil, err
	}
	resp, err := id.post(EventsListURL, eventsListRequest{
		StartTimestamp: start,
		EndTimestamp:   end,
		Language:       "en",
		CountryNo:      "US",
	})
	if err != nil {
		return nil, err
	}
	list := id.dataList(resp)
	events := make([]Event, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]interface{}); ok {
			events = append(events, NewEvent(m))
		}
	}
	return events, nil
}

// event fetches a single event by trace ID.
func (id VicoClient) event(traceID string) (Event, error) {
	resp, err := id.post(EventGetURL, eventGetRequest{TraceID: traceID, Language: "en", CountryNo: "US"})
	if err != nil {
		return Event{}, err
	}
	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		return Event{}, fmt.Errorf("no event data for %s", traceID)
	}
	// The event may be inline in data, or nested under data.event.
	if _, hasTrace := data["traceId"].(string); hasTrace {
		return NewEvent(data), nil
	}
	if ev, ok := data["event"].(map[string]interface{}); ok {
		return NewEvent(ev), nil
	}
	return Event{}, fmt.Errorf("no event data for %s", traceID)
}

// searchEvents lists events in the time range and filters them client-side by
// field/value (serialNumber|deviceName|birdName).
func (id VicoClient) searchEvents(field, value, startStr, endStr string) ([]Event, error) {
	events, err := id.events(startStr, endStr)
	if err != nil {
		return nil, err
	}
	matched := make([]Event, 0, len(events))
	for _, e := range events {
		if e.matches(field, value) {
			matched = append(matched, e)
		}
	}
	return matched, nil
}

// post marshals payload, POSTs it through the AuthClient (which adds auth,
// refreshes, retries, and validates), and returns the decoded response map.
func (id VicoClient) post(url string, payload interface{}) (map[string]interface{}, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	respBody, err := id.auth.execute(req)
	if err != nil {
		return nil, err
	}
	var resp map[string]interface{}
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("parse response: %w (body: %s)", err, string(respBody))
	}
	return resp, nil
}

// dataList returns resp.data.list, or an empty slice when absent.
func (id VicoClient) dataList(resp map[string]interface{}) []interface{} {
	data, ok := resp["data"].(map[string]interface{})
	if !ok {
		return nil
	}
	list, ok := data["list"].([]interface{})
	if !ok {
		return nil
	}
	return list
}

// timeRange resolves start/end strings to Unix-second strings for the API,
// defaulting empty values to [now-24h, now] and validating start < end.
func (id VicoClient) timeRange(startStr, endStr string) (string, string, error) {
	now := time.Now()
	start := now.Add(-24 * time.Hour)
	end := now
	var err error
	if startStr != "" {
		if start, err = id.parseTime(startStr); err != nil {
			return "", "", fmt.Errorf("invalid start time: %w", err)
		}
	}
	if endStr != "" {
		if end, err = id.parseTime(endStr); err != nil {
			return "", "", fmt.Errorf("invalid end time: %w", err)
		}
	}
	if start.After(end) {
		return "", "", fmt.Errorf("start time must be before end time")
	}
	return fmt.Sprintf("%d", start.Unix()), fmt.Sprintf("%d", end.Unix()), nil
}

// parseTime accepts "2006-01-02 15:04:05" or RFC3339.
func (id VicoClient) parseTime(s string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognized time format: %q", s)
}
