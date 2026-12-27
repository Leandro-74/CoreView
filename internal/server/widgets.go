package server

import (
	"errors"
	"net/http"
	"strings"

	"coreview/internal/protocol"
	"coreview/internal/store"
)

type widgetCatalogItem struct {
	ID           string                      `json:"id"`
	Kind         string                      `json:"kind"`
	Title        string                      `json:"title,omitempty"`
	Description  string                      `json:"description,omitempty"`
	DefaultWidth int                         `json:"default_width"`
	Available    bool                        `json:"available"`
	Extension    *protocol.ExtensionManifest `json:"extension,omitempty"`
}

type deviceWidgetsView struct {
	Layout     []store.WidgetPlacement `json:"layout"`
	Customized bool                    `json:"customized"`
	Catalog    []widgetCatalogItem     `json:"catalog"`
}

type putDeviceWidgetsRequest struct {
	Layout []store.WidgetPlacement `json:"layout"`
}

func (s *Server) buildDeviceWidgetsView(deviceID string) (deviceWidgetsView, error) {
	dev, err := s.cfg.Store.GetDevice(deviceID)
	if err != nil {
		return deviceWidgetsView{}, err
	}
	var latest *protocol.Report
	if lr, err := s.cfg.Store.LatestReport(deviceID); err == nil {
		r := lr.Report
		latest = &r
	} else if !errors.Is(err, store.ErrNotFound) {
		return deviceWidgetsView{}, err
	}

	layout, customized, err := s.cfg.Store.GetDeviceWidgetLayout(deviceID)
	if err != nil {
		return deviceWidgetsView{}, err
	}
	if !customized {
		layout = store.DefaultWidgetLayout(dev, latest)
	}
	if layout == nil {
		layout = []store.WidgetPlacement{}
	}

	exts, err := s.cfg.Store.ListDeviceExtensions(deviceID, true)
	if err != nil {
		return deviceWidgetsView{}, err
	}
	extByID := make(map[string]store.StoredExtension, len(exts))
	for _, e := range exts {
		extByID[e.ExtID] = e
	}

	catalog := make([]widgetCatalogItem, 0, len(store.BuiltinWidgets)+len(exts))
	for _, b := range store.BuiltinWidgets {
		avail := true
		switch b.ID {
		case "builtin:gpu":
			avail = latest != nil && len(latest.GPUs) > 0
		case "builtin:battery":
			avail = (latest != nil && latest.BatteryPercent != nil) || strings.HasPrefix(dev.DeviceClass, "android_")
		case "builtin:load":
			avail = latest != nil && latest.LoadAvg1 != nil
		}
		catalog = append(catalog, widgetCatalogItem{
			ID:           b.ID,
			Kind:         "builtin",
			DefaultWidth: b.DefaultWidth,
			Available:    avail,
		})
	}
	for _, e := range exts {
		m := e.Manifest
		title := m.Widget.Title
		if title == "" {
			title = m.Name
		}
		w := m.Widget.DefaultWidth
		if w != 2 {
			w = 1
		}
		catalog = append(catalog, widgetCatalogItem{
			ID:           "ext:" + e.ExtID,
			Kind:         "extension",
			Title:        title,
			Description:  m.Description,
			DefaultWidth: w,
			Available:    true,
			Extension:    &m,
		})
	}
	// Preserve any custom layout references to currently inactive extensions
	// in catalog as unavailable so the UI can still show a clean placeholder.
	for _, p := range layout {
		if !strings.HasPrefix(p.ID, "ext:") {
			continue
		}
		extID := strings.TrimPrefix(p.ID, "ext:")
		if _, ok := extByID[extID]; ok {
			continue
		}
		catalog = append(catalog, widgetCatalogItem{
			ID:           p.ID,
			Kind:         "extension",
			Title:        extID,
			DefaultWidth: p.Width,
			Available:    false,
		})
	}

	return deviceWidgetsView{
		Layout:     layout,
		Customized: customized,
		Catalog:    catalog,
	}, nil
}

func (s *Server) handleReadDeviceWidgets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	view, err := s.buildDeviceWidgetsView(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "device not found")
		return
	}
	if err != nil {
		s.cfg.Logger.Error("read device widgets failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handlePutDeviceWidgets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req putDeviceWidgetsRequest
	if !decodeStrict(w, r, &req, 32*1024) {
		return
	}
	if req.Layout == nil {
		writeError(w, http.StatusBadRequest, "layout is required")
		return
	}
	if err := s.cfg.Store.SaveDeviceWidgetLayout(id, req.Layout, s.cfg.Now()); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "device not found")
		case errors.Is(err, store.ErrInvalidWidgetLayout):
			writeError(w, http.StatusBadRequest, "invalid widget layout")
		default:
			s.cfg.Logger.Error("save device widgets failed", "device_id", id, "err", err)
			writeError(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	view, err := s.buildDeviceWidgetsView(id)
	if err != nil {
		s.cfg.Logger.Error("rebuild device widgets view failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleDeleteDeviceWidgets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Store.DeleteDeviceWidgetLayout(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "device not found")
			return
		}
		s.cfg.Logger.Error("delete device widgets failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	view, err := s.buildDeviceWidgetsView(id)
	if err != nil {
		s.cfg.Logger.Error("rebuild device widgets view failed", "device_id", id, "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, view)
}
