package main

import "testing"

func TestNewDevice(t *testing.T) {
	d := NewDevice(map[string]interface{}{
		"serialNumber": "SN1",
		"deviceName":   "Front",
		"batteryLevel": float64(83),
		"isCharging":   float64(1),
	})
	if d.SerialNumber != "SN1" || d.DeviceName != "Front" {
		t.Fatalf("strings: %+v", d)
	}
	if d.BatteryLevel != 83 || d.IsCharging != 1 {
		t.Fatalf("numbers: %+v", d)
	}
	// Missing fields stay zero.
	if d.ModelNo != "" || d.WifiChannel != 0 {
		t.Fatalf("expected zero values: %+v", d)
	}
}

func TestNewEventBirdAndTimestamp(t *testing.T) {
	e := NewEvent(map[string]interface{}{
		"traceId":   "T1",
		"timestamp": float64(1_700_000_000),
		"period":    float64(3.5),
		"subcategoryInfoList": []interface{}{
			map[string]interface{}{
				"objectType":  "bird",
				"objectName":  "Robin",
				"birdStdName": "Turdus migratorius",
				"confidence":  float64(0.91),
			},
		},
		"keyshots": []interface{}{
			map[string]interface{}{"imageUrl": "https://x/ks.jpg"},
		},
	})
	if e.TraceID != "T1" {
		t.Errorf("traceId = %q", e.TraceID)
	}
	if e.Timestamp == "" || e.Timestamp == "1700000000" {
		t.Errorf("timestamp not formatted: %q", e.Timestamp)
	}
	if e.Period != "3.50s" {
		t.Errorf("period = %q", e.Period)
	}
	if e.BirdName != "Robin" || e.BirdLatin != "Turdus migratorius" || e.BirdConfidence != 0.91 {
		t.Errorf("bird: %+v", e)
	}
	if e.KeyShotURL != "https://x/ks.jpg" {
		t.Errorf("keyshot = %q", e.KeyShotURL)
	}
}

func TestNewEventDefaultsUnidentified(t *testing.T) {
	e := NewEvent(map[string]interface{}{"traceId": "T2"})
	if e.BirdName != "Unidentified" {
		t.Errorf("BirdName = %q; want Unidentified", e.BirdName)
	}
}

func TestEventMatches(t *testing.T) {
	e := Event{SerialNumber: "ABC123", DeviceName: "Backyard Cam", BirdName: "Robin"}
	cases := []struct {
		field, term string
		want        bool
	}{
		{"serialNumber", "abc123", true},
		{"serialNumber", "abc", false}, // exact match only
		{"deviceName", "yard", true},   // substring
		{"birdName", "rob", true},
		{"birdName", "crow", false},
		{"unknown", "x", false},
	}
	for _, c := range cases {
		if got := e.matches(c.field, c.term); got != c.want {
			t.Errorf("matches(%q,%q) = %v; want %v", c.field, c.term, got, c.want)
		}
	}
}

func TestTimeRange(t *testing.T) {
	c := VicoClient{}

	// Defaults: empty strings yield a valid range.
	if _, _, err := c.timeRange("", ""); err != nil {
		t.Errorf("defaults: %v", err)
	}
	// Explicit valid range.
	if _, _, err := c.timeRange("2024-01-01 00:00:00", "2024-01-02 00:00:00"); err != nil {
		t.Errorf("valid range: %v", err)
	}
	// start after end is rejected.
	if _, _, err := c.timeRange("2024-01-02 00:00:00", "2024-01-01 00:00:00"); err == nil {
		t.Error("expected error for start after end")
	}
	// Bad format is rejected.
	if _, _, err := c.timeRange("not-a-time", ""); err == nil {
		t.Error("expected error for bad format")
	}
}

func TestClipDownloaderExtension(t *testing.T) {
	d := ClipDownloader{}
	cases := map[string]string{
		"https://x/clip.mp4":         ".mp4",
		"https://x/clip.h264?sig=ab": ".h264",
		"https://x/noext":            ".mp4",
	}
	for in, want := range cases {
		if got := d.extension(in); got != want {
			t.Errorf("extension(%q) = %q; want %q", in, got, want)
		}
	}
}
