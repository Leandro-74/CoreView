// Package store persists devices, enrollments, settings, and reports
// in a single SQLite database (WAL mode, one writer connection).
//
// Only hashes of secrets are stored. Pairing codes expire and are
// single-use; redeeming a code and creating the device happen in one
// transaction.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"coreview/internal/protocol"
)

var (
	ErrNotFound      = errors.New("not found")
	ErrRevoked       = errors.New("device revoked")
	ErrEnrollmentBad = errors.New("invalid or expired enrollment")
	ErrDuplicateKey  = errors.New("duplicate device key")
)

const (
	fixedRFC3339Nano            = "2006-01-02T15:04:05.000000000Z"
	settingInterval             = "report_interval_seconds"
	settingTimestampsNormalized = "timestamps_normalized_v1"
)

func fmtTime(t time.Time) string { return t.UTC().Format(fixedRFC3339Nano) }

type Store struct {
	db *sql.DB
}

// Device is a registered agent identity.
type Device struct {
	ID           string
	Name         string
	PublicKeyB64 string
	Fingerprint  string
	DeviceClass  string
	CreatedAt    time.Time
	RevokedAt    *time.Time
	LastSeenAt   *time.Time
}

type LatestReport struct {
	DeviceID   string
	IngestedAt time.Time
	Report     protocol.Report
}

func Open(path string) (*Store, error) {
	// Single connection: SQLite allows one writer; serializing writes
	// here avoids "database is locked" under concurrent ingest.
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA busy_timeout=5000",
		"PRAGMA foreign_keys=ON",
		"PRAGMA synchronous=NORMAL",
		// Bounded page cache (2 MiB in KiB units): ADR-0004
		// prototype item for #7; predictable Pi footprint.
		"PRAGMA cache_size=-2000",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS devices (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			public_key_b64 TEXT NOT NULL UNIQUE,
			fingerprint TEXT NOT NULL UNIQUE,
			created_at TEXT NOT NULL,
			revoked_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS enrollments (
			id TEXT PRIMARY KEY,
			code_hash TEXT NOT NULL UNIQUE,
			expires_at TEXT NOT NULL,
			created_at TEXT NOT NULL,
			used_at TEXT,
			device_id TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS reports (
			device_id TEXT NOT NULL REFERENCES devices(id),
			boot_id TEXT NOT NULL,
			agent_start_id TEXT NOT NULL,
			seq INTEGER NOT NULL,
			collected_at TEXT,
			ingested_at TEXT NOT NULL,
			uptime_seconds INTEGER NOT NULL,
			cpu_percent REAL,
			memory_percent REAL,
			disk_percent REAL,
			disk_total_bytes INTEGER,
			disk_used_bytes INTEGER,
			network_rx_bytes INTEGER,
			network_tx_bytes INTEGER,
			battery_percent REAL,
			load_avg_1 REAL,
			UNIQUE(device_id, boot_id, agent_start_id, seq)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_reports_device_ingested
			ON reports(device_id, ingested_at DESC)`,
		// #7 retention tiers: long-format rollups. bucket_start is
		// unix seconds (UTC); sum_value is NULL for counter metrics,
		// whose average is meaningless (min/max/count still kept).
		`CREATE TABLE IF NOT EXISTS metric_rollups (
			device_id TEXT NOT NULL REFERENCES devices(id),
			bucket_start INTEGER NOT NULL,
			bucket_seconds INTEGER NOT NULL,
			metric TEXT NOT NULL,
			sample_count INTEGER NOT NULL,
			min_value REAL NOT NULL,
			max_value REAL NOT NULL,
			sum_value REAL,
			PRIMARY KEY(device_id, bucket_start, bucket_seconds, metric)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_metric_rollups_device_bucket
			ON metric_rollups(device_id, bucket_start DESC, bucket_seconds)`,
		// #8: stored timeline events (hybrid model in CONTRACT.md;
		// contact transitions are derived on read, these are not).
		// device_id is nullable for future fleet-global events.
		`CREATE TABLE IF NOT EXISTS device_events (
			id TEXT PRIMARY KEY,
			device_id TEXT REFERENCES devices(id),
			type TEXT NOT NULL,
			at TEXT NOT NULL,
			cause TEXT,
			confidence TEXT,
			data TEXT NOT NULL DEFAULT '{}',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_device_events_device_at
			ON device_events(device_id, at)`,
		// #8: maintenance windows are stored overlay records with
		// absolute start/end instants plus an IANA timezone label;
		// device_id NULL means fleet-wide (future use).
		`CREATE TABLE IF NOT EXISTS maintenance_windows (
			id TEXT PRIMARY KEY,
			device_id TEXT REFERENCES devices(id),
			starts_at TEXT NOT NULL,
			ends_at TEXT NOT NULL,
			timezone TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_maintenance_windows_device
			ON maintenance_windows(device_id, starts_at)`,
		// #10: alert rules, incident store, notification outbox.
		// Incidents keep the dedup fingerprint; active_fingerprint
		// is cleared on resolve so a later firing gets a new row.
		`CREATE TABLE IF NOT EXISTS alert_rules (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			device_id TEXT REFERENCES devices(id),
			type TEXT NOT NULL,
			metric TEXT NOT NULL DEFAULT '',
			operator TEXT NOT NULL DEFAULT '',
			threshold REAL NOT NULL DEFAULT 0,
			severity TEXT NOT NULL,
			for_seconds INTEGER NOT NULL DEFAULT 0,
			hysteresis REAL NOT NULL DEFAULT 0,
			keep_firing_for_seconds INTEGER NOT NULL DEFAULT 0,
			repeat_interval_seconds INTEGER NOT NULL DEFAULT 14400,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS incidents (
			id TEXT PRIMARY KEY,
			fingerprint TEXT NOT NULL,
			active_fingerprint TEXT,
			rule_id TEXT REFERENCES alert_rules(id) ON DELETE SET NULL,
			rule_name TEXT NOT NULL,
			device_id TEXT NOT NULL REFERENCES devices(id),
			dimension TEXT NOT NULL,
			metric TEXT NOT NULL DEFAULT '',
			severity TEXT NOT NULL,
			state TEXT NOT NULL,
			first_seen_at TEXT NOT NULL,
			pending_since TEXT,
			firing_since TEXT,
			clear_since TEXT,
			resolved_at TEXT,
			last_seen_at TEXT NOT NULL,
			value REAL,
			acked_at TEXT,
			snooze_until TEXT,
			snooze_reason TEXT NOT NULL DEFAULT '',
			silence_until TEXT,
			silence_reason TEXT NOT NULL DEFAULT '',
			last_notified_at TEXT,
			notify_count INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_incidents_active_fingerprint
			ON incidents(active_fingerprint) WHERE active_fingerprint IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_incidents_device_state
			ON incidents(device_id, state)`,
		`CREATE INDEX IF NOT EXISTS idx_incidents_last_seen
			ON incidents(state, last_seen_at DESC)`,
		`CREATE TABLE IF NOT EXISTS notification_outbox (
			id TEXT PRIMARY KEY,
			incident_id TEXT REFERENCES incidents(id),
			device_id TEXT REFERENCES devices(id),
			kind TEXT NOT NULL,
			fingerprint TEXT NOT NULL,
			severity TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			attempts INTEGER NOT NULL DEFAULT 0,
			next_attempt_at TEXT,
			last_error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			sent_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_outbox_pending
			ON notification_outbox(status, next_attempt_at, created_at)`,
		// #11: per-channel delivery tracking and channel health.
		// One outbox row fans out to many channels; deliveries
		// remember which channels already succeeded so retries
		// never duplicate a successful send after restart.
		`CREATE TABLE IF NOT EXISTS outbox_deliveries (
			outbox_id TEXT NOT NULL REFERENCES notification_outbox(id) ON DELETE CASCADE,
			channel TEXT NOT NULL,
			status TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT NOT NULL DEFAULT '',
			sent_at TEXT,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(outbox_id, channel)
		)`,
		`CREATE TABLE IF NOT EXISTS channel_health (
			channel TEXT PRIMARY KEY,
			last_success_at TEXT,
			last_error TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		// #13: dashboard accounts and server-side sessions. Only
		// Argon2id password hashes and SHA-256 session IDs are
		// stored — never plaintext secrets.
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE COLLATE NOCASE,
			password_hash TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id_hash TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			created_at TEXT NOT NULL,
			expires_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			user_agent TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_user ON sessions(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at)`,
		// #39: per-device synced extension manifests and widget configs.
		`CREATE TABLE IF NOT EXISTS device_extensions (
			device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
			ext_id TEXT NOT NULL,
			manifest_json TEXT NOT NULL,
			manifest_hash TEXT NOT NULL,
			active INTEGER NOT NULL DEFAULT 1,
			updated_at TEXT NOT NULL,
			PRIMARY KEY(device_id, ext_id)
		)`,
		// #40: per-device dashboard widget layout configuration.
		`CREATE TABLE IF NOT EXISTS device_widgets (
			device_id TEXT PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
			layout_json TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	if err := s.addColumnIfMissing("devices", "last_seen_at",
		`ALTER TABLE devices ADD COLUMN last_seen_at TEXT`); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("devices", "device_class",
		`ALTER TABLE devices ADD COLUMN device_class TEXT NOT NULL DEFAULT 'notebook_desktop'`); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("notification_outbox", "html",
		`ALTER TABLE notification_outbox ADD COLUMN html TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	if err := s.addColumnIfMissing("sessions", "scope",
		`ALTER TABLE sessions ADD COLUMN scope TEXT NOT NULL DEFAULT 'admin'`); err != nil {
		return err
	}
	for _, col := range []struct {
		name string
		ddl  string
	}{
		{"cpu_temp_c", `ALTER TABLE reports ADD COLUMN cpu_temp_c REAL`},
		{"cpu_power_w", `ALTER TABLE reports ADD COLUMN cpu_power_w REAL`},
		{"cpu_freq_mhz", `ALTER TABLE reports ADD COLUMN cpu_freq_mhz REAL`},
		{"cpu_per_core_json", `ALTER TABLE reports ADD COLUMN cpu_per_core_json TEXT`},
		{"gpus_json", `ALTER TABLE reports ADD COLUMN gpus_json TEXT`},
		{"extensions_json", `ALTER TABLE reports ADD COLUMN extensions_json TEXT`},
	} {
		if err := s.addColumnIfMissing("reports", col.name, col.ddl); err != nil {
			return err
		}
	}
	if err := s.addColumnIfMissing("devices", "extensions_hash",
		`ALTER TABLE devices ADD COLUMN extensions_hash TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO settings(key, value) VALUES(?, ?)`,
		settingInterval, fmt.Sprint(protocol.DefaultIntervalSecond))
	if err != nil {
		return err
	}
	// Seed the heartbeat-loss rule once (#10): per-profile grace
	// comes from CONTRACT.md alert_after gates in DerivedState.
	seedAt := fmtTime(time.Now())
	_, err = s.db.Exec(`
		INSERT OR IGNORE INTO alert_rules(
			id, name, device_id, type, metric, operator, threshold, severity,
			for_seconds, hysteresis, keep_firing_for_seconds,
			repeat_interval_seconds, enabled, created_at, updated_at)
		VALUES('heartbeat-loss-default', 'device-unresponsive', NULL,
			'heartbeat_loss', '', '', 0, 'critical', 0, 0, 0, 14400, 1, ?, ?)`,
		seedAt, seedAt)
	if err != nil {
		return err
	}
	return s.normalizeTimestamps()
}

func (s *Store) normalizeTimestamps() error {
	var done string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingTimestampsNormalized).Scan(&done)
	if err == nil && done == "1" {
		return nil
	}
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	specs := []struct {
		table string
		cols  []string
	}{
		{"devices", []string{"created_at", "revoked_at", "last_seen_at"}},
		{"enrollments", []string{"expires_at", "created_at", "used_at"}},
		{"reports", []string{"collected_at", "ingested_at"}},
		{"device_events", []string{"at", "created_at"}},
		{"maintenance_windows", []string{"starts_at", "ends_at", "created_at"}},
		{"alert_rules", []string{"created_at", "updated_at"}},
		{"incidents", []string{
			"first_seen_at", "pending_since", "firing_since", "clear_since",
			"resolved_at", "last_seen_at", "acked_at", "snooze_until",
			"silence_until", "last_notified_at", "created_at", "updated_at",
		}},
		{"notification_outbox", []string{"next_attempt_at", "created_at", "sent_at"}},
		{"outbox_deliveries", []string{"sent_at", "updated_at"}},
		{"channel_health", []string{"last_success_at", "updated_at"}},
		{"users", []string{"created_at", "updated_at"}},
		{"sessions", []string{"created_at", "expires_at", "last_seen_at"}},
	}
	for _, sp := range specs {
		preds := make([]string, len(sp.cols))
		for i, c := range sp.cols {
			preds[i] = fmt.Sprintf(`(%s IS NOT NULL AND (length(%s) != 30 OR substr(%s, 30, 1) != 'Z'))`, c, c, c)
		}
		q := fmt.Sprintf(`SELECT rowid, %s FROM %s WHERE %s`,
			strings.Join(sp.cols, ", "), sp.table, strings.Join(preds, " OR "))
		rows, err := tx.Query(q)
		if err != nil {
			return err
		}
		type rowUpdate struct {
			rowid int64
			sets  []string
			args  []any
		}
		var updates []rowUpdate
		for rows.Next() {
			var rowid int64
			vals := make([]sql.NullString, len(sp.cols))
			dest := make([]any, 1+len(sp.cols))
			dest[0] = &rowid
			for i := range sp.cols {
				dest[i+1] = &vals[i]
			}
			if err := rows.Scan(dest...); err != nil {
				rows.Close()
				return err
			}
			var u rowUpdate
			u.rowid = rowid
			for i, c := range sp.cols {
				if !vals[i].Valid {
					continue
				}
				t, parseErr := time.Parse(time.RFC3339Nano, vals[i].String)
				if parseErr != nil {
					continue
				}
				fixed := fmtTime(t)
				if fixed != vals[i].String {
					u.sets = append(u.sets, c+" = ?")
					u.args = append(u.args, fixed)
				}
			}
			if len(u.sets) > 0 {
				updates = append(updates, u)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, u := range updates {
			u.args = append(u.args, u.rowid)
			uq := fmt.Sprintf(`UPDATE %s SET %s WHERE rowid = ?`, sp.table, strings.Join(u.sets, ", "))
			if _, err := tx.Exec(uq, u.args...); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO settings(key, value) VALUES(?, '1')
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settingTimestampsNormalized); err != nil {
		return err
	}
	return tx.Commit()
}

// addColumnIfMissing adds a column on pre-existing databases whose
// CREATE TABLE already ran (sequential migrations, ADR-0004). Table
// and column identifiers are internal constants only, never input.
func (s *Store) addColumnIfMissing(table, column, ddl string) error {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			return rows.Err()
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = s.db.Exec(ddl)
	return err
}

// CreateEnrollment stores only the hash of a pairing code.
func (s *Store) CreateEnrollment(codeHash string, ttl time.Duration) (id string, expiresAt time.Time, err error) {
	id = uuid.NewString()
	now := time.Now().UTC()
	expiresAt = now.Add(ttl)
	_, err = s.db.Exec(
		`INSERT INTO enrollments(id, code_hash, expires_at, created_at) VALUES(?, ?, ?, ?)`,
		id, codeHash, fmtTime(expiresAt), fmtTime(now))
	return id, expiresAt, err
}

// RedeemEnrollment atomically consumes a pairing code and creates the
// device with the default device_class. Returns ErrEnrollmentBad for
// unknown/used/expired codes and ErrDuplicateKey if the public key is
// already registered.
func (s *Store) RedeemEnrollment(codeHash, name, publicKeyB64, fingerprint string) (Device, error) {
	return s.RedeemEnrollmentWithClass(codeHash, name, publicKeyB64, fingerprint, DefaultDeviceClass)
}

// RedeemEnrollmentWithClass atomically consumes a pairing code and
// creates the device with the validated deviceClass (or
// DefaultDeviceClass when empty). Invalid classes return
// ErrInvalidDeviceClass before consuming the pairing code.
func (s *Store) RedeemEnrollmentWithClass(codeHash, name, publicKeyB64, fingerprint, deviceClass string) (Device, error) {
	deviceClass = strings.TrimSpace(deviceClass)
	if deviceClass == "" {
		deviceClass = DefaultDeviceClass
	}
	if !ValidDeviceClass(deviceClass) {
		return Device{}, ErrInvalidDeviceClass
	}

	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return Device{}, err
	}
	defer tx.Rollback()

	var enrollmentID, expiresAtStr string
	err = tx.QueryRow(
		`SELECT id, expires_at FROM enrollments
		 WHERE code_hash = ? AND used_at IS NULL`, codeHash).
		Scan(&enrollmentID, &expiresAtStr)
	if err == sql.ErrNoRows {
		return Device{}, ErrEnrollmentBad
	}
	if err != nil {
		return Device{}, err
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, expiresAtStr)
	if err != nil {
		return Device{}, err
	}
	if !now.Before(expiresAt) {
		return Device{}, ErrEnrollmentBad
	}

	deviceID := uuid.NewString()
	if _, err := tx.Exec(
		`INSERT INTO devices(id, name, public_key_b64, fingerprint, device_class, created_at)
		 VALUES(?, ?, ?, ?, ?, ?)`,
		deviceID, name, publicKeyB64, fingerprint, deviceClass, fmtTime(now)); err != nil {
		if isUniqueConstraintErr(err) {
			return Device{}, ErrDuplicateKey
		}
		return Device{}, err
	}
	if _, err := tx.Exec(
		`UPDATE enrollments SET used_at = ?, device_id = ? WHERE id = ?`,
		fmtTime(now), deviceID, enrollmentID); err != nil {
		return Device{}, err
	}
	if err := tx.Commit(); err != nil {
		return Device{}, err
	}
	return Device{
		ID: deviceID, Name: name, PublicKeyB64: publicKeyB64,
		Fingerprint: fingerprint, DeviceClass: deviceClass, CreatedAt: now,
	}, nil
}

func isUniqueConstraintErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func scanDevice(row interface{ Scan(...any) error }) (Device, error) {
	var d Device
	var createdAt string
	var revokedAt, lastSeen *string
	err := row.Scan(&d.ID, &d.Name, &d.PublicKeyB64, &d.Fingerprint, &d.DeviceClass,
		&createdAt, &revokedAt, &lastSeen)
	if err != nil {
		return Device{}, err
	}
	d.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	if revokedAt != nil {
		t, _ := time.Parse(time.RFC3339Nano, *revokedAt)
		d.RevokedAt = &t
	}
	if lastSeen != nil {
		t, _ := time.Parse(time.RFC3339Nano, *lastSeen)
		d.LastSeenAt = &t
	}
	return d, nil
}

const deviceSelect = `
	SELECT d.id, d.name, d.public_key_b64, d.fingerprint, d.device_class, d.created_at,
	       d.revoked_at,
	       NULLIF(MAX(COALESCE(
	           (SELECT MAX(r.ingested_at) FROM reports r WHERE r.device_id = d.id), ''),
	           COALESCE(d.last_seen_at, '')), '')
	FROM devices d `

func (s *Store) GetDevice(id string) (Device, error) {
	d, err := scanDevice(s.db.QueryRow(deviceSelect+"WHERE d.id = ?", id))
	if err == sql.ErrNoRows {
		return Device{}, ErrNotFound
	}
	return d, err
}

func (s *Store) ListDevices() ([]Device, error) {
	rows, err := s.db.Query(deviceSelect + "ORDER BY d.created_at")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) RevokeDevice(id string) error {
	res, err := s.db.Exec(
		`UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
		fmtTime(time.Now()), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		// Distinguish "unknown" from "already revoked" only by existence.
		if _, err := s.GetDevice(id); err != nil {
			return err
		}
	}
	return nil
}

// InsertReport stores a report idempotently on
// (device_id, boot_id, agent_start_id, seq). duplicate=true when the
// exact sample was already stored.
func (s *Store) InsertReport(deviceID string, r protocol.Report, ingestedAt time.Time) (duplicate bool, err error) {
	perCoreJSON, err := marshalOptionalJSON(r.CPUPerCorePercent)
	if err != nil {
		return false, err
	}
	gpusJSON, err := marshalOptionalJSON(r.GPUs)
	if err != nil {
		return false, err
	}
	extJSON, err := marshalOptionalMapJSON(r.Extensions)
	if err != nil {
		return false, err
	}
	res, err := s.db.Exec(`
		INSERT OR IGNORE INTO reports(
			device_id, boot_id, agent_start_id, seq, collected_at, ingested_at,
			uptime_seconds, cpu_percent, memory_percent, disk_percent,
			disk_total_bytes, disk_used_bytes, network_rx_bytes, network_tx_bytes,
			battery_percent, load_avg_1,
			cpu_temp_c, cpu_power_w, cpu_freq_mhz, cpu_per_core_json, gpus_json, extensions_json)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		deviceID, r.BootID, r.AgentStartID, int64(r.Seq),
		sqlNullTime(r.CollectedAt), fmtTime(ingestedAt),
		int64(r.UptimeSecs),
		sqlNullFloat(r.CPUPercent), sqlNullFloat(r.MemoryPercent), sqlNullFloat(r.DiskPercent),
		sqlNullUint(r.DiskTotalBytes), sqlNullUint(r.DiskUsedBytes),
		sqlNullUint(r.NetworkRxBytes), sqlNullUint(r.NetworkTxBytes),
		sqlNullFloat(r.BatteryPercent), sqlNullFloat(r.LoadAvg1),
		sqlNullFloat(r.CPUTempC), sqlNullFloat(r.CPUPowerW), sqlNullFloat(r.CPUFreqMHz),
		perCoreJSON, gpusJSON, extJSON)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 0, nil
}

func (s *Store) LatestReport(deviceID string) (LatestReport, error) {
	rows, err := s.db.Query(`
		SELECT `+reportColumns+`
		FROM reports WHERE device_id = ? ORDER BY ingested_at DESC, seq DESC LIMIT 1`, deviceID)
	if err != nil {
		return LatestReport{}, err
	}
	defer rows.Close()
	list, err := scanReportRows(rows)
	if err != nil {
		return LatestReport{}, err
	}
	if len(list) == 0 {
		return LatestReport{}, ErrNotFound
	}
	return LatestReport{
		DeviceID:   deviceID,
		IngestedAt: list[0].IngestedAt,
		Report:     list[0].Report,
	}, nil
}

func marshalOptionalJSON[T any](slice []T) (any, error) {
	if len(slice) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(slice)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func marshalOptionalMapJSON[K comparable, V any](m map[K]V) (any, error) {
	if len(m) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return string(b), nil
}

func (s *Store) GetInterval() (int, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, settingInterval).Scan(&v)
	if err == sql.ErrNoRows {
		return protocol.DefaultIntervalSecond, nil
	}
	if err != nil {
		return 0, err
	}
	var n int
	if _, err := fmt.Sscan(v, &n); err != nil {
		return protocol.DefaultIntervalSecond, nil
	}
	return n, nil
}

func (s *Store) SetInterval(seconds int) error {
	if err := protocol.ValidateSettings(protocol.Settings{ReportIntervalSeconds: seconds}); err != nil {
		return err
	}
	_, err := s.db.Exec(
		`INSERT INTO settings(key, value) VALUES(?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settingInterval, fmt.Sprint(seconds))
	return err
}

func sqlNullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return fmtTime(t)
}

func sqlNullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func sqlNullUint(p *uint64) any {
	if p == nil {
		return nil
	}
	return int64(*p)
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func nullUintPtr(v sql.NullInt64) *uint64 {
	if !v.Valid {
		return nil
	}
	u := uint64(v.Int64)
	return &u
}
