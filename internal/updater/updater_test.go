package updater

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/sangtd05/ocp/internal/manifest"
)

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

type fakeRelease struct {
	tag        string
	asset      string
	files      map[string]string
	rawZip     []byte
	published  string
	prerelease bool
	draft      bool
	noDigest   bool
	badDigest  bool
}

type apiAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type apiRelease struct {
	TagName     string     `json:"tag_name"`
	Draft       bool       `json:"draft"`
	Prerelease  bool       `json:"prerelease"`
	PublishedAt string     `json:"published_at"`
	Assets      []apiAsset `json:"assets"`
}

func makeZipBytes(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func newFakeGitHub(t *testing.T, repo string, releases []fakeRelease) *httptest.Server {
	t.Helper()
	assets := map[string][]byte{}
	meta := map[string]fakeRelease{}
	for _, rel := range releases {
		zipBytes := rel.rawZip
		if zipBytes == nil {
			zipBytes = makeZipBytes(t, rel.files)
		}
		key := rel.tag + "/" + rel.asset
		if rel.asset != "" {
			assets[key] = zipBytes
		}
		meta[key] = rel
	}
	var siteURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/"+repo+"/releases":
			out := make([]apiRelease, 0, len(releases))
			for _, rel := range releases {
				digest := ""
				if !rel.noDigest {
					sum := sha256.Sum256(assets[rel.tag+"/"+rel.asset])
					if rel.badDigest {
						other := sha256.Sum256([]byte("poison"))
						sum = other
					}
					digest = "sha256:" + hex.EncodeToString(sum[:])
				}
				out = append(out, apiRelease{
					TagName:     rel.tag,
					Draft:       rel.draft,
					Prerelease:  rel.prerelease,
					PublishedAt: rel.published,
					Assets: []apiAsset{{
						Name:               rel.asset,
						BrowserDownloadURL: siteURL + "/asset/" + rel.tag + "/" + rel.asset,
						Digest:             digest,
					}},
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasPrefix(r.URL.Path, "/asset/"):
			key := strings.TrimPrefix(r.URL.Path, "/asset/")
			data, ok := assets[key]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	siteURL = srv.URL
	t.Cleanup(srv.Close)
	return srv
}

func newTestUpdater(t *testing.T) *Updater {
	t.Helper()
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	u := New(t.TempDir(), t.TempDir())
	u.Client = &http.Client{Timeout: 30 * time.Second}
	u.APIBase = "http://127.0.0.1:1"
	u.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	u.Now = func() time.Time {
		clock = clock.Add(time.Minute)
		return clock
	}
	return u
}

func demoSource(t *testing.T) Source {
	t.Helper()
	return Source{
		ID:           "demo",
		Repo:         "owner/demo",
		AssetPattern: `^demo-[0-9.]+\.zip$`,
		AssetRegex:   regexp.MustCompile(`^demo-[0-9.]+\.zip$`),
	}
}

func demoZip(version, index, asset string) map[string]string {
	return map[string]string{
		"demo-" + version + "/ocp.json":      `{"id":"demo","name":"Demo","version":"` + version + `","entry":"index.html"}`,
		"demo-" + version + "/index.html":    index,
		"demo-" + version + "/assets/app.js": asset,
	}
}

func TestUpdateAppLifecycle(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v1.1.0",
		asset:     "demo-1.1.0.zip",
		files:     demoZip("1.1.0", "v2", "new"),
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	appDir := filepath.Join(u.AppsDir, "demo")
	if err := os.MkdirAll(filepath.Join(appDir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "index.html"), "v1"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "stale.txt"), "old"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "assets", "app.js"), "old"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, ".ocp-release"), "release:v1.0.0\n"); err != nil {
		t.Fatal(err)
	}
	src := demoSource(t)
	res, err := u.UpdateApp(context.Background(), src, Options{})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.Status != StatusUpdated || res.From != "release:v1.0.0" || res.Tag != "v1.1.0" {
		t.Fatalf("result = %+v", res)
	}
	body, err := os.ReadFile(filepath.Join(appDir, "index.html"))
	if err != nil || string(body) != "v2" {
		t.Fatalf("index = %q err=%v", body, err)
	}
	asset, _ := os.ReadFile(filepath.Join(appDir, "assets", "app.js"))
	if string(asset) != "new" {
		t.Errorf("asset = %q", asset)
	}
	if _, err := os.Stat(filepath.Join(appDir, "stale.txt")); !os.IsNotExist(err) {
		t.Errorf("stale file should be gone: %v", err)
	}
	stamp, _ := os.ReadFile(filepath.Join(appDir, ".ocp-release"))
	if strings.TrimSpace(string(stamp)) != "release:v1.1.0" {
		t.Errorf("stamp = %q", stamp)
	}
	backups, err := os.ReadDir(filepath.Join(u.BackupsDir, "demo"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("backups = %v err=%v", backups, err)
	}
	backupIndex, _ := os.ReadFile(filepath.Join(u.BackupsDir, "demo", backups[0].Name(), "index.html"))
	if string(backupIndex) != "v1" {
		t.Errorf("backup index = %q", backupIndex)
	}
	entries, err := os.ReadDir(u.AppsDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".stage-") {
			t.Errorf("leftover staging dir %s", e.Name())
		}
	}

	res, err = u.UpdateApp(context.Background(), src, Options{})
	if err != nil {
		t.Fatalf("second update: %v", err)
	}
	if res.Status != StatusUpToDate {
		t.Fatalf("second result = %+v", res)
	}
	backups, _ = os.ReadDir(filepath.Join(u.BackupsDir, "demo"))
	if len(backups) != 1 {
		t.Errorf("up-to-date created backup: %d", len(backups))
	}
}

func TestUpdateAppSkipsLocal(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v1.1.0",
		asset:     "demo-1.1.0.zip",
		files:     demoZip("1.1.0", "remote", "remote"),
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	appDir := filepath.Join(u.AppsDir, "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "index.html"), "mine"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, ".ocp-release"), "local:20260101\n"); err != nil {
		t.Fatal(err)
	}
	src := demoSource(t)
	res, err := u.UpdateApp(context.Background(), src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusSkippedLocal {
		t.Fatalf("result = %+v", res)
	}
	body, _ := os.ReadFile(filepath.Join(appDir, "index.html"))
	if string(body) != "mine" {
		t.Fatalf("index changed to %q", body)
	}
	res, err = u.UpdateApp(context.Background(), src, Options{DryRun: true, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusDryRun {
		t.Fatalf("dry-run result = %+v", res)
	}
	body, _ = os.ReadFile(filepath.Join(appDir, "index.html"))
	if string(body) != "mine" {
		t.Fatalf("dry-run changed index to %q", body)
	}
	res, err = u.UpdateApp(context.Background(), src, Options{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusUpdated {
		t.Fatalf("force result = %+v", res)
	}
	body, _ = os.ReadFile(filepath.Join(appDir, "index.html"))
	if string(body) != "remote" {
		t.Fatalf("forced index = %q", body)
	}
}

func TestUpdateAppUntrackedExistingSkipped(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v1.1.0",
		asset:     "demo-1.1.0.zip",
		files:     demoZip("1.1.0", "remote", "remote"),
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	appDir := filepath.Join(u.AppsDir, "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "index.html"), "mine"); err != nil {
		t.Fatal(err)
	}
	res, err := u.UpdateApp(context.Background(), demoSource(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusSkippedLocal {
		t.Fatalf("result = %+v", res)
	}
}

func TestUpdateAppDryRunFresh(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v1.1.0",
		asset:     "demo-1.1.0.zip",
		files:     demoZip("1.1.0", "remote", "remote"),
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	res, err := u.UpdateApp(context.Background(), demoSource(t), Options{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusDryRun || res.From != "" || res.Tag != "v1.1.0" {
		t.Fatalf("result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(u.AppsDir, "demo")); !os.IsNotExist(err) {
		t.Fatalf("dry-run created app dir: %v", err)
	}
}

func TestUpdateAppFailuresKeepExisting(t *testing.T) {
	symlinkZip := func(t *testing.T) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		header := &zip.FileHeader{Name: "demo-1.1.0/link"}
		header.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("/etc/passwd"))
		_, _ = zw.Create("demo-1.1.0/ocp.json")
		_ = zw.Close()
		return buf.Bytes()
	}
	escapeZip := func(t *testing.T) []byte {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		_, _ = zw.Create("../evil.txt")
		_ = zw.Close()
		return buf.Bytes()
	}
	cases := map[string]fakeRelease{
		"bad digest": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", files: demoZip("1.1.0", "x", "x"), published: "2026-01-02T00:00:00Z", badDigest: true,
		},
		"no manifest": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", files: map[string]string{"demo-1.1.0/index.html": "x"}, published: "2026-01-02T00:00:00Z",
		},
		"id mismatch": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", files: map[string]string{
				"demo-1.1.0/ocp.json":   `{"id":"other","name":"Other","version":"1"}`,
				"demo-1.1.0/index.html": "x",
			}, published: "2026-01-02T00:00:00Z",
		},
		"missing entry": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", files: map[string]string{
				"demo-1.1.0/ocp.json": `{"id":"demo","name":"Demo","version":"1.1.0"}`,
			}, published: "2026-01-02T00:00:00Z",
		},
		"symlink entry": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", rawZip: symlinkZip(t), published: "2026-01-02T00:00:00Z",
		},
		"zip escape": {
			tag: "v1.1.0", asset: "demo-1.1.0.zip", rawZip: escapeZip(t), published: "2026-01-02T00:00:00Z",
		},
	}
	for name, rel := range cases {
		t.Run(name, func(t *testing.T) {
			gh := newFakeGitHub(t, "owner/demo", []fakeRelease{rel})
			u := newTestUpdater(t)
			u.APIBase = gh.URL
			appDir := filepath.Join(u.AppsDir, "demo")
			if err := os.MkdirAll(appDir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := writeFile(filepath.Join(appDir, "index.html"), "keep"); err != nil {
				t.Fatal(err)
			}
			if err := writeFile(filepath.Join(appDir, ".ocp-release"), "release:v1.0.0\n"); err != nil {
				t.Fatal(err)
			}
			if _, err := u.UpdateApp(context.Background(), demoSource(t), Options{}); err == nil {
				t.Fatal("expected error")
			}
			body, _ := os.ReadFile(filepath.Join(appDir, "index.html"))
			if string(body) != "keep" {
				t.Fatalf("index changed to %q", body)
			}
			stamp, _ := os.ReadFile(filepath.Join(appDir, ".ocp-release"))
			if strings.TrimSpace(string(stamp)) != "release:v1.0.0" {
				t.Fatalf("stamp changed to %q", stamp)
			}
			entries, _ := os.ReadDir(u.AppsDir)
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".stage-") {
					t.Errorf("leftover staging dir %s", e.Name())
				}
			}
			if _, err := os.Stat(filepath.Join(u.AppsDir, "evil.txt")); !os.IsNotExist(err) {
				t.Errorf("archive escaped apps dir")
			}
		})
	}
}

func TestUpdateAppPrunesBackups(t *testing.T) {
	u := newTestUpdater(t)
	u.KeepBackups = 1
	appDir := filepath.Join(u.AppsDir, "demo")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, "index.html"), "v0"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(appDir, ".ocp-release"), "release:v1.0.0\n"); err != nil {
		t.Fatal(err)
	}
	versions := []struct{ tag, ver, body string }{
		{"v1.1.0", "1.1.0", "v1"},
		{"v1.2.0", "1.2.0", "v2"},
		{"v1.3.0", "1.3.0", "v3"},
	}
	for _, v := range versions {
		gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
			tag:       v.tag,
			asset:     "demo-" + v.ver + ".zip",
			files:     demoZip(v.ver, v.body, "asset"),
			published: "2026-01-02T00:00:00Z",
		}})
		u.APIBase = gh.URL
		res, err := u.UpdateApp(context.Background(), demoSource(t), Options{})
		if err != nil {
			t.Fatalf("%s: %v", v.tag, err)
		}
		if res.Status != StatusUpdated {
			t.Fatalf("%s: %+v", v.tag, res)
		}
	}
	backups, err := os.ReadDir(filepath.Join(u.BackupsDir, "demo"))
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 {
		t.Fatalf("backups = %d, want 1", len(backups))
	}
	body, _ := os.ReadFile(filepath.Join(u.BackupsDir, "demo", backups[0].Name(), "index.html"))
	if string(body) != "v2" {
		t.Errorf("kept backup = %q, want v2", body)
	}
}

func TestUpdateAppMissingDigest(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v1.1.0",
		asset:     "demo-1.1.0.zip",
		files:     demoZip("1.1.0", "x", "x"),
		published: "2026-01-02T00:00:00Z",
		noDigest:  true,
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	if _, err := u.UpdateApp(context.Background(), demoSource(t), Options{}); err == nil {
		t.Fatal("expected missing digest error")
	}
}

func upstreamSource(name string) Source {
	return Source{
		ID:           "demo",
		Repo:         "owner/demo",
		AssetPattern: `^demo-web-[0-9.]+\.zip$`,
		AssetRegex:   regexp.MustCompile(`^demo-web-[0-9.]+\.zip$`),
		Name:         name,
		Mimes:        []string{"text/plain"},
	}
}

func TestUpstreamArchiveSynthesizesManifestAndSelfManages(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v2.3.4",
		asset:     "demo-web-2.3.4.zip",
		files:     map[string]string{"demo-web-2.3.4/index.html": "up", "demo-web-2.3.4/assets/app.js": "js"},
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	src := upstreamSource("Demo Web")
	res, err := u.UpdateApp(context.Background(), src, Options{})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if res.Status != StatusUpdated || res.Tag != "v2.3.4" {
		t.Fatalf("result = %+v", res)
	}
	appDir := filepath.Join(u.AppsDir, "demo")
	m, err := manifest.Load(appDir)
	if err != nil {
		t.Fatalf("synthesized manifest: %v", err)
	}
	if m.ID != "demo" || m.Name != "Demo Web" || m.Version != "2.3.4" || m.Entry != "index.html" {
		t.Fatalf("manifest = %+v", m)
	}
	if m.Release == nil || m.Release.Repo != "owner/demo" || m.Release.Asset != upstreamSource("x").AssetPattern {
		t.Fatalf("release = %+v", m.Release)
	}
	if len(m.Mimes) != 1 || m.Mimes[0] != "text/plain" {
		t.Fatalf("mimes = %v", m.Mimes)
	}
	if stamp, _ := os.ReadFile(filepath.Join(appDir, ".ocp-release")); strings.TrimSpace(string(stamp)) != "release:v2.3.4" {
		t.Fatalf("stamp = %q", stamp)
	}
	if body, _ := os.ReadFile(filepath.Join(appDir, "index.html")); string(body) != "up" {
		t.Fatalf("index = %q", body)
	}
	stray, err := os.ReadFile(filepath.Join(appDir, "ocp.json"))
	if err != nil || len(stray) == 0 {
		t.Fatalf("ocp.json missing: %v", err)
	}
	discovered, err := CollectSources(filepath.Join(t.TempDir(), "missing.conf"), u.AppsDir)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(discovered) != 1 || discovered[0].ID != "demo" || discovered[0].Repo != "owner/demo" {
		t.Fatalf("discovered = %+v", discovered)
	}
	gh2 := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v2.4.0",
		asset:     "demo-web-2.4.0.zip",
		files:     map[string]string{"demo-web-2.4.0/index.html": "next", "demo-web-2.4.0/assets/app.js": "js2"},
		published: "2026-01-03T00:00:00Z",
	}})
	u.APIBase = gh2.URL
	res, err = u.UpdateApp(context.Background(), discovered[0], Options{})
	if err != nil {
		t.Fatalf("second update: %v", err)
	}
	if res.Status != StatusUpdated || res.From != "release:v2.3.4" {
		t.Fatalf("second result = %+v", res)
	}
	m2, err := manifest.Load(appDir)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Version != "2.4.0" {
		t.Fatalf("version = %q", m2.Version)
	}
	if body, _ := os.ReadFile(filepath.Join(appDir, "index.html")); string(body) != "next" {
		t.Fatalf("index after update = %q", body)
	}
}

func TestUpstreamRequiresName(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v2.3.4",
		asset:     "demo-web-2.3.4.zip",
		files:     map[string]string{"demo-web-2.3.4/index.html": "up"},
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	if _, err := u.UpdateApp(context.Background(), upstreamSource(""), Options{}); err == nil {
		t.Fatal("expected error without name metadata")
	}
	if _, err := os.Stat(filepath.Join(u.AppsDir, "demo")); !os.IsNotExist(err) {
		t.Fatalf("app dir should not exist: %v", err)
	}
}

func TestUpstreamMissingEntry(t *testing.T) {
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{{
		tag:       "v2.3.4",
		asset:     "demo-web-2.3.4.zip",
		files:     map[string]string{"demo-web-2.3.4/other.html": "up"},
		published: "2026-01-02T00:00:00Z",
	}})
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	if _, err := u.UpdateApp(context.Background(), upstreamSource("Demo Web"), Options{}); err == nil {
		t.Fatal("expected missing entry error")
	}
}
