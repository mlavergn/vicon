package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// OutputWriter renders devices and events as a table (default) or JSON to a
// destination writer.
type OutputWriter struct {
	format string
	out    io.Writer
}

// NewOutputWriter returns an OutputWriter for the given format ("json" or
// "table") writing to out.
func NewOutputWriter(format string, out io.Writer) OutputWriter {
	return OutputWriter{format: format, out: out}
}

// devices renders a list of devices.
func (id OutputWriter) devices(devices []Device) error {
	if id.format == "json" {
		return id.writeJSON(devices)
	}
	if len(devices) == 0 {
		fmt.Fprintln(id.out, "No devices found.")
		return nil
	}
	fmt.Fprintf(id.out, "%-36s %-20s %-20s %-15s %-15s %-5s\n",
		"Serial Number", "Model", "Name", "Network", "IP", "Battery")
	fmt.Fprintln(id.out, strings.Repeat("-", 112))
	for _, d := range devices {
		fmt.Fprintf(id.out, "%-36s %-20s %-20s %-15s %-15s %d%%\n",
			d.SerialNumber, d.ModelNo, d.DeviceName, d.NetworkName, d.IP, d.BatteryLevel)
	}
	return nil
}

// device renders a single device's details.
func (id OutputWriter) device(d Device) error {
	if id.format == "json" {
		return id.writeJSON(d)
	}
	fmt.Fprintln(id.out, "Device Details:")
	fmt.Fprintln(id.out, "------------------------------")
	fmt.Fprintf(id.out, "Serial Number:   %s\n", d.SerialNumber)
	fmt.Fprintf(id.out, "Model Number:    %s\n", d.ModelNo)
	fmt.Fprintf(id.out, "Device Name:     %s\n", d.DeviceName)
	fmt.Fprintf(id.out, "Network Name:    %s\n", d.NetworkName)
	fmt.Fprintf(id.out, "IP Address:      %s\n", d.IP)
	fmt.Fprintf(id.out, "Battery Level:   %d%%\n", d.BatteryLevel)
	fmt.Fprintf(id.out, "Location:        %s\n", d.LocationName)
	fmt.Fprintf(id.out, "Signal Strength: %d dBm\n", d.SignalStrength)
	fmt.Fprintf(id.out, "WiFi Channel:    %d\n", d.WifiChannel)
	fmt.Fprintf(id.out, "Is Charging:     %s\n", id.yesNo(d.IsCharging))
	fmt.Fprintf(id.out, "Charging Mode:   %d\n", d.ChargingMode)
	fmt.Fprintf(id.out, "MAC Address:     %s\n", d.MacAddress)
	return nil
}

// events renders a list of events.
func (id OutputWriter) events(events []Event) error {
	if id.format == "json" {
		return id.writeJSON(events)
	}
	if len(events) == 0 {
		fmt.Fprintln(id.out, "No events found.")
		return nil
	}
	fmt.Fprintf(id.out, "%-36s %-20s %-25s %-25s %-25s\n",
		"Trace ID", "Timestamp", "Device Name", "Bird Name", "Bird Latin")
	fmt.Fprintln(id.out, strings.Repeat("-", 98))
	for _, e := range events {
		fmt.Fprintf(id.out, "%-36s %-20s %-25s %-25s %-25s\n",
			e.TraceID, e.Timestamp, e.DeviceName, e.BirdName, e.BirdLatin)
	}
	return nil
}

// event renders a single event's details.
func (id OutputWriter) event(e Event) error {
	if id.format == "json" {
		return id.writeJSON(e)
	}
	fmt.Fprintln(id.out, "Event Details:")
	fmt.Fprintln(id.out, "------------------------------")
	fmt.Fprintf(id.out, "Trace ID:       %s\n", e.TraceID)
	fmt.Fprintf(id.out, "Timestamp:      %s\n", e.Timestamp)
	fmt.Fprintf(id.out, "Device Name:    %s\n", e.DeviceName)
	fmt.Fprintf(id.out, "Serial Number:  %s\n", e.SerialNumber)
	fmt.Fprintf(id.out, "Admin Name:     %s\n", e.AdminName)
	fmt.Fprintf(id.out, "Period:         %s\n", e.Period)
	fmt.Fprintf(id.out, "Bird Name:      %s\n", e.BirdName)
	fmt.Fprintf(id.out, "Bird Latin:     %s\n", e.BirdLatin)
	if e.BirdConfidence > 0 {
		fmt.Fprintf(id.out, "Confidence:     %.2f%%\n", e.BirdConfidence*100)
	}
	fmt.Fprintf(id.out, "KeyShot URL:    %s\n", e.KeyShotURL)
	fmt.Fprintf(id.out, "Image URL:      %s\n", e.ImageURL)
	fmt.Fprintf(id.out, "Video URL:      %s\n", e.VideoURL)
	return nil
}

// writeJSON marshals v as indented JSON to the output.
func (id OutputWriter) writeJSON(v interface{}) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("format json: %w", err)
	}
	fmt.Fprintln(id.out, string(data))
	return nil
}

// yesNo renders an integer flag as Yes/No.
func (id OutputWriter) yesNo(v int) string {
	if v > 0 {
		return "Yes"
	}
	return "No"
}
