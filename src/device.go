package main

// Device is a Vicohome camera as returned by the device API.
type Device struct {
	SerialNumber   string `json:"serialNumber"`
	ModelNo        string `json:"modelNo"`
	DeviceName     string `json:"deviceName"`
	NetworkName    string `json:"networkName"`
	IP             string `json:"ip"`
	BatteryLevel   int    `json:"batteryLevel"`
	LocationName   string `json:"locationName"`
	SignalStrength int    `json:"signalStrength"`
	WifiChannel    int    `json:"wifiChannel"`
	IsCharging     int    `json:"isCharging"`
	ChargingMode   int    `json:"chargingMode"`
	MacAddress     string `json:"macAddress"`
}

// NewDevice builds a Device from a raw API map, tolerating missing fields
// (absent keys leave their zero value).
func NewDevice(m map[string]interface{}) Device {
	device := Device{}
	if v, ok := m["serialNumber"].(string); ok {
		device.SerialNumber = v
	}
	if v, ok := m["modelNo"].(string); ok {
		device.ModelNo = v
	}
	if v, ok := m["deviceName"].(string); ok {
		device.DeviceName = v
	}
	if v, ok := m["networkName"].(string); ok {
		device.NetworkName = v
	}
	if v, ok := m["ip"].(string); ok {
		device.IP = v
	}
	if v, ok := m["locationName"].(string); ok {
		device.LocationName = v
	}
	if v, ok := m["macAddress"].(string); ok {
		device.MacAddress = v
	}
	if v, ok := m["batteryLevel"].(float64); ok {
		device.BatteryLevel = int(v)
	}
	if v, ok := m["signalStrength"].(float64); ok {
		device.SignalStrength = int(v)
	}
	if v, ok := m["wifiChannel"].(float64); ok {
		device.WifiChannel = int(v)
	}
	if v, ok := m["isCharging"].(float64); ok {
		device.IsCharging = int(v)
	}
	if v, ok := m["chargingMode"].(float64); ok {
		device.ChargingMode = int(v)
	}
	return device
}
