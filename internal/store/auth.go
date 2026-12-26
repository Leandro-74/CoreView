package store

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrInvalidUsername = errors.New("invalid username")
	ErrUserExists      = errors.New("user already exists")
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9_.\-]{3,64}$`)

// NormalizeUsername canonicalizes a login name (trim + lowercase).
func NormalizeUsername(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

func ValidUsername(username string) bool {
	return usernamePattern.MatchString(NormalizeUsername(username))
}

// User is a dashboard account. PasswordHash is an Argon2id PHC
// string produced by the server layer; plaintext never reaches
// the store.
type User struct {
	ID           string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Session is a server-side browser/client session keyed by the
// SHA-256 hash of the opaque token (the token itself is never stored).
const (
	SessionScopeAdmin  = "admin"
	SessionScopeViewer = "viewer"
)

type Session struct {
	IDHash     string
	UserID     string
	Scope      string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeenAt time.Time
	UserAgent  string
}

// SessionUser joins a session with its account.
type SessionUser struct {
	Session Session
	User    User
}

const userColumns = `id, username, password_hash, created_at, updated_at`

func scanUser(row interface{ Scan(...any) error }) (User, error) {
	var u User
	var created, updated string
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &created, &updated)
	if err != nil {
		return User{}, err
	}
	u.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	u.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return u, nil
}

// CreateUser inserts an account with a caller-computed hash.
func (s *Store) CreateUser(username, passwordHash string) (User, error) {
	username = NormalizeUsername(username)
	if !ValidUsername(username) {
		return User{}, ErrInvalidUsername
	}
	u := User{ID: uuid.NewString(), Username: username, PasswordHash: passwordHash,
		CreatedAt: time.Now().UTC()}
	u.UpdatedAt = u.CreatedAt
	_, err := s.db.Exec(`
		INSERT INTO users(id, username, password_hash, created_at, updated_at)
		VALUES(?, ?, ?, ?, ?)`,
		u.ID, u.Username, u.PasswordHash, fmtTime(u.CreatedAt), fmtTime(u.UpdatedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrUserExists
		}
		return User{}, err
	}
	return u, nil
}

// CreateFirstUser inserts the bootstrap account only when no user
// exists yet (single atomic statement; race-safe).
func (s *Store) CreateFirstUser(username, passwordHash string) (User, error) {
	username = NormalizeUsername(username)
	if !ValidUsername(username) {
		return User{}, ErrInvalidUsername
	}
	u := User{ID: uuid.NewString(), Username: username, PasswordHash: passwordHash,
		CreatedAt: time.Now().UTC()}
	u.UpdatedAt = u.CreatedAt
	res, err := s.db.Exec(`
		INSERT INTO users(id, username, password_hash, created_at, updated_at)
		SELECT ?, ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM users)`,
		u.ID, u.Username, u.PasswordHash, fmtTime(u.CreatedAt), fmtTime(u.UpdatedAt))
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrUserExists
		}
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return User{}, ErrUserExists
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE")
}

func (s *Store) GetUserByUsername(username string) (User, error) {
	u, err := scanUser(s.db.QueryRow(
		`SELECT `+userColumns+` FROM users WHERE username = ? COLLATE NOCASE`,
		NormalizeUsername(username)))
	if err == sql.ErrNoRows {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) GetUserByID(id string) (User, error) {
	u, err := scanUser(s.db.QueryRow(`SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) UpdatePasswordHash(userID, passwordHash string, at time.Time) error {
	res, err := s.db.Exec(
		`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`,
		passwordHash, fmtTime(at), userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateSession(sess Session) error {
	if sess.Scope == "" {
		sess.Scope = SessionScopeAdmin
	}
	if sess.CreatedAt.IsZero() {
		sess.CreatedAt = time.Now().UTC()
	}
	if sess.LastSeenAt.IsZero() {
		sess.LastSeenAt = sess.CreatedAt
	}
	_, err := s.db.Exec(`
		INSERT INTO sessions(id_hash, user_id, scope, created_at, expires_at, last_seen_at, user_agent)
		VALUES(?, ?, ?, ?, ?, ?, ?)`,
		sess.IDHash, sess.UserID, sess.Scope, fmtTime(sess.CreatedAt),
		fmtTime(sess.ExpiresAt), fmtTime(sess.LastSeenAt), sess.UserAgent)
	return err
}

// GetSessionUser returns the session and account for a token hash.
func (s *Store) GetSessionUser(idHash string) (SessionUser, error) {
	var su SessionUser
	var created, expires, lastSeen, userCreated, userUpdated string
	err := s.db.QueryRow(`
		SELECT s.id_hash, s.user_id, s.scope, s.created_at, s.expires_at, s.last_seen_at, s.user_agent,
		       u.id, u.username, u.password_hash, u.created_at, u.updated_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id_hash = ?`, idHash).Scan(
		&su.Session.IDHash, &su.Session.UserID, &su.Session.Scope, &created, &expires, &lastSeen, &su.Session.UserAgent,
		&su.User.ID, &su.User.Username, &su.User.PasswordHash, &userCreated, &userUpdated)
	if err == sql.ErrNoRows {
		return SessionUser{}, ErrNotFound
	}
	if err != nil {
		return SessionUser{}, err
	}
	if su.Session.Scope == "" {
		su.Session.Scope = SessionScopeAdmin
	}
	su.Session.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	su.Session.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expires)
	su.Session.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastSeen)
	su.User.CreatedAt, _ = time.Parse(time.RFC3339Nano, userCreated)
	su.User.UpdatedAt, _ = time.Parse(time.RFC3339Nano, userUpdated)
	return su, nil
}

func (s *Store) TouchSession(idHash string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE id_hash = ?`,
		fmtTime(at), idHash)
	return err
}

func (s *Store) DeleteSession(idHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE id_hash = ?`, idHash)
	return err
}

// DeleteUserSessions removes every session for a user except the
// optionally kept hash (password-change rotation passes the new
// session's hash, or "" to delete all).
func (s *Store) DeleteUserSessions(userID, exceptHash string) error {
	if exceptHash == "" {
		_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	}
	_, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND id_hash != ?`,
		userID, exceptHash)
	return err
}

// DeleteExpiredSessions removes sessions whose expires_at <= now.
func (s *Store) DeleteExpiredSessions(now time.Time) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, fmtTime(now))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}
