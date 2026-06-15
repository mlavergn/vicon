package main

import (
	"fmt"
	"strings"
	"time"
)

// Event is a Vicohome library event (bird sighting) as returned by the API.
type Event struct {
	TraceID        string  `json:"traceId"`
	Timestamp      string  `json:"timestamp"`
	DeviceName     string  `json:"deviceName"`
	SerialNumber   string  `json:"serialNumber"`
	AdminName      string  `json:"adminName"`
	Period         string  `json:"period"`
	BirdName       string  `json:"birdName"`
	BirdLatin      string  `json:"birdLatin"`
	BirdConfidence float64 `json:"birdConfidence"`
	KeyShotURL     string  `json:"keyShotUrl"`
	ImageURL       string  `json:"imageUrl"`
	VideoURL       string  `json:"videoUrl"`
}

// NewEvent builds an Event from a raw API map, normalizing the timestamp,
// extracting bird info from subcategoryInfoList, and the first keyshot URL.
func NewEvent(m map[string]interface{}) Event {
	event := Event{BirdName: "Unidentified"}

	if v, ok := m["traceId"].(string); ok {
		event.TraceID = v
	}
	if v, ok := m["timestamp"].(float64); ok {
		event.Timestamp = time.Unix(int64(v), 0).Format("2006-01-02 15:04:05")
	} else if v, ok := m["timestamp"].(string); ok {
		event.Timestamp = v
	}
	if v, ok := m["deviceName"].(string); ok {
		event.DeviceName = v
	}
	if v, ok := m["serialNumber"].(string); ok {
		event.SerialNumber = v
	}
	if v, ok := m["adminName"].(string); ok {
		event.AdminName = v
	}
	if v, ok := m["period"].(float64); ok {
		event.Period = fmt.Sprintf("%.2fs", v)
	} else if v, ok := m["period"].(string); ok {
		event.Period = v
	}
	if v, ok := m["imageUrl"].(string); ok {
		event.ImageURL = v
	}
	if v, ok := m["videoUrl"].(string); ok {
		event.VideoURL = v
	}

	if list, ok := m["subcategoryInfoList"].([]interface{}); ok {
		for _, info := range list {
			infoMap, ok := info.(map[string]interface{})
			if !ok {
				continue
			}
			if t, _ := infoMap["objectType"].(string); t != "bird" {
				continue
			}
			if v, ok := infoMap["objectName"].(string); ok {
				event.BirdName = v
			}
			if v, ok := infoMap["birdStdName"].(string); ok {
				event.BirdLatin = v
			}
			if v, ok := infoMap["confidence"].(float64); ok {
				event.BirdConfidence = v
			}
			break
		}
	}

	if shots, ok := m["keyshots"].([]interface{}); ok {
		for _, ks := range shots {
			ksMap, ok := ks.(map[string]interface{})
			if !ok {
				continue
			}
			if v, ok := ksMap["imageUrl"].(string); ok && v != "" {
				event.KeyShotURL = v
				break
			}
		}
	}

	return event
}

// matches reports whether the event satisfies a search field/term, matching the
// original CLI semantics: exact (case-insensitive) for serialNumber, substring
// for deviceName and birdName.
func (id Event) matches(field, term string) bool {
	term = strings.ToLower(term)
	switch strings.ToLower(field) {
	case "serialnumber":
		return strings.ToLower(id.SerialNumber) == term
	case "devicename":
		return strings.Contains(strings.ToLower(id.DeviceName), term)
	case "birdname":
		return strings.Contains(strings.ToLower(id.BirdName), term)
	default:
		return false
	}
}
