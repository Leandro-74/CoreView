package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"coreview/internal/protocol"
)

func (s *Server) handleSyncExtensions(w http.ResponseWriter, r *http.Request) {
	if !s.limiter.allow("extsync-ip:"+remoteIP(r), ingestRatePerMinute, time.Minute) {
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
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, s.cfg.MaxBodyBytes))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid extension sync payload")
		return
	}
	pub, err := protocol.DecodePublicKey(dev.PublicKeyB64)
	if err != nil {
		s.cfg.Logger.Error("stored public key invalid", "device_id", deviceID)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	if err := protocol.VerifyExtensionSync(pub, deviceID, tsNano, body, sigHex, s.cfg.Now()); err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !s.limiter.allow("extsync:"+deviceID, 30, time.Minute) {
		writeError(w, http.StatusTooManyRequests, "rate limited")
		return
	}
	s.extSyncMu.Lock()
	if prev, ok := s.lastExtSyncTS[deviceID]; ok && tsNano <= prev {
		s.extSyncMu.Unlock()
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	s.lastExtSyncTS[deviceID] = tsNano
	s.extSyncMu.Unlock()
	var req protocol.ExtensionSyncRequest
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid extension sync payload")
		return
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid extension sync payload")
		return
	}
	if err := protocol.ValidateExtensionSync(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hash := req.ManifestHash
	if hash == "" {
		hash, err = protocol.ComputeExtensionsHash(req.Extensions)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}
	}
	now := s.cfg.Now().UTC()
	if err := s.cfg.Store.SyncDeviceExtensions(deviceID, hash, req.Extensions, now); err != nil {
		s.cfg.Logger.Error("sync device extensions failed", "device_id", deviceID, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, protocol.ExtensionSyncResponse{
		Accepted:     true,
		ManifestHash: hash,
		Count:        len(req.Extensions),
	})
}

type deviceExtensionView struct {
	ID           string                     `json:"id"`
	ManifestHash string                     `json:"manifest_hash"`
	Active       bool                       `json:"active"`
	UpdatedAt    time.Time                  `json:"updated_at"`
	Manifest     protocol.ExtensionManifest `json:"manifest"`
}

func (s *Server) handleReadDeviceExtensions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.deviceExists(w, id) {
		return
	}
	rows, err := s.cfg.Store.ListDeviceExtensions(id, true)
	if err != nil {
		s.cfg.Logger.Error("list device extensions failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	out := make([]deviceExtensionView, 0, len(rows))
	for _, row := range rows {
		out = append(out, deviceExtensionView{
			ID:           row.ExtID,
			ManifestHash: row.ManifestHash,
			Active:       row.Active,
			UpdatedAt:    row.UpdatedAt,
			Manifest:     row.Manifest,
		})
	}
	writeJSON(w, http.StatusOK, out)
}
