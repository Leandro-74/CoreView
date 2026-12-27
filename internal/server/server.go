// Package server is the CoreView HTTP API and embedded web dashboard.
//
// Security posture:
//   - Admin endpoints require a bearer token (constant-time compare on
//     hashes); the token itself is never stored or logged.
//   - Ingest requires a fresh Ed25519 signature from the enrolled
//     device key; revoked devices are rejected immediately.
//   - Pairing codes are returned once, stored hashed, expire quickly,
//     and are single-use (redeemed atomically in the store).
//   - Request bodies are size-capped and JSON is decoded strictly.
//   - Plaintext HTTP is only acceptable on loopback unless the
//     operator explicitly opts in (see PlaintextAllowed).
package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"coreview/internal/notify"
	"coreview/internal/protocol"
	"coreview/internal/store"
	"coreview/internal/webui"
)

const (
	defaultMaxBodyBytes  = 256 * 1024
	defaultEnrollmentTTL = 10 * time.Minute
	enrollRatePerMinute  = 10
	ingestRatePerMinute  = 300
	adminRatePerMinute   = 120
	minAdminTokenChars   = 16
)

type Config struct {
	Store         *store.Store
	AdminToken    string
	Logger        *slog.Logger
	MaxBodyBytes  int64
	EnrollmentTTL time.Duration
	Now           func() time.Time
	// BootTime is the server process start instant, used for the
	// restart grace in contact derivation (CONTRACT.md). Zero
	// disables the grace (tests, embedded use).
	BootTime time.Time
	// NotifyChannels are the configured delivery transports (#11).
	// Nil means no channels: outbox rows stay pending.
	NotifyChannels []notify.Channel
	// CookieSecure forces the Secure flag on session cookies even
	// on plain HTTP (trusted LAN operators may opt in).
	CookieSecure bool
	// TrustForwardedProto honors X-Forwarded-Proto: https for the
	// Secure flag. Enable only behind your own TLS proxy (#13).
	TrustForwardedProto bool
}

type Server struct {
	cfg            Config
	adminTokenHash [32]byte
	limiter        *limiter
	authLimiter    *limiter
	extSyncMu      sync.Mutex
	lastExtSyncTS  map[string]int64
	mux            *http.ServeMux
	notifyChannels []notify.Channel
	dummyHash      string
}

func New(cfg Config) (*Server, error) {
	if cfg.Store == nil {
		return nil, errors.New("server: store is required")
	}
	if len(cfg.AdminToken) < minAdminTokenChars {
		return nil, fmt.Errorf("server: admin token must be at least %d characters", minAdminTokenChars)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if cfg.MaxBodyBytes <= 0 {
		cfg.MaxBodyBytes = defaultMaxBodyBytes
	}
	if cfg.EnrollmentTTL <= 0 {
		cfg.EnrollmentTTL = defaultEnrollmentTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	s := &Server{
		cfg:            cfg,
		limiter:        newLimiter(cfg.Now),
		authLimiter:    newAuthLimiter(cfg.Now),
		lastExtSyncTS:  make(map[string]int64),
		notifyChannels: cfg.NotifyChannels,
		dummyHash:      dummyPasswordHash(),
	}
	s.adminTokenHash = sha256.Sum256([]byte(cfg.AdminToken))
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("POST /api/v1/enroll", s.handleEnroll)
	s.mux.HandleFunc("POST /api/v1/ingest", s.handleIngest)
	s.mux.HandleFunc("PUT /api/v1/agent/extensions", s.handleSyncExtensions)
	s.mux.Handle("POST /api/v1/admin/enrollments", s.adminOnly(http.HandlerFunc(s.handleCreateEnrollment)))
	s.mux.Handle("GET /api/v1/admin/devices", s.adminOnly(http.HandlerFunc(s.handleListDevices)))
	s.mux.Handle("POST /api/v1/admin/devices/{id}/revoke", s.adminOnly(http.HandlerFunc(s.handleRevokeDevice)))
	s.mux.Handle("PUT /api/v1/admin/devices/{id}/class", s.adminOnly(http.HandlerFunc(s.handlePutDeviceClass)))
	s.mux.Handle("PUT /api/v1/admin/devices/{id}/widgets", s.adminOnly(http.HandlerFunc(s.handlePutDeviceWidgets)))
	s.mux.Handle("DELETE /api/v1/admin/devices/{id}/widgets", s.adminOnly(http.HandlerFunc(s.handleDeleteDeviceWidgets)))
	s.mux.Handle("GET /api/v1/admin/settings", s.adminOnly(http.HandlerFunc(s.handleGetSettings)))
	s.mux.Handle("PUT /api/v1/admin/settings", s.adminOnly(http.HandlerFunc(s.handlePutSettings)))
	s.mux.Handle("GET /api/v1/devices", s.viewerOrAdmin(http.HandlerFunc(s.handleReadDevices)))
	s.mux.Handle("GET /api/v1/devices/{id}", s.viewerOrAdmin(http.HandlerFunc(s.handleReadDevice)))
	s.mux.Handle("GET /api/v1/devices/{id}/reports", s.viewerOrAdmin(http.HandlerFunc(s.handleReadReports)))
	s.mux.Handle("GET /api/v1/devices/{id}/timeline", s.viewerOrAdmin(http.HandlerFunc(s.handleReadTimeline)))
	s.mux.Handle("GET /api/v1/devices/{id}/extensions", s.viewerOrAdmin(http.HandlerFunc(s.handleReadDeviceExtensions)))
	s.mux.Handle("GET /api/v1/devices/{id}/widgets", s.viewerOrAdmin(http.HandlerFunc(s.handleReadDeviceWidgets)))
	s.mux.Handle("GET /api/v1/viewer/config", s.viewerOrAdmin(http.HandlerFunc(s.handleViewerConfig)))
	s.mux.Handle("GET /api/v1/alert-rules", s.adminOnly(http.HandlerFunc(s.handleListRules)))
	s.mux.Handle("POST /api/v1/alert-rules", s.adminOnly(http.HandlerFunc(s.handleCreateRule)))
	s.mux.Handle("PUT /api/v1/alert-rules/{id}", s.adminOnly(http.HandlerFunc(s.handleUpdateRule)))
	s.mux.Handle("DELETE /api/v1/alert-rules/{id}", s.adminOnly(http.HandlerFunc(s.handleDeleteRule)))
	s.mux.Handle("GET /api/v1/incidents", s.viewerOrAdmin(http.HandlerFunc(s.handleListIncidents)))
	s.mux.Handle("GET /api/v1/incidents/{id}", s.viewerOrAdmin(http.HandlerFunc(s.handleGetIncident)))
	s.mux.Handle("POST /api/v1/incidents/{id}/ack", s.adminOnly(http.HandlerFunc(s.handleAckIncident)))
	s.mux.Handle("POST /api/v1/incidents/{id}/snooze", s.adminOnly(http.HandlerFunc(s.handleSnoozeIncident)))
	s.mux.Handle("POST /api/v1/incidents/{id}/silence", s.adminOnly(http.HandlerFunc(s.handleSilenceIncident)))
	s.mux.Handle("GET /api/v1/notify/channels", s.adminOnly(http.HandlerFunc(s.handleListNotifyChannels)))
	s.mux.Handle("POST /api/v1/notify/channels/{type}/test", s.adminOnly(http.HandlerFunc(s.handleTestNotifyChannel)))
	s.mux.Handle("GET /api/v1/admin/report-settings", s.adminOnly(http.HandlerFunc(s.handleGetReportSettings)))
	s.mux.Handle("PUT /api/v1/admin/report-settings", s.adminOnly(http.HandlerFunc(s.handlePutReportSettings)))
	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.handleSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	s.mux.HandleFunc("GET /api/v1/auth/me", s.handleMe)
	s.mux.Handle("POST /api/v1/auth/password", s.requireRequestHeader(http.HandlerFunc(s.handlePasswordChange)))
	s.mux.Handle("/", webui.Handler())
	return s, nil
}

func (s *Server) Handler() http.Handler {
	return s.securityHeaders(s.mux)
}

// PlaintextAllowed reports whether serving HTTP (no TLS) on listenAddr
// is acceptable: loopback always; anything else only with opt-in.
func PlaintextAllowed(listenAddr string, allowInsecureOptIn bool) bool {
	if allowInsecureOptIn {
		return true
	}
	host, _, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.TLS != nil {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// requireRequestHeader enforces the X-CoreView-Request CSRF header on
// session-authenticated mutations not wrapped by adminOnly (logout and
// password change). Pre-auth endpoints (setup, login) hold no ambient
// credential yet and stay unwrapped; the dashboard sends the header on
// every request regardless.
func (s *Server) requireRequestHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead &&
			r.Header.Get("X-CoreView-Request") != "1" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// adminOnly accepts either the bearer service token (scripts/API)
// or an admin-scoped browser session cookie (#13). Session-authenticated
// mutations additionally require X-CoreView-Request: 1 as a CSRF
// defense-in-depth header (bearer requests are exempt: they are
// not ambient browser credentials). Viewer sessions receive 403.
func (s *Server) adminOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow("admin:"+remoteIP(r), adminRatePerMinute, time.Minute) {
			writeError(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		if s.bearerValid(r) {
			next.ServeHTTP(w, r)
			return
		}
		if su, ok := s.sessionPrincipal(r); ok {
			if su.Session.Scope != store.SessionScopeAdmin {
				writeError(w, http.StatusForbidden, "admin access required")
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead &&
				r.Header.Get("X-CoreView-Request") != "1" {
				writeError(w, http.StatusForbidden, "forbidden")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if _, _, ok := s.viewerBearerPrincipal(r); ok {
			writeError(w, http.StatusForbidden, "admin access required")
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized")
	})
}

// viewerOrAdmin guards read-only monitoring endpoints: GET/HEAD only,
// accessible to the service bearer token, viewer bearer sessions, or
// browser session cookies.
func (s *Server) viewerOrAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow("admin:"+remoteIP(r), adminRatePerMinute, time.Minute) {
			writeError(w, http.StatusTooManyRequests, "rate limited")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if s.bearerValid(r) {
			next.ServeHTTP(w, r)
			return
		}
		if _, _, ok := s.viewerBearerPrincipal(r); ok {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := s.sessionPrincipal(r); ok {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeError(w, http.StatusUnauthorized, "unauthorized")
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if !s.authLimiter.allow("enroll:"+remoteIP(r), enrollRatePerMinute, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var req protocol.EnrollRequest
	if !decodeStrict(w, r, &req, 16*1024) {
		return
	}
	name := strings.TrimSpace(req.DeviceName)
	if name == "" || len(name) > protocol.MaxDeviceNameLength || req.Code == "" || len(req.Code) > 256 || hasControlChars(name) {
		writeError(w, http.StatusBadRequest, "invalid enrollment request")
		return
	}
	pub, err := protocol.DecodePublicKey(req.PublicKeyB64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid public key")
		return
	}
	sig, err := base64.StdEncoding.DecodeString(req.SignatureB64)
	if err != nil || !ed25519.Verify(pub, protocol.CanonicalEnrollMessage(req.Code, name, req.PublicKeyB64), sig) {
		writeError(w, http.StatusUnauthorized, "invalid enrollment")
		return
	}
	deviceClass := strings.TrimSpace(req.DeviceClass)
	if deviceClass != "" && !store.ValidDeviceClass(deviceClass) {
		writeError(w, http.StatusBadRequest, "invalid device class")
		return
	}
	dev, err := s.cfg.Store.RedeemEnrollmentWithClass(
		protocol.HashSecret(req.Code), name, req.PublicKeyB64, protocol.Fingerprint(pub), deviceClass)
	switch {
	case errors.Is(err, store.ErrInvalidDeviceClass):
		writeError(w, http.StatusBadRequest, "invalid device class")
		return
	case errors.Is(err, store.ErrEnrollmentBad):
		writeError(w, http.StatusUnauthorized, "invalid enrollment")
		return
	case errors.Is(err, store.ErrDuplicateKey):
		writeError(w, http.StatusConflict, "device already enrolled")
		return
	case err != nil:
		s.cfg.Logger.Error("enroll redeem failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	interval, err := s.cfg.Store.GetInterval()
	if err != nil {
		s.cfg.Logger.Error("get interval failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.cfg.Logger.Info("device enrolled", "device_id", dev.ID, "fingerprint", dev.Fingerprint, "device_class", dev.DeviceClass)
	writeJSON(w, http.StatusCreated, protocol.EnrollResponse{
		DeviceID: dev.ID, Fingerprint: dev.Fingerprint, IntervalSeconds: interval, DeviceClass: dev.DeviceClass,
	})
}

// recordIngestEvent stores a CONTRACT.md ingest event on a
// best-effort basis: failing to record never changes the response
// already determined for the request. Repeated identical rejection
// reasons are debounced to prevent SQLite write flooding.
func (s *Server) recordIngestEvent(deviceID, typ, reason string, data map[string]any) {
	if !s.limiter.allow("ingest-ev:"+deviceID+":"+typ+":"+reason, 1, time.Minute) {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	if reason != "" {
		data["reason"] = reason
	}
	ev := store.Event{DeviceID: deviceID, Type: typ, At: s.cfg.Now().UTC(), Data: data}
	if _, err := s.cfg.Store.RecordEvent(ev); err != nil {
		s.cfg.Logger.Error("record ingest event failed", "device_id", deviceID, "type", typ, "err", err)
	}
}

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow("ingest-ip:"+remoteIP(r), ingestRatePerMinute, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	deviceID := r.Header.Get(protocol.HeaderDeviceID)
	tsRaw := r.Header.Get(protocol.HeaderTimestamp)
	sigHex := r.Header.Get(protocol.HeaderSignature)
	if deviceID == "" || tsRaw == "" || sigHex == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	tsNano, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	dev, err := s.cfg.Store.GetDevice(deviceID)
	if err != nil || dev.RevokedAt != nil {
		if err == nil && dev.RevokedAt != nil {
			s.recordIngestEvent(deviceID, "ingest_rejected", "device_revoked", nil)
		}
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.recordIngestEvent(deviceID, "ingest_rejected", "request_too_large", nil)
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		s.recordIngestEvent(deviceID, "ingest_rejected", "invalid_report", nil)
		writeError(w, http.StatusBadRequest, "invalid report")
		return
	}
	pub, err := protocol.DecodePublicKey(dev.PublicKeyB64)
	if err != nil {
		s.cfg.Logger.Error("stored public key invalid", "device_id", deviceID)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := protocol.VerifyIngest(pub, deviceID, tsNano, body, sigHex, s.cfg.Now()); err != nil {
		reason := "bad_signature"
		if errors.Is(err, protocol.ErrStaleTimestamp) {
			reason = "stale_timestamp"
		}
		s.recordIngestEvent(deviceID, "ingest_rejected", reason, nil)
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !s.limiter.allow("ingest:"+deviceID, ingestRatePerMinute, time.Minute) {
		s.recordIngestEvent(deviceID, "ingest_rejected", "rate_limited", nil)
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	var rep protocol.Report
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rep); err != nil {
		s.recordIngestEvent(deviceID, "ingest_rejected", "invalid_report", nil)
		writeError(w, http.StatusBadRequest, "invalid report")
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		s.recordIngestEvent(deviceID, "ingest_rejected", "invalid_report", nil)
		writeError(w, http.StatusBadRequest, "invalid report")
		return
	}
	if err := protocol.ValidateReport(rep); err != nil {
		s.recordIngestEvent(deviceID, "ingest_rejected", "invalid_report", nil)
		writeError(w, http.StatusBadRequest, "invalid report")
		return
	}
	now := s.cfg.Now().UTC()
	duplicate, err := s.cfg.Store.InsertReport(deviceID, rep, now)
	if err != nil {
		s.cfg.Logger.Error("insert report failed", "device_id", deviceID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if duplicate {
		s.recordIngestEvent(deviceID, "report_duplicate", "", map[string]any{
			"seq":            float64(rep.Seq),
			"boot_id":        rep.BootID,
			"agent_start_id": rep.AgentStartID,
		})
	}
	interval, err := s.cfg.Store.GetInterval()
	if err != nil {
		s.cfg.Logger.Error("get interval failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	storedExtHash, err := s.cfg.Store.GetDeviceExtensionsHash(deviceID)
	if err != nil {
		s.cfg.Logger.Error("get device extensions hash failed", "device_id", deviceID, "err", err)
	}
	writeJSON(w, http.StatusOK, protocol.Ack{
		Accepted: true, Duplicate: duplicate,
		IntervalSeconds: interval, ServerTime: now,
		SyncExtensions: err == nil && rep.ExtensionsHash != storedExtHash,
	})
}

func (s *Server) handleCreateEnrollment(w http.ResponseWriter, r *http.Request) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		s.cfg.Logger.Error("random generation failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	code := hex.EncodeToString(raw)
	id, expiresAt, err := s.cfg.Store.CreateEnrollment(
		protocol.HashSecret(code), s.cfg.EnrollmentTTL)
	if err != nil {
		s.cfg.Logger.Error("create enrollment failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.cfg.Logger.Info("enrollment code created", "enrollment_id", id)
	writeJSON(w, http.StatusCreated, map[string]any{
		"code": code, "expires_at": expiresAt,
	})
}

type deviceView struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Fingerprint string     `json:"fingerprint"`
	CreatedAt   time.Time  `json:"created_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	LastSeenAt  *time.Time `json:"last_seen_at,omitempty"`
}

func (s *Server) handleListDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := s.cfg.Store.ListDevices()
	if err != nil {
		s.cfg.Logger.Error("list devices failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	views := make([]deviceView, 0, len(devices))
	for _, d := range devices {
		views = append(views, deviceView{
			ID: d.ID, Name: d.Name, Fingerprint: d.Fingerprint,
			CreatedAt: d.CreatedAt, RevokedAt: d.RevokedAt, LastSeenAt: d.LastSeenAt,
		})
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleRevokeDevice(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.RevokeDevice(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.cfg.Logger.Error("revoke device failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.cfg.Logger.Info("device revoked", "device_id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Server) handlePutDeviceClass(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		DeviceClass string `json:"device_class"`
	}
	if !decodeStrict(w, r, &req, 4*1024) {
		return
	}
	if err := s.cfg.Store.SetDeviceClass(id, req.DeviceClass); err != nil {
		if errors.Is(err, store.ErrInvalidDeviceClass) {
			writeError(w, http.StatusBadRequest, "invalid device class")
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.cfg.Logger.Error("set device class failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	s.cfg.Logger.Info("device class updated", "device_id", id, "device_class", req.DeviceClass)
	writeJSON(w, http.StatusOK, map[string]string{
		"id":           id,
		"device_class": req.DeviceClass,
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	interval, err := s.cfg.Store.GetInterval()
	if err != nil {
		s.cfg.Logger.Error("get interval failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, protocol.Settings{ReportIntervalSeconds: interval})
}

func (s *Server) handleViewerConfig(w http.ResponseWriter, r *http.Request) {
	s.handleGetSettings(w, r)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var st protocol.Settings
	if !decodeStrict(w, r, &st, 4*1024) {
		return
	}
	if err := protocol.ValidateSettings(st); err != nil {
		writeError(w, http.StatusBadRequest, "invalid settings")
		return
	}
	if err := s.cfg.Store.SetInterval(st.ReportIntervalSeconds); err != nil {
		s.cfg.Logger.Error("set interval failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func decodeStrict(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid json")
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	if !ip.IsLoopback() {
		return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
	}
	return host
}

// limiter is a minimal fixed-window in-process rate limiter.
// It is intentionally simple: per-IP/per-device abuse caps for a
// small self-hosted deployment, not a distributed limiter.
const (
	maxLimiterEntries = 10000
	sweepInterval     = 10 * time.Second
)

type limiter struct {
	mu         sync.Mutex
	hits       map[string]windowHit
	now        func() time.Time
	failClosed bool
	lastSweep  time.Time
}

type windowHit struct {
	start     time.Time
	expiresAt time.Time
	count     int
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{hits: make(map[string]windowHit), now: now}
}

func newAuthLimiter(now func() time.Time) *limiter {
	return &limiter{hits: make(map[string]windowHit), now: now, failClosed: true}
}

func (l *limiter) sweepExpiredLocked(now time.Time) {
	for k, h := range l.hits {
		if !now.Before(h.expiresAt) {
			delete(l.hits, k)
		}
	}
	l.lastSweep = now
}

func (l *limiter) sweepLocked(now time.Time) {
	l.sweepExpiredLocked(now)
	if l.failClosed {
		return
	}
	for len(l.hits) >= maxLimiterEntries {
		var oldestKey string
		var oldestStart time.Time
		first := true
		for k, h := range l.hits {
			if first || h.start.Before(oldestStart) {
				oldestKey = k
				oldestStart = h.start
				first = false
			}
		}
		if !first {
			delete(l.hits, oldestKey)
		} else {
			break
		}
	}
}

func (l *limiter) allow(key string, limit int, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	h, ok := l.hits[key]
	if !ok || !now.Before(h.expiresAt) {
		if !ok {
			if len(l.hits) >= maxLimiterEntries || (len(l.hits) >= 1024 && now.Sub(l.lastSweep) >= sweepInterval) {
				l.sweepLocked(now)
			}
			if l.failClosed && len(l.hits) >= maxLimiterEntries {
				return false
			}
		}
		l.hits[key] = windowHit{start: now, expiresAt: now.Add(window), count: 1}
		return true
	}
	if h.count >= limit {
		return false
	}
	h.count++
	l.hits[key] = h
	return true
}
