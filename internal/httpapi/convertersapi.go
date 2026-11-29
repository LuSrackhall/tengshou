package httpapi

import (
	"net/http"
	"strings"

	"github.com/LuSrackhall/tengshou/internal/doctopdf"
)

// This file exposes the docx→PDF converter choice (te-yyv8d): the availability
// list plus the resolved effective converter and the system default .docx
// program. GET /converters is the read surface used by the template import
// dialog and the settings page; the settings route persists the choice.

// converterSelectionPayload is the shared response body for GET /converters
// and GET/PUT/POST /settings/converter.
func converterSelectionPayload(sel doctopdf.Selection) map[string]any {
	available := make([]string, 0, len(sel.Available))
	for _, item := range sel.Available {
		if item.Available {
			available = append(available, item.Name)
		}
	}
	return map[string]any{
		"items":              sel.Available,
		"available":          available,
		"default_app":        sel.DefaultApp,
		"configured":         sel.Configured,
		"effective":          sel.Effective,
		"effective_label":    sel.EffectiveLabel,
		"source":             sel.Source,
		"selection_required": sel.SelectionRequired,
		"message":            sel.Message,
	}
}

// handleAppConverterSettings reports the persisted mode and the current
// effective converter (with the system default program for context).
func (s *Server) handleAppConverterSettings(w http.ResponseWriter, r *http.Request) {
	if s.opts.Settings == nil {
		writeError(w, http.StatusServiceUnavailable, "settings_unavailable", "设置不可用，无法读取转换器设置")
		return
	}
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, converterSelectionPayload(svc.ConverterSelection()))
}

type converterSettingsInput struct {
	Mode *string `json:"mode"`
}

// handleAppUpdateConverterSettings persists auto / word / wps / libreoffice.
// Mutating requests stay loopback-only and carry X-Tengshou-App through the
// app guard, exactly like the MCP and archive-reuse switches; agents cannot
// flip it.
func (s *Server) handleAppUpdateConverterSettings(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(HeaderMCP) == "1" {
		writeError(w, http.StatusForbidden, "settings_ui_only", "转换器设置只能由本机界面修改")
		return
	}
	if s.opts.Settings == nil {
		writeError(w, http.StatusServiceUnavailable, "settings_unavailable", "设置不可用，无法保存转换器设置")
		return
	}
	svc, ok := s.appService(w)
	if !ok {
		return
	}
	var in converterSettingsInput
	if !s.readAppJSON(w, r, &in) {
		return
	}
	if in.Mode == nil || strings.TrimSpace(*in.Mode) == "" {
		writeError(w, http.StatusBadRequest, "invalid_settings", "缺少 mode（auto / word / wps / libreoffice）")
		return
	}
	if _, valid := doctopdf.NormalizeMode(*in.Mode); !valid {
		writeError(w, http.StatusBadRequest, "invalid_settings", "转换器设置必须是 auto / word / wps / libreoffice")
		return
	}
	if err := s.opts.Settings.SetConverterMode(*in.Mode); err != nil {
		s.internalError(w, "save converter settings", err)
		return
	}
	writeJSON(w, http.StatusOK, converterSelectionPayload(svc.ConverterSelection()))
}
