package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Device classes (CONTRACT.md profiles). Assignment defaults to
// notebook_desktop for desktop agents; server/Android profiles are
// operator or agent-mode assignments (#8 storage, #15 Android).
const (
	DeviceClassServer            = "server"
	DeviceClassNotebookDesktop   = "notebook_desktop"
	DeviceClassAndroidEconomical = "android_economical"
	DeviceClassAndroidFGS        = "android_fgs"
	DefaultDeviceClass           = DeviceClassNotebookDesktop
)

var (
	ErrInvalidDeviceClass       = errors.New("invalid device class")
	ErrInvalidMaintenanceWindow = errors.New("invalid maintenance window")
)

func validDeviceClass(class string) bool {
	switch class {
	case DeviceClassServer, DeviceClassNotebookDesktop,
		DeviceClassAndroidEconomical, DeviceClassAndroidFGS:
		return true
	}
	return false
}

// SetDeviceClass assigns a contracted device profile. Unknown
// devices return ErrNotFound.
func (s *Store) SetDeviceClass(deviceID, class string) error {
	if !validDeviceClass(class) {
		return ErrInvalidDeviceClass
	}
	res, err := s.db.Exec(
		`UPDATE devices SET device_class = ? WHERE id = ?`, class, deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Event is a stored timeline record (CONTRACT.md hybrid model).
// Contact transitions are derived on read instead; stored events
// cover what derivation cannot know: duplicate/rejected ingests
// and fleet-outage markers.
type Event struct {
	ID         string         `json:"id"`
	DeviceID   string         `json:"device_id"`
	Type       string         `json:"type"`
	At         time.Time      `json:"at"`
	Cause      string         `json:"cause,omitempty"`
	Confidence string         `json:"confidence,omitempty"`
	Data       map[string]any `json:"data"`
}

// RecordEvent inserts ev idempotently on ID (generating one when
// empty) and reports whether a row was created. Duplicate IDs are
// a no-op success so fleet-outage emission can retry safely.
func (s *Store) RecordEvent(ev Event) (bool, error) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.At.IsZero() {
		ev.At = time.Now().UTC()
	}
	data := ev.Data
	if data == nil {
		data = map[string]any{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return false, fmt.Errorf("marshal event data: %w", err)
	}
	var deviceAny any
	if ev.DeviceID != "" {
		deviceAny = ev.DeviceID
	}
	cause := sqlNullString(ev.Cause)
	confidence := sqlNullString(ev.Confidence)
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO device_events(
			id, device_id, type, at, cause, confidence, data, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, deviceAny, ev.Type, ev.At.UTC().Format(time.RFC3339Nano),
		cause, confidence, string(raw), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func sqlNullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

const eventUnix = `CAST(strftime('%s', substr(at, 1, 19)) AS INTEGER)`

// ListStoredEvents returns stored events for a device (plus global
// rows with no device) in [from, to), ordered by at ascending.
func (s *Store) ListStoredEvents(deviceID string, from, to time.Time) ([]Event, error) {
	rows, err := s.db.Query(`
		SELECT id, COALESCE(device_id, ''), type, at,
		       COALESCE(cause, ''), COALESCE(confidence, ''), data
		FROM device_events
		WHERE (device_id = ? OR device_id IS NULL)
		  AND `+eventUnix+` >= ? AND `+eventUnix+` < ?
		ORDER BY at, id`, deviceID, from.Unix(), to.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var ev Event
		var atStr, dataStr string
		if err := rows.Scan(&ev.ID, &ev.DeviceID, &ev.Type, &atStr,
			&ev.Cause, &ev.Confidence, &dataStr); err != nil {
			return nil, err
		}
		ev.At, _ = time.Parse(time.RFC3339Nano, atStr)
		ev.Data = map[string]any{}
		_ = json.Unmarshal([]byte(dataStr), &ev.Data)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// MaintenanceWindow is a planned-silence overlay record. StartsAt
// and EndsAt are absolute instants; Timezone (IANA) is retained
// for presentation and future recurring schedules.
type MaintenanceWindow struct {
	ID        string
	DeviceID  string // empty means fleet-wide
	StartsAt  time.Time
	EndsAt    time.Time
	Timezone  string
	Reason    string
	CreatedAt time.Time
}

// CreateMaintenanceWindow validates and stores a window, returning
// its ID. DeviceID must reference an existing device when set.
func (s *Store) CreateMaintenanceWindow(w MaintenanceWindow) (string, error) {
	if !w.EndsAt.After(w.StartsAt) {
		return "", ErrInvalidMaintenanceWindow
	}
	if w.Timezone == "" {
		return "", ErrInvalidMaintenanceWindow
	}
	if _, err := time.LoadLocation(w.Timezone); err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidMaintenanceWindow, err)
	}
	var deviceAny any
	if w.DeviceID != "" {
		if _, err := s.GetDevice(w.DeviceID); err != nil {
			return "", err
		}
		deviceAny = w.DeviceID
	}
	if w.ID == "" {
		w.ID = uuid.NewString()
	}
	now := time.Now().UTC()
	if _, err := s.db.Exec(`
		INSERT INTO maintenance_windows(
			id, device_id, starts_at, ends_at, timezone, reason, created_at)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		w.ID, deviceAny, w.StartsAt.UTC().Format(time.RFC3339Nano),
		w.EndsAt.UTC().Format(time.RFC3339Nano), w.Timezone, w.Reason,
		now.Format(time.RFC3339Nano)); err != nil {
		return "", err
	}
	return w.ID, nil
}

// ListMaintenanceWindows returns windows for one device plus
// fleet-wide windows, ordered by starts_at.
func (s *Store) ListMaintenanceWindows(deviceID string) ([]MaintenanceWindow, error) {
	rows, err := s.db.Query(`
		SELECT id, COALESCE(device_id, ''), starts_at, ends_at, timezone, reason, created_at
		FROM maintenance_windows
		WHERE device_id = ? OR device_id IS NULL
		ORDER BY starts_at`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MaintenanceWindow
	for rows.Next() {
		var w MaintenanceWindow
		var starts, ends, created string
		if err := rows.Scan(&w.ID, &w.DeviceID, &starts, &ends,
			&w.Timezone, &w.Reason, &created); err != nil {
			return nil, err
		}
		w.StartsAt, _ = time.Parse(time.RFC3339Nano, starts)
		w.EndsAt, _ = time.Parse(time.RFC3339Nano, ends)
		w.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, w)
	}
	return out, rows.Err()
}

// DeleteMaintenanceWindow removes a window by ID.
func (s *Store) DeleteMaintenanceWindow(id string) error {
	res, err := s.db.Exec(`DELETE FROM maintenance_windows WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
