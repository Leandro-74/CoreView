package store

import (
	"testing"
	"time"
)

func TestUsersAndFirstUserAtomic(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateFirstUser("Admin", "hash-a")
	if err != nil {
		t.Fatal(err)
	}
	if u.Username != "admin" {
		t.Fatalf("normalized username = %q, want admin", u.Username)
	}
	if _, err := s.CreateFirstUser("second", "hash-b"); err != ErrUserExists {
		t.Fatalf("second first-user err = %v, want ErrUserExists", err)
	}
	if _, err := s.CreateUser("admin", "hash-c"); err != ErrUserExists {
		t.Fatalf("duplicate username err = %v, want ErrUserExists", err)
	}
	if _, err := s.CreateUser("ab", "hash"); err != ErrInvalidUsername {
		t.Fatalf("short username err = %v, want ErrInvalidUsername", err)
	}
	got, err := s.GetUserByUsername("ADMIN")
	if err != nil || got.ID != u.ID || got.PasswordHash != "hash-a" {
		t.Fatalf("get by username = %+v, %v", got, err)
	}
	if n, _ := s.CountUsers(); n != 1 {
		t.Fatalf("count = %d, want 1", n)
	}
	if err := s.UpdatePasswordHash(u.ID, "hash-z", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	got, _ = s.GetUserByID(u.ID)
	if got.PasswordHash != "hash-z" {
		t.Fatalf("hash after update = %q", got.PasswordHash)
	}
}

func TestSessionLifecycle(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateUser("operator", "hash")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	mk := func(hash string) Session {
		return Session{IDHash: hash, UserID: u.ID, CreatedAt: at,
			ExpiresAt: at.Add(7 * 24 * time.Hour), LastSeenAt: at, UserAgent: "test"}
	}
	if err := s.CreateSession(mk("h1")); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(mk("h2")); err != nil {
		t.Fatal(err)
	}
	su, err := s.GetSessionUser("h1")
	if err != nil || su.User.Username != "operator" || su.Session.ExpiresAt.IsZero() {
		t.Fatalf("session user = %+v, %v", su, err)
	}
	if err := s.TouchSession("h1", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	su, _ = s.GetSessionUser("h1")
	if !su.Session.LastSeenAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("last_seen after touch = %v", su.Session.LastSeenAt)
	}
	if err := s.DeleteUserSessions(u.ID, "h2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser("h1"); err != ErrNotFound {
		t.Fatalf("h1 after delete-others err = %v, want NotFound", err)
	}
	if _, err := s.GetSessionUser("h2"); err != nil {
		t.Fatalf("h2 (kept) err = %v", err)
	}
	if err := s.DeleteSession("h2"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser("h2"); err != ErrNotFound {
		t.Fatalf("h2 after delete err = %v", err)
	}
}

func TestSessionScopePersistence(t *testing.T) {
	s := openTemp(t)
	u, err := s.CreateUser("operator", "hash")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	// Empty scope defaults to admin.
	if err := s.CreateSession(Session{
		IDHash: "admin-h", UserID: u.ID, CreatedAt: at,
		ExpiresAt: at.Add(7 * 24 * time.Hour), LastSeenAt: at, UserAgent: "browser",
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateSession(Session{
		IDHash: "viewer-h", UserID: u.ID, Scope: SessionScopeViewer, CreatedAt: at,
		ExpiresAt: at.Add(30 * 24 * time.Hour), LastSeenAt: at, UserAgent: "desktop-app",
	}); err != nil {
		t.Fatal(err)
	}
	suAdmin, err := s.GetSessionUser("admin-h")
	if err != nil || suAdmin.Session.Scope != SessionScopeAdmin {
		t.Fatalf("admin scope = %+v, %v", suAdmin.Session, err)
	}
	suViewer, err := s.GetSessionUser("viewer-h")
	if err != nil || suViewer.Session.Scope != SessionScopeViewer {
		t.Fatalf("viewer scope = %+v, %v", suViewer.Session, err)
	}
	// DeleteUserSessions with empty exceptHash revokes both admin and viewer sessions.
	if err := s.DeleteUserSessions(u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSessionUser("admin-h"); err != ErrNotFound {
		t.Fatalf("admin session survived revocation: %v", err)
	}
	if _, err := s.GetSessionUser("viewer-h"); err != ErrNotFound {
		t.Fatalf("viewer session survived revocation: %v", err)
	}
}
