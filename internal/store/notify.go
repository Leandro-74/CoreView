package store

import (
	"database/sql"
	"time"
)

// Per-channel delivery outcomes for outbox fan-out (#11).
const (
	DeliverySent   = "sent"
	DeliveryFailed = "failed"
)

// ChannelHealth is the meta-state surfaced for one channel type.
type ChannelHealth struct {
	Channel       string
	LastSuccessAt *time.Time
	LastError     string
	UpdatedAt     time.Time
}

// OutboxDelivery is one channel's outcome for one outbox row.
type OutboxDelivery struct {
	OutboxID  string
	Channel   string
	Status    string
	Attempts  int
	LastError string
	SentAt    *time.Time
	UpdatedAt time.Time
}

func (s *Store) RecordChannelSuccess(channel string, at time.Time) error {
	_, err := s.db.Exec(`
		INSERT INTO channel_health(channel, last_success_at, last_error, updated_at)
		VALUES(?, ?, '', ?)
		ON CONFLICT(channel) DO UPDATE SET
			last_success_at = excluded.last_success_at,
			last_error = '',
			updated_at = excluded.updated_at`,
		channel, fmtTime(at), fmtTime(at))
	return err
}

func (s *Store) RecordChannelError(channel, message string, at time.Time) error {
	_, err := s.db.Exec(`
		INSERT INTO channel_health(channel, last_success_at, last_error, updated_at)
		VALUES(?, NULL, ?, ?)
		ON CONFLICT(channel) DO UPDATE SET
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		channel, message, fmtTime(at))
	return err
}

func (s *Store) ListChannelHealth() ([]ChannelHealth, error) {
	rows, err := s.db.Query(`
		SELECT channel, last_success_at, last_error, updated_at
		FROM channel_health ORDER BY channel`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ChannelHealth
	for rows.Next() {
		var h ChannelHealth
		var updated string
		var lastPtr sql.NullString
		if err := rows.Scan(&h.Channel, &lastPtr, &h.LastError, &updated); err != nil {
			return nil, err
		}
		if lastPtr.Valid {
			t, _ := time.Parse(time.RFC3339Nano, lastPtr.String)
			h.LastSuccessAt = &t
		}
		h.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) RecordDeliverySuccess(outboxID, channel string, at time.Time) error {
	_, err := s.db.Exec(`
		INSERT INTO outbox_deliveries(outbox_id, channel, status, attempts, last_error, sent_at, updated_at)
		VALUES(?, ?, 'sent', 1, '', ?, ?)
		ON CONFLICT(outbox_id, channel) DO UPDATE SET
			status = 'sent', attempts = outbox_deliveries.attempts + 1,
			last_error = '', sent_at = excluded.sent_at,
			updated_at = excluded.updated_at`,
		outboxID, channel, fmtTime(at), fmtTime(at))
	return err
}

func (s *Store) RecordDeliveryFailure(outboxID, channel, message string, at time.Time) error {
	_, err := s.db.Exec(`
		INSERT INTO outbox_deliveries(outbox_id, channel, status, attempts, last_error, sent_at, updated_at)
		VALUES(?, ?, 'failed', 1, ?, NULL, ?)
		ON CONFLICT(outbox_id, channel) DO UPDATE SET
			status = 'failed', attempts = outbox_deliveries.attempts + 1,
			last_error = excluded.last_error,
			updated_at = excluded.updated_at`,
		outboxID, channel, message, fmtTime(at))
	return err
}

func (s *Store) ListDeliveries(outboxID string) ([]OutboxDelivery, error) {
	rows, err := s.db.Query(`
		SELECT outbox_id, channel, status, attempts, last_error, sent_at, updated_at
		FROM outbox_deliveries WHERE outbox_id = ? ORDER BY channel`, outboxID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxDelivery
	for rows.Next() {
		var d OutboxDelivery
		var updated string
		var sentPtr sql.NullString
		if err := rows.Scan(&d.OutboxID, &d.Channel, &d.Status, &d.Attempts,
			&d.LastError, &sentPtr, &updated); err != nil {
			return nil, err
		}
		if sentPtr.Valid {
			t, _ := time.Parse(time.RFC3339Nano, sentPtr.String)
			d.SentAt = &t
		}
		d.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, d)
	}
	return out, rows.Err()
}
