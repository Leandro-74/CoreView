package server

import (
	"context"
	"net/http"
	"time"

	"coreview/internal/notify"
	"coreview/internal/store"
)

// Notify channel status/test API (#11). Secrets never appear here:
// only channel types and health meta-state (last success/error).

type channelView struct {
	Type          string     `json:"type"`
	LastSuccessAt *time.Time `json:"last_success_at,omitempty"`
	LastError     string     `json:"last_error,omitempty"`
}

func (s *Server) handleListNotifyChannels(w http.ResponseWriter, r *http.Request) {
	health, err := s.cfg.Store.ListChannelHealth()
	if err != nil {
		s.cfg.Logger.Error("list channel health failed", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	byType := map[string]store.ChannelHealth{}
	for _, h := range health {
		byType[h.Channel] = h
	}
	views := make([]channelView, 0, len(s.notifyChannels))
	seen := map[string]bool{}
	for _, ch := range s.notifyChannels {
		typ := ch.Type()
		if seen[typ] {
			continue
		}
		seen[typ] = true
		view := channelView{Type: typ}
		if h, ok := byType[typ]; ok {
			view.LastSuccessAt = h.LastSuccessAt
			view.LastError = h.LastError
		}
		views = append(views, view)
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) handleTestNotifyChannel(w http.ResponseWriter, r *http.Request) {
	typ := r.PathValue("type")
	var target notify.Channel
	for _, ch := range s.notifyChannels {
		if ch.Type() == typ {
			target = ch
			break
		}
	}
	if target == nil {
		writeError(w, http.StatusNotFound, "channel not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	at := s.cfg.Now().UTC()
	if err := target.Test(ctx); err != nil {
		_ = s.cfg.Store.RecordChannelError(typ, err.Error(), at)
		s.cfg.Logger.Error("notify channel test failed", "channel", typ, "err", err)
		writeError(w, http.StatusBadGateway, "notify test failed")
		return
	}
	if err := s.cfg.Store.RecordChannelSuccess(typ, at); err != nil {
		s.cfg.Logger.Error("record channel health failed", "channel", typ, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": typ})
}
