package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	appsDir := t.TempDir()
	dir := filepath.Join(appsDir, "demo")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ocp.json", `{"id":"demo","name":"Demo","version":"1.2.3","description":"Demo app","entry":"index.html","mimes":["text/plain"],"icon":"icon.svg"}`)
	write("index.html", "<html>demo</html>")
	write("assets/app.js", "console.log(1)")
	write("assets/style.css", "body{}")
	write(".ocp-release", "release:v1.2.3\n")
	srv := New(appsDir, "/ocp", "test-version", nil)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts, appsDir
}

func get(t *testing.T, url string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func TestHealth(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, body := get(t, ts.URL+"/ocp/api/healthz", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d body=%s", resp.StatusCode, body)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["status"] != "ok" || payload["version"] != "test-version" {
		t.Fatalf("payload = %v", payload)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Errorf("content-type = %q", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("nosniff missing")
	}
}

func TestAppsAPI(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, body := get(t, ts.URL+"/ocp/api/apps", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var payload struct {
		Apps []struct {
			ID      string   `json:"id"`
			Name    string   `json:"name"`
			Version string   `json:"version"`
			Kind    string   `json:"kind"`
			URL     string   `json:"url"`
			Release string   `json:"release"`
			Mimes   []string `json:"mimes"`
		} `json:"apps"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Apps) != 1 {
		t.Fatalf("apps = %+v", payload.Apps)
	}
	app := payload.Apps[0]
	if app.ID != "demo" || app.Name != "Demo" || app.Version != "1.2.3" || app.Kind != "tool" {
		t.Errorf("app = %+v", app)
	}
	if app.URL != "/ocp/apps/demo/" || app.Release != "release:v1.2.3" {
		t.Errorf("app url/release = %+v", app)
	}
	if len(app.Mimes) != 1 || app.Mimes[0] != "text/plain" {
		t.Errorf("mimes = %v", app.Mimes)
	}

	resp, body = get(t, ts.URL+"/ocp/api/apps/demo", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("single status = %d", resp.StatusCode)
	}
	var single struct {
		App struct {
			ID string `json:"id"`
		} `json:"app"`
	}
	if err := json.Unmarshal([]byte(body), &single); err != nil {
		t.Fatal(err)
	}
	if single.App.ID != "demo" {
		t.Errorf("single = %+v", single)
	}

	resp, _ = get(t, ts.URL+"/ocp/api/apps/nope", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown app status = %d", resp.StatusCode)
	}
}

func TestAppsAPIError(t *testing.T) {
	appsDir := t.TempDir()
	dir := filepath.Join(appsDir, "bad")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ocp.json"), []byte(`{"id":"wrong","name":"X","version":"1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(appsDir, "/ocp", "v", nil).Handler())
	t.Cleanup(ts.Close)
	resp, _ := get(t, ts.URL+"/ocp/api/apps", nil)
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestStaticServing(t *testing.T) {
	ts, _ := newTestServer(t)

	resp, body := get(t, ts.URL+"/ocp/apps/demo/", nil)
	if resp.StatusCode != http.StatusOK || body != "<html>demo</html>" {
		t.Fatalf("index status=%d body=%q", resp.StatusCode, body)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Errorf("index content-type = %q", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("index cache-control = %q", resp.Header.Get("Cache-Control"))
	}

	resp, _ = get(t, ts.URL+"/ocp/apps/demo", nil)
	if resp.StatusCode != http.StatusMovedPermanently {
		t.Errorf("no-slash status = %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/ocp/apps/demo/" {
		t.Errorf("no-slash location = %q", loc)
	}

	resp, body = get(t, ts.URL+"/ocp/apps/demo/assets/app.js", nil)
	if resp.StatusCode != http.StatusOK || body != "console.log(1)" {
		t.Fatalf("asset status=%d body=%q", resp.StatusCode, body)
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") {
		t.Errorf("js content-type = %q", resp.Header.Get("Content-Type"))
	}
	if !strings.Contains(resp.Header.Get("Cache-Control"), "max-age=") {
		t.Errorf("asset cache-control = %q", resp.Header.Get("Cache-Control"))
	}

	resp, body = get(t, ts.URL+"/ocp/apps/demo/some/route", map[string]string{"Accept": "text/html"})
	if resp.StatusCode != http.StatusOK || body != "<html>demo</html>" {
		t.Fatalf("spa fallback status=%d body=%q", resp.StatusCode, body)
	}

	resp, _ = get(t, ts.URL+"/ocp/apps/demo/some/route", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("no-accept fallback status = %d", resp.StatusCode)
	}

	resp, _ = get(t, ts.URL+"/ocp/apps/demo/missing.js", map[string]string{"Accept": "text/html"})
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing asset status = %d", resp.StatusCode)
	}

	resp, _ = get(t, ts.URL+"/ocp/apps/demo/.ocp-release", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("dotfile status = %d", resp.StatusCode)
	}

	resp, _ = get(t, ts.URL+"/ocp/apps/unknown/", nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown app static status = %d", resp.StatusCode)
	}
}

func TestStaticTraversal(t *testing.T) {
	ts, appsDir := newTestServer(t)
	if err := os.WriteFile(filepath.Join(appsDir, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		"/ocp/apps/demo/%2e%2e/secret.txt",
		"/ocp/apps/demo/..%2fsecret.txt",
		"/ocp/apps/demo/assets/%2e%2e/%2e%2e/secret.txt",
		"/ocp/apps/demo/%2e%2e/ocp.json",
	}
	for _, p := range paths {
		resp, body := get(t, ts.URL+p, nil)
		if resp.StatusCode == http.StatusOK && strings.Contains(body, "secret") {
			t.Errorf("path %s leaked body %q", p, body)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Post(ts.URL+"/ocp/api/apps", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("post status = %d", resp.StatusCode)
	}
}

func TestNormalizeBasePath(t *testing.T) {
	cases := map[string]string{
		"":      "/ocp",
		"/":     "/ocp",
		"ocp":   "/ocp",
		"/ocp/": "/ocp",
		"/x/y/": "/x/y",
	}
	for in, want := range cases {
		if got := NormalizeBasePath(in); got != want {
			t.Errorf("NormalizeBasePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCustomBasePath(t *testing.T) {
	appsDir := t.TempDir()
	ts := httptest.NewServer(New(appsDir, "apps-base", "v", nil).Handler())
	t.Cleanup(ts.Close)
	resp, _ := get(t, ts.URL+"/apps-base/api/healthz", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
