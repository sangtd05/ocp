package updater

import (
	"context"
	"regexp"
	"testing"
)

func TestLoadSources(t *testing.T) {
	path := t.TempDir() + "/sources.conf"
	content := `
# comment
excalidraw|sangtd05/excalidraw|^excalidraw-[0-9.]+\.zip$
drawio|sangtd05/drawio|^drawio-.*\.zip$
`
	if err := writeFile(path, content); err != nil {
		t.Fatal(err)
	}
	sources, err := LoadSources(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(sources) != 2 {
		t.Fatalf("len = %d", len(sources))
	}
	if sources[0].ID != "excalidraw" || sources[0].Repo != "sangtd05/excalidraw" {
		t.Errorf("source[0] = %+v", sources[0])
	}
	if !sources[0].AssetRegex.MatchString("excalidraw-1.2.3.zip") {
		t.Errorf("regex mismatch")
	}
	if sources[0].AssetRegex.MatchString("drawio-1.0.0.zip") {
		t.Errorf("regex overmatch")
	}
}

func TestLoadSourcesErrors(t *testing.T) {
	cases := map[string]string{
		"two fields":   "excalidraw|sangtd05/excalidraw\n",
		"bad id":       "Bad|x/y|^x\\.zip$\n",
		"bad repo":     "excalidraw|noslash|^x\\.zip$\n",
		"bad regex":    "excalidraw|sangtd05/excalidraw|(\n",
		"duplicate id": "excalidraw|a/b|^x\\.zip$\nexcalidraw|c/d|^y\\.zip$\n",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := t.TempDir() + "/sources.conf"
			if err := writeFile(path, content); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadSources(path); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestParseDigest(t *testing.T) {
	valid := "sha256:2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae"
	got, err := parseDigest(valid)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got != "2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae" {
		t.Errorf("digest = %q", got)
	}
	for _, bad := range []string{"", "sha256:abc", "md5:deadbeef", "2c26b46b", "sha256:zz"} {
		if _, err := parseDigest(bad); err == nil {
			t.Errorf("parseDigest(%q) expected error", bad)
		}
	}
}

func TestLatestReleaseSelectsCorrectAsset(t *testing.T) {
	re := regexp.MustCompile(`^demo-[0-9.]+\.zip$`)
	releases := []fakeRelease{
		{tag: "v2.0.0", asset: "demo-2.0.0.zip", files: map[string]string{"demo/ocp.json": `{"id":"demo","name":"Demo","version":"2.0.0"}`, "demo/index.html": "v2"}, published: "2026-01-03T00:00:00Z", prerelease: true},
		{tag: "v1.5.0", asset: "demo-1.5.0.zip", files: map[string]string{"demo/ocp.json": `{"id":"demo","name":"Demo","version":"1.5.0"}`, "demo/index.html": "v1.5"}, published: "2026-01-04T00:00:00Z", draft: true},
		{tag: "v1.2.0", asset: "demo-1.2.0.zip", files: map[string]string{"demo/ocp.json": `{"id":"demo","name":"Demo","version":"1.2.0"}`, "demo/index.html": "v1.2"}, published: "2026-01-01T00:00:00Z"},
		{tag: "v1.3.0", asset: "demo-1.3.0.zip", files: map[string]string{"demo/ocp.json": `{"id":"demo","name":"Demo","version":"1.3.0"}`, "demo/index.html": "v1.3"}, published: "2026-01-02T00:00:00Z"},
		{tag: "v1.4.0", asset: "other-1.4.0.zip", files: map[string]string{"x": "y"}, published: "2026-01-05T00:00:00Z"},
	}
	gh := newFakeGitHub(t, "owner/demo", releases)
	u := newTestUpdater(t)
	u.APIBase = gh.URL
	rel, err := u.LatestRelease(context.Background(), "owner/demo", re)
	if err != nil {
		t.Fatalf("latest: %v", err)
	}
	if rel.Tag != "v1.3.0" || rel.AssetName != "demo-1.3.0.zip" {
		t.Fatalf("got %+v", rel)
	}
	if len(rel.DigestHex) != 64 {
		t.Errorf("digest = %q", rel.DigestHex)
	}
}

func TestLatestReleaseErrors(t *testing.T) {
	u := newTestUpdater(t)
	re := regexp.MustCompile(`^demo-[0-9.]+\.zip$`)
	gh := newFakeGitHub(t, "owner/demo", []fakeRelease{
		{tag: "v1.0.0", asset: "other.zip", published: "2026-01-01T00:00:00Z"},
	})
	u.APIBase = gh.URL
	if _, err := u.LatestRelease(context.Background(), "owner/demo", re); err == nil {
		t.Error("expected no-match error")
	}
	ghDigest := newFakeGitHub(t, "owner/nodigest", []fakeRelease{
		{tag: "v1.0.0", asset: "demo-1.0.0.zip", files: map[string]string{"a": "b"}, published: "2026-01-01T00:00:00Z", noDigest: true},
	})
	u.APIBase = ghDigest.URL
	if _, err := u.LatestRelease(context.Background(), "owner/nodigest", re); err == nil {
		t.Error("expected missing digest error")
	}
}
