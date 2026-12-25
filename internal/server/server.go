package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sangtd05/ocp/internal/manifest"
	"github.com/sangtd05/ocp/internal/registry"
	"github.com/sangtd05/ocp/internal/updater"
)

type Server struct {
	AppsDir     string
	BasePath    string
	Version     string
	Logger      *slog.Logger
	Updater     *updater.Updater
	SourcesPath string
	updateMu    sync.Mutex
}

func New(appsDir, basePath, version string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		AppsDir:  appsDir,
		BasePath: NormalizeBasePath(basePath),
		Version:  version,
		Logger:   logger,
	}
}

func NormalizeBasePath(basePath string) string {
	if basePath == "" || basePath == "/" {
		return "/ocp"
	}
	base := "/" + strings.Trim(basePath, "/")
	return base
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	b := s.BasePath
	mux.HandleFunc("GET "+b+"/api/healthz", s.handleHealth)
	mux.HandleFunc("GET "+b+"/api/apps", s.handleApps)
	mux.HandleFunc("GET "+b+"/api/apps/{id}", s.handleApp)
	mux.HandleFunc("GET "+b+"/api/updates/check", s.handleUpdateCheck)
	mux.HandleFunc("POST "+b+"/api/updates/apply", s.handleUpdateApply)
	mux.HandleFunc("GET "+b+"/apps/{id}", s.handleAppRedirect)
	mux.HandleFunc("GET "+b+"/apps/{id}/{path...}", s.handleStatic)
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
}

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	apps, err := registry.Scan(s.AppsDir, s.BasePath)
	if err != nil {
		s.Logger.Error("registry scan failed", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": apps})
}

func (s *Server) handleApp(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	app, ok, err := registry.Get(s.AppsDir, s.BasePath, id)
	if err != nil {
		s.Logger.Error("registry scan failed", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app": app})
}

func (s *Server) handleAppRedirect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	http.Redirect(w, r, s.BasePath+"/apps/"+id+"/", http.StatusMovedPermanently)
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sub := r.PathValue("path")
	if !manifest.ValidID(id) || strings.HasPrefix(id, ".") {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	appDir := filepath.Join(s.AppsDir, id)
	m, err := manifest.Load(appDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		s.Logger.Error("invalid app manifest", "app", id, "error", err)
		writeError(w, http.StatusInternalServerError, "invalid app manifest")
		return
	}
	if m.Kind != "tool" {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	rel, ok := cleanSubPath(sub)
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if sub == "" || strings.HasSuffix(sub, "/") {
		s.serveEntry(w, r, appDir, m)
		return
	}
	target := filepath.Join(appDir, filepath.FromSlash(rel))
	info, err := os.Stat(target)
	if err == nil && info.IsDir() {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusMovedPermanently)
		return
	}
	if err != nil {
		if wantsHTML(r) && !strings.Contains(path.Base(rel), ".") {
			s.serveEntry(w, r, appDir, m)
			return
		}
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.serveFile(w, r, target, rel)
}

func (s *Server) serveEntry(w http.ResponseWriter, r *http.Request, appDir string, m manifest.Manifest) {
	entry := filepath.Join(appDir, filepath.FromSlash(m.Entry))
	s.serveFile(w, r, entry, m.Entry)
}

func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, name, rel string) {
	f, err := os.Open(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Content-Type", contentTypeFor(name))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.EqualFold(filepath.Ext(name), ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func cleanSubPath(sub string) (string, bool) {
	if sub == "" {
		return "", true
	}
	if strings.Contains(sub, "\\") {
		return "", false
	}
	for _, seg := range strings.Split(sub, "/") {
		if seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return "", false
		}
	}
	clean := strings.TrimPrefix(path.Clean("/"+sub), "/")
	if clean == "." {
		clean = ""
	}
	return clean, true
}

func wantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func contentTypeFor(name string) string {
	ext := strings.ToLower(filepath.Ext(name))
	if ext == "" {
		return "application/octet-stream"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func init() {
	_ = mime.AddExtensionType(".mjs", "text/javascript")
	_ = mime.AddExtensionType(".wasm", "application/wasm")
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
	_ = mime.AddExtensionType(".json", "application/json")
	_ = mime.AddExtensionType(".svg", "image/svg+xml")
	_ = mime.AddExtensionType(".woff2", "font/woff2")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
