package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"coreview/internal/store"
)

// Dashboard authentication (#13): bearer admin token remains the
// service/API credential; browser accounts use Argon2id passwords
// with server-side sessions. Agent credentials are untouched.

const (
	sessionCookieName        = "coreview_session"
	sessionAbsoluteTTL       = 7 * 24 * time.Hour
	sessionIdleTTL           = 24 * time.Hour
	viewerSessionAbsoluteTTL = 30 * 24 * time.Hour
	viewerSessionIdleTTL     = 7 * 24 * time.Hour
	minPasswordChars         = 8
	maxPasswordChars         = 256
	loginIPLimit             = 10 // per minute
	loginUserLimit           = 5  // per minute
	setupIPLimit             = 10 // per minute

	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB (19 MiB, OWASP floor profile)
	argonThreads = 1
	argonSaltLen = 16
	argonKeyLen  = 32
)

func hashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	enc := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonTime, argonThreads,
		enc.EncodeToString(salt), enc.EncodeToString(key)), nil
}

func dummyPasswordHash() string {
	h, _ := hashPassword("coreview-dummy-password-for-timing")
	return h
}

func verifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return false
	}
	var m, t, p int
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			return false
		}
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return false
		}
		switch k {
		case "m":
			m = n
		case "t":
			t = n
		case "p":
			p = n
		}
	}
	if m == 0 || t == 0 || p == 0 {
		return false
	}
	decode := func(s string) ([]byte, error) {
		if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
			return b, nil
		}
		return base64.StdEncoding.DecodeString(s)
	}
	salt, err1 := decode(parts[4])
	want, err2 := decode(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, uint32(t), uint32(m), uint8(p), uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

func validPassword(pw string) bool {
	n := utf8.RuneCountInString(pw)
	if n < minPasswordChars || n > maxPasswordChars {
		return false
	}
	var hasUpper, hasLower, hasDigit, hasSpecial bool
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			hasSpecial = true
		}
	}
	return hasUpper && hasLower && hasDigit && hasSpecial
}

func sessionTokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newSessionToken() (token, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token = hex.EncodeToString(raw)
	return token, sessionTokenHash(token), nil
}

func (s *Server) cookieSecure(r *http.Request) bool {
	if s.cfg.CookieSecure || r.TLS != nil {
		return true
	}
	return s.cfg.TrustForwardedProto && r.Header.Get("X-Forwarded-Proto") == "https"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expiresAt time.Time) {
	maxAge := int(expiresAt.Sub(s.cfg.Now().UTC()).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.cookieSecure(r), MaxAge: maxAge,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: s.cookieSecure(r), MaxAge: -1,
	})
}

// createSession mints a token, persists only its hash with the given
// scope, sets the browser cookie for admin sessions, and returns the
// plaintext token only for viewer sessions (opaque bearer token for
// client apps), along with its hash and expiry.
func (s *Server) createSession(w http.ResponseWriter, r *http.Request, userID, scope string) (string, string, time.Time, error) {
	if scope == "" {
		scope = store.SessionScopeAdmin
	}
	token, hash, err := newSessionToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	now := s.cfg.Now().UTC()
	ttl := sessionAbsoluteTTL
	if scope == store.SessionScopeViewer {
		ttl = viewerSessionAbsoluteTTL
	}
	expires := now.Add(ttl)
	ua := r.UserAgent()
	if utf8.RuneCountInString(ua) > 256 {
		ua = string([]rune(ua)[:256])
	}
	if err := s.cfg.Store.CreateSession(store.Session{
		IDHash: hash, UserID: userID, Scope: scope, CreatedAt: now,
		ExpiresAt: expires, LastSeenAt: now, UserAgent: ua,
	}); err != nil {
		return "", "", time.Time{}, err
	}
	if scope == store.SessionScopeViewer {
		return token, hash, expires, nil
	}
	s.setSessionCookie(w, r, token, expires)
	return "", hash, expires, nil
}

func (s *Server) validateSession(su store.SessionUser, hash string) (store.SessionUser, bool) {
	idleTTL := sessionIdleTTL
	if su.Session.Scope == store.SessionScopeViewer {
		idleTTL = viewerSessionIdleTTL
	}
	now := s.cfg.Now().UTC()
	if !now.Before(su.Session.ExpiresAt) || !now.Before(su.Session.LastSeenAt.Add(idleTTL)) {
		_ = s.cfg.Store.DeleteSession(hash)
		return store.SessionUser{}, false
	}
	if now.Sub(su.Session.LastSeenAt) > time.Minute {
		_ = s.cfg.Store.TouchSession(hash, now)
		su.Session.LastSeenAt = now
	}
	return su, true
}

// sessionPrincipal resolves the session cookie to its account,
// enforcing absolute and idle expiry and sliding last-seen.
func (s *Server) sessionPrincipal(r *http.Request) (store.SessionUser, bool) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return store.SessionUser{}, false
	}
	hash := sessionTokenHash(cookie.Value)
	su, err := s.cfg.Store.GetSessionUser(hash)
	if err != nil {
		return store.SessionUser{}, false
	}
	return s.validateSession(su, hash)
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func (s *Server) bearerValid(r *http.Request) bool {
	token, ok := bearerToken(r)
	if !ok {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], s.adminTokenHash[:]) == 1
}

// viewerBearerPrincipal resolves an opaque viewer bearer token to its
// read-only session. Admin-scoped sessions are never accepted as bearer
// tokens so ambient cookies cannot bypass CSRF protections.
func (s *Server) viewerBearerPrincipal(r *http.Request) (store.SessionUser, string, bool) {
	token, ok := bearerToken(r)
	if !ok {
		return store.SessionUser{}, "", false
	}
	sum := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(sum[:], s.adminTokenHash[:]) == 1 {
		return store.SessionUser{}, "", false
	}
	hash := sessionTokenHash(token)
	su, err := s.cfg.Store.GetSessionUser(hash)
	if err != nil || su.Session.Scope != store.SessionScopeViewer {
		return store.SessionUser{}, "", false
	}
	valid, ok := s.validateSession(su, hash)
	if !ok {
		return store.SessionUser{}, "", false
	}
	return valid, hash, true
}

type credentialsRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	Scope      string `json:"scope,omitempty"`
	AdminToken string `json:"admin_token,omitempty"`
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow("auth-status:"+remoteIP(r), adminRatePerMinute, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	n, err := s.cfg.Store.CountUsers()
	if err != nil {
		s.cfg.Logger.Error("auth status count users failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"setup_required": n == 0})
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !decodeStrict(w, r, &req, 4*1024) {
		return
	}
	if !s.authLimiter.allow("setup:"+remoteIP(r), setupIPLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	if !s.bearerValid(r) {
		sum := sha256.Sum256([]byte(req.AdminToken))
		if req.AdminToken == "" || subtle.ConstantTimeCompare(sum[:], s.adminTokenHash[:]) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
	}
	n, err := s.cfg.Store.CountUsers()
	if err != nil {
		s.cfg.Logger.Error("setup count users failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if n > 0 {
		writeError(w, http.StatusConflict, "already configured")
		return
	}
	if !store.ValidUsername(req.Username) {
		writeError(w, http.StatusBadRequest, "invalid username")
		return
	}
	if !validPassword(req.Password) {
		writeError(w, http.StatusBadRequest, "invalid password")
		return
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		s.cfg.Logger.Error("setup hash failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	user, err := s.cfg.Store.CreateFirstUser(req.Username, hash)
	if err != nil {
		if errors.Is(err, store.ErrUserExists) {
			writeError(w, http.StatusConflict, "already configured")
			return
		}
		if errors.Is(err, store.ErrInvalidUsername) {
			writeError(w, http.StatusBadRequest, "invalid username")
			return
		}
		s.cfg.Logger.Error("setup create user failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if _, _, _, err := s.createSession(w, r, user.ID, store.SessionScopeAdmin); err != nil {
		s.cfg.Logger.Error("setup session failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"username": user.Username})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req credentialsRequest
	if !decodeStrict(w, r, &req, 4*1024) {
		return
	}
	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		scope = store.SessionScopeAdmin
	}
	if scope != store.SessionScopeAdmin && scope != store.SessionScopeViewer {
		writeError(w, http.StatusBadRequest, "invalid scope")
		return
	}
	normalized := store.NormalizeUsername(req.Username)
	if !s.authLimiter.allow("login-ip:"+remoteIP(r), loginIPLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	if store.ValidUsername(normalized) && !s.authLimiter.allow("login-user:"+normalized, loginUserLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	user, err := s.cfg.Store.GetUserByUsername(normalized)
	if errors.Is(err, store.ErrNotFound) {
		// Equalize timing so unknown users are indistinguishable.
		_ = verifyPassword(req.Password, s.dummyHash)
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if err != nil {
		s.cfg.Logger.Error("login lookup failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if !verifyPassword(req.Password, user.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	token, _, expiresAt, err := s.createSession(w, r, user.ID, scope)
	if err != nil {
		s.cfg.Logger.Error("login session failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if scope == store.SessionScopeViewer {
		writeJSON(w, http.StatusOK, map[string]any{
			"username":   user.Username,
			"via":        "session",
			"scope":      store.SessionScopeViewer,
			"token":      token,
			"expires_at": expiresAt,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"username": user.Username,
		"via":      "session",
		"scope":    store.SessionScopeAdmin,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !s.authLimiter.allow("auth-logout:"+remoteIP(r), loginIPLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	if _, hash, ok := s.viewerBearerPrincipal(r); ok {
		_ = s.cfg.Store.DeleteSession(hash)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if r.Header.Get("X-CoreView-Request") != "1" {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		_ = s.cfg.Store.DeleteSession(sessionTokenHash(cookie.Value))
	}
	s.clearSessionCookie(w, r)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow("auth-me:"+remoteIP(r), adminRatePerMinute, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	if s.bearerValid(r) {
		writeJSON(w, http.StatusOK, map[string]any{
			"username": "admin-token",
			"via":      "bearer",
			"scope":    store.SessionScopeAdmin,
		})
		return
	}
	if su, _, ok := s.viewerBearerPrincipal(r); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"username": su.User.Username,
			"via":      "bearer",
			"scope":    store.SessionScopeViewer,
		})
		return
	}
	if su, ok := s.sessionPrincipal(r); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"username": su.User.Username,
			"via":      "session",
			"scope":    su.Session.Scope,
		})
		return
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "unauthorized")
}

type passwordChangeRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (s *Server) handlePasswordChange(w http.ResponseWriter, r *http.Request) {
	if !s.authLimiter.allow("pw-ip:"+remoteIP(r), loginIPLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	if _, _, ok := s.viewerBearerPrincipal(r); ok {
		writeError(w, http.StatusForbidden, "admin access required")
		return
	}
	su, ok := s.sessionPrincipal(r)
	if !ok {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if su.Session.Scope != store.SessionScopeAdmin {
		writeError(w, http.StatusForbidden, "admin access required")
		return
	}
	if !s.authLimiter.allow("pw-user:"+su.User.ID, loginUserLimit, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var req passwordChangeRequest
	if !decodeStrict(w, r, &req, 4*1024) {
		return
	}
	if !verifyPassword(req.CurrentPassword, su.User.PasswordHash) {
		writeError(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !validPassword(req.NewPassword) {
		writeError(w, http.StatusBadRequest, "invalid password")
		return
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		s.cfg.Logger.Error("password hash failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	now := s.cfg.Now().UTC()
	if err := s.cfg.Store.UpdatePasswordHash(su.User.ID, hash, now); err != nil {
		s.cfg.Logger.Error("password update failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	// Rotation on privilege change: mint the replacement first,
	// revoke every other session (including viewer tokens), then hand
	// out the new cookie.
	_, newHash, _, err := s.createSession(w, r, su.User.ID, store.SessionScopeAdmin)
	if err != nil {
		s.cfg.Logger.Error("session rotation create failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := s.cfg.Store.DeleteUserSessions(su.User.ID, newHash); err != nil {
		s.cfg.Logger.Error("session rotation delete failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"username": su.User.Username})
}
