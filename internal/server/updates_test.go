package server

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sangtd05/ocp/internal/updater"
)

func makeTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func setupUpdateTest(t *testing.T) (*httptest.Server, string, string) {
	t.Helper()
	appsDir := t.TempDir()
	appDir := filepath.Join(appsDir, "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "ocp.json"), []byte(`{"id":"demo","name":"Demo","version":"1.0.0","entry":"index.html"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "index.html"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, ".ocp-release"), []byte("release:v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asset := makeTestZip(t, map[string]string{
		"demo/ocp.json":   `{"id":"demo","name":"Demo","version":"2.0.0","entry":"index.html"}`,
		"demo/index.html": "new",
	})
	sum := sha256.Sum256(asset)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/owner/demo/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tag_name":     "v2.0.0",
				"published_at": "2026-01-01T00:00:00Z",
				"assets": []map[string]any{{
					"name":                 "demo-2.0.0.zip",
					"browser_download_url": "http://" + r.Host + "/asset.zip",
					"digest":               digest,
				}},
			}})
		case r.URL.Path == "/asset.zip":
			_, _ = w.Write(asset)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(github.Close)
	sourcesPath := filepath.Join(t.TempDir(), "sources.conf")
	if err := os.WriteFile(sourcesPath, []byte("demo|owner/demo|^demo-[0-9.]+\\.zip$\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	u := updater.New(appsDir, filepath.Join(t.TempDir(), "backups"))
	u.APIBase = github.URL
	srv := New(appsDir, "/ocp", "test", nil)
	srv.Updater = u
	srv.SourcesPath = sourcesPath
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, appsDir, sourcesPath
}

func doJSON(t *testing.T, method, url, body string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(data)
}

func TestUpdateCheckAndApply(t *testing.T) {
	ts, appsDir, _ := setupUpdateTest(t)
	auth := map[string]string{"X-Remote-User": "admin"}
	resp, body := doJSON(t, http.MethodGet, ts.URL+"/ocp/api/updates/check", "", auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("check status = %d body=%s", resp.StatusCode, body)
	}
	var check struct {
		Apps []updateCheckApp `json:"apps"`
	}
	if err := json.Unmarshal([]byte(body), &check); err != nil {
		t.Fatal(err)
	}
	if len(check.Apps) != 1 {
		t.Fatalf("apps = %+v", check.Apps)
	}
	app := check.Apps[0]
	if app.ID != "demo" || app.Version != "1.0.0" || app.LatestTag != "v2.0.0" || app.UpdateStatus != "available" || !app.UpdateAvailable {
		t.Fatalf("check app = %+v", app)
	}

	resp, body = doJSON(t, http.MethodPost, ts.URL+"/ocp/api/updates/apply", `{"ids":["demo"]}`, auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply status = %d body=%s", resp.StatusCode, body)
	}
	var apply struct {
		Results []updateApplyResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(body), &apply); err != nil {
		t.Fatal(err)
	}
	if len(apply.Results) != 1 || apply.Results[0].Status != updater.StatusUpdated || apply.Results[0].Tag != "v2.0.0" {
		t.Fatalf("results = %+v", apply.Results)
	}
	manifestData, err := os.ReadFile(filepath.Join(appsDir, "demo", "ocp.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifestData), `"version":"2.0.0"`) {
		t.Fatalf("manifest = %s", manifestData)
	}
	stamp, err := os.ReadFile(filepath.Join(appsDir, "demo", ".ocp-release"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(stamp)) != "release:v2.0.0" {
		t.Fatalf("stamp = %q", stamp)
	}

	resp, body = doJSON(t, http.MethodGet, ts.URL+"/ocp/api/updates/check", "", auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second check status = %d body=%s", resp.StatusCode, body)
	}
	if err := json.Unmarshal([]byte(body), &check); err != nil {
		t.Fatal(err)
	}
	if check.Apps[0].UpdateStatus != "up-to-date" || check.Apps[0].UpdateAvailable {
		t.Fatalf("second check = %+v", check.Apps[0])
	}
}

func TestUpdateRequiresRemoteUser(t *testing.T) {
	ts, _, _ := setupUpdateTest(t)
	resp, _ := doJSON(t, http.MethodGet, ts.URL+"/ocp/api/updates/check", "", nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("check without user status = %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, http.MethodPost, ts.URL+"/ocp/api/updates/apply", `{"ids":["demo"]}`, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("apply without user status = %d", resp.StatusCode)
	}
}

func TestUpdateApplyAll(t *testing.T) {
	ts, _, _ := setupUpdateTest(t)
	auth := map[string]string{"X-Remote-User": "admin"}
	resp, body := doJSON(t, http.MethodPost, ts.URL+"/ocp/api/updates/apply", `{"all":true}`, auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("apply all status = %d body=%s", resp.StatusCode, body)
	}
	var apply struct {
		Results []updateApplyResult `json:"results"`
	}
	if err := json.Unmarshal([]byte(body), &apply); err != nil {
		t.Fatal(err)
	}
	if len(apply.Results) != 1 || apply.Results[0].Status != updater.StatusUpdated {
		t.Fatalf("results = %+v", apply.Results)
	}
}
