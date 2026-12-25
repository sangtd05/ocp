package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/sangtd05/ocp/internal/registry"
	"github.com/sangtd05/ocp/internal/updater"
)

const (
	updateStatusUntracked = "untracked"
	updateStatusAvailable = "available"
	updateStatusUpToDate  = "up-to-date"
	updateStatusLocal     = "local"
	updateStatusError     = "error"
)

type updateCheckApp struct {
	registry.App
	Source          string `json:"source,omitempty"`
	LatestTag       string `json:"latest_tag,omitempty"`
	UpdateAvailable bool   `json:"update_available"`
	UpdateStatus    string `json:"update_status"`
	UpdateError     string `json:"update_error,omitempty"`
}

type updateApplyRequest struct {
	IDs   []string `json:"ids"`
	All   bool     `json:"all"`
	Force bool     `json:"force"`
}

type updateApplyResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	From   string `json:"from,omitempty"`
	Tag    string `json:"tag,omitempty"`
	Error  string `json:"error,omitempty"`
}

func requireRemoteUser(w http.ResponseWriter, r *http.Request) bool {
	if strings.TrimSpace(r.Header.Get("X-Remote-User")) == "" {
		writeError(w, http.StatusForbidden, "authentication required")
		return false
	}
	return true
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if !requireRemoteUser(w, r) {
		return
	}
	if s.Updater == nil || strings.TrimSpace(s.SourcesPath) == "" {
		writeError(w, http.StatusServiceUnavailable, "updater not configured")
		return
	}
	apps, err := registry.Scan(s.AppsDir, s.BasePath)
	if err != nil {
		s.Logger.Error("registry scan failed", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sources, err := updater.CollectSources(s.SourcesPath, s.AppsDir)
	if err != nil {
		s.Logger.Error("load sources failed", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sourceByID := make(map[string]updater.Source, len(sources))
	for _, src := range sources {
		sourceByID[src.ID] = src
	}
	out := make([]updateCheckApp, 0, len(apps))
	for _, app := range apps {
		item := updateCheckApp{App: app, UpdateStatus: updateStatusUntracked}
		src, ok := sourceByID[app.ID]
		if ok {
			item.Source = src.Repo
			res, err := s.Updater.UpdateApp(r.Context(), src, updater.Options{DryRun: true})
			if err != nil {
				item.UpdateStatus = updateStatusError
				item.UpdateError = err.Error()
			} else {
				item.LatestTag = res.Tag
				switch res.Status {
				case updater.StatusDryRun:
					item.UpdateStatus = updateStatusAvailable
					item.UpdateAvailable = true
				case updater.StatusUpToDate:
					item.UpdateStatus = updateStatusUpToDate
				case updater.StatusSkippedLocal:
					item.UpdateStatus = updateStatusLocal
				default:
					item.UpdateStatus = res.Status
				}
			}
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": out})
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if !requireRemoteUser(w, r) {
		return
	}
	if s.Updater == nil || strings.TrimSpace(s.SourcesPath) == "" {
		writeError(w, http.StatusServiceUnavailable, "updater not configured")
		return
	}
	if !s.updateMu.TryLock() {
		writeError(w, http.StatusConflict, "update already in progress")
		return
	}
	defer s.updateMu.Unlock()
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var req updateApplyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sources, err := updater.CollectSources(s.SourcesPath, s.AppsDir)
	if err != nil {
		s.Logger.Error("load sources failed", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	sourceByID := make(map[string]updater.Source, len(sources))
	for _, src := range sources {
		sourceByID[src.ID] = src
	}
	ids := req.IDs
	if req.All && len(ids) == 0 {
		apps, err := registry.Scan(s.AppsDir, s.BasePath)
		if err != nil {
			s.Logger.Error("registry scan failed", "error", err)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		for _, app := range apps {
			if _, ok := sourceByID[app.ID]; ok {
				ids = append(ids, app.ID)
			}
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "no apps selected")
		return
	}
	seen := make(map[string]bool, len(ids))
	results := make([]updateApplyResult, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		src, ok := sourceByID[id]
		if !ok {
			results = append(results, updateApplyResult{ID: id, Status: updateStatusError, Error: "no update source"})
			continue
		}
		res, err := s.Updater.UpdateApp(r.Context(), src, updater.Options{Force: req.Force})
		item := updateApplyResult{ID: id, Status: res.Status, From: res.From, Tag: res.Tag}
		if err != nil {
			item.Status = updateStatusError
			item.Error = err.Error()
		}
		results = append(results, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
