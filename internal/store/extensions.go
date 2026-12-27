package store

import (
	"database/sql"
	"encoding/json"
	"time"

	"coreview/internal/protocol"
)

// StoredExtension is a synced extension manifest stored for a device.
type StoredExtension struct {
	DeviceID     string
	ExtID        string
	Manifest     protocol.ExtensionManifest
	ManifestHash string
	Active       bool
	UpdatedAt    time.Time
}

// SyncDeviceExtensions atomically updates a device's synced extensions
// and records its current extensions_hash.
func (s *Store) SyncDeviceExtensions(deviceID, manifestHash string, exts []protocol.ExtensionManifest, now time.Time) error {
	if _, err := s.GetDevice(deviceID); err != nil {
		return err
	}
	now = now.UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE device_extensions SET active = 0, updated_at = ? WHERE device_id = ?`,
		fmtTime(now), deviceID); err != nil {
		return err
	}
	for _, ext := range exts {
		norm := protocol.NormalizeExtensionManifest(ext)
		raw, err := json.Marshal(norm)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO device_extensions(device_id, ext_id, manifest_json, manifest_hash, active, updated_at)
			VALUES(?, ?, ?, ?, 1, ?)
			ON CONFLICT(device_id, ext_id) DO UPDATE SET
				manifest_json = excluded.manifest_json,
				manifest_hash = excluded.manifest_hash,
				active = 1,
				updated_at = excluded.updated_at`,
			deviceID, norm.ID, string(raw), manifestHash, fmtTime(now)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`UPDATE devices SET extensions_hash = ? WHERE id = ?`, manifestHash, deviceID); err != nil {
		return err
	}
	return tx.Commit()
}

// ListDeviceExtensions returns stored extension manifests for a device.
func (s *Store) ListDeviceExtensions(deviceID string, activeOnly bool) ([]StoredExtension, error) {
	if _, err := s.GetDevice(deviceID); err != nil {
		return nil, err
	}
	q := `SELECT device_id, ext_id, manifest_json, manifest_hash, active, updated_at
		FROM device_extensions WHERE device_id = ?`
	if activeOnly {
		q += ` AND active = 1`
	}
	q += ` ORDER BY ext_id`
	rows, err := s.db.Query(q, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredExtension
	for rows.Next() {
		var se StoredExtension
		var manifestRaw, updatedRaw string
		var activeInt int
		if err := rows.Scan(&se.DeviceID, &se.ExtID, &manifestRaw, &se.ManifestHash, &activeInt, &updatedRaw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(manifestRaw), &se.Manifest); err != nil {
			return nil, err
		}
		se.Active = activeInt != 0
		se.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedRaw)
		out = append(out, se)
	}
	return out, rows.Err()
}

// GetDeviceExtensionsHash returns the device's currently synced manifest hash.
func (s *Store) GetDeviceExtensionsHash(deviceID string) (string, error) {
	var hash string
	err := s.db.QueryRow(`SELECT extensions_hash FROM devices WHERE id = ?`, deviceID).Scan(&hash)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return hash, err
}
