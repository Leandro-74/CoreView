package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"coreview/internal/protocol"
)

const MaxWidgetsPerDevice = 32

var ErrInvalidWidgetLayout = errors.New("invalid widget layout")

// WidgetPlacement is one widget entry in a device's dashboard grid.
type WidgetPlacement struct {
	ID    string `json:"id"`
	Width int    `json:"width"`
}

// BuiltinWidgetMeta describes one built-in CoreView dashboard widget.
type BuiltinWidgetMeta struct {
	ID           string
	DefaultWidth int
}

var BuiltinWidgets = []BuiltinWidgetMeta{
	{ID: "builtin:cpu", DefaultWidth: 2},
	{ID: "builtin:gpu", DefaultWidth: 2},
	{ID: "builtin:memory", DefaultWidth: 1},
	{ID: "builtin:disk", DefaultWidth: 1},
	{ID: "builtin:network", DefaultWidth: 1},
	{ID: "builtin:battery", DefaultWidth: 1},
	{ID: "builtin:load", DefaultWidth: 1},
	{ID: "builtin:uptime", DefaultWidth: 1},
}

func IsBuiltinWidgetID(id string) bool {
	for _, b := range BuiltinWidgets {
		if b.ID == id {
			return true
		}
	}
	return false
}

func ValidWidgetID(id string) bool {
	if IsBuiltinWidgetID(id) {
		return true
	}
	if strings.HasPrefix(id, "ext:") {
		return protocol.ValidExtensionID(strings.TrimPrefix(id, "ext:"))
	}
	return false
}

func ValidateWidgetLayout(layout []WidgetPlacement) error {
	if len(layout) > MaxWidgetsPerDevice {
		return ErrInvalidWidgetLayout
	}
	seen := make(map[string]bool, len(layout))
	for _, item := range layout {
		if !ValidWidgetID(item.ID) || seen[item.ID] {
			return ErrInvalidWidgetLayout
		}
		if item.Width != 1 && item.Width != 2 {
			return ErrInvalidWidgetLayout
		}
		seen[item.ID] = true
	}
	return nil
}

// DefaultWidgetLayout builds the automatic preset for a device without
// a saved custom layout, adapting to its reported hardware capabilities.
func DefaultWidgetLayout(dev Device, latest *protocol.Report) []WidgetPlacement {
	cpuWidth := 1
	if latest != nil && (len(latest.CPUPerCorePercent) > 0 || latest.CPUTempC != nil || latest.CPUPowerW != nil || latest.CPUFreqMHz != nil) {
		cpuWidth = 2
	}
	out := []WidgetPlacement{
		{ID: "builtin:cpu", Width: cpuWidth},
	}
	if latest != nil && len(latest.GPUs) > 0 {
		out = append(out, WidgetPlacement{ID: "builtin:gpu", Width: 2})
	}
	out = append(out,
		WidgetPlacement{ID: "builtin:memory", Width: 1},
		WidgetPlacement{ID: "builtin:disk", Width: 1},
		WidgetPlacement{ID: "builtin:network", Width: 1},
	)
	if (latest != nil && latest.BatteryPercent != nil) || strings.HasPrefix(dev.DeviceClass, "android_") {
		out = append(out, WidgetPlacement{ID: "builtin:battery", Width: 1})
	}
	if latest != nil && latest.LoadAvg1 != nil {
		out = append(out, WidgetPlacement{ID: "builtin:load", Width: 1})
	}
	out = append(out, WidgetPlacement{ID: "builtin:uptime", Width: 1})
	return out
}

func (s *Store) GetDeviceWidgetLayout(deviceID string) ([]WidgetPlacement, bool, error) {
	if _, err := s.GetDevice(deviceID); err != nil {
		return nil, false, err
	}
	var raw string
	err := s.db.QueryRow(`SELECT layout_json FROM device_widgets WHERE device_id = ?`, deviceID).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var layout []WidgetPlacement
	if err := json.Unmarshal([]byte(raw), &layout); err != nil {
		return nil, false, err
	}
	return layout, true, nil
}

func (s *Store) SaveDeviceWidgetLayout(deviceID string, layout []WidgetPlacement, now time.Time) error {
	if err := ValidateWidgetLayout(layout); err != nil {
		return err
	}
	if _, err := s.GetDevice(deviceID); err != nil {
		return err
	}
	b, err := json.Marshal(layout)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
		INSERT INTO device_widgets(device_id, layout_json, updated_at)
		VALUES(?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
			layout_json = excluded.layout_json,
			updated_at = excluded.updated_at`,
		deviceID, string(b), fmtTime(now.UTC()))
	return err
}

func (s *Store) DeleteDeviceWidgetLayout(deviceID string) error {
	if _, err := s.GetDevice(deviceID); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM device_widgets WHERE device_id = ?`, deviceID)
	return err
}
