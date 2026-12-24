package manifest

import (
	"os"
	"path/filepath"
	"testing"
)

func writeManifest(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"demo","name":"Demo","version":"1.0.0"}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if m.Kind != "tool" {
		t.Errorf("kind = %q, want tool", m.Kind)
	}
	if m.Entry != "index.html" {
		t.Errorf("entry = %q, want index.html", m.Entry)
	}
	if !ValidID("my-app_2") {
		t.Error("ValidID rejected my-app_2")
	}
	for _, id := range []string{"", "Upper", "-bad", "../x", "a/b", "a b"} {
		if ValidID(id) {
			t.Errorf("ValidID accepted %q", id)
		}
	}
}

func TestLoadValidation(t *testing.T) {
	cases := map[string]string{
		"missing file":    "",
		"bad json":        `{`,
		"bad id":          `{"id":"Bad","name":"x","version":"1"}`,
		"missing name":    `{"id":"demo","version":"1"}`,
		"missing version": `{"id":"demo","name":"x"}`,
		"bad kind":        `{"id":"demo","name":"x","version":"1","kind":"widget"}`,
		"absolute entry":  `{"id":"demo","name":"x","version":"1","entry":"/index.html"}`,
		"escaping entry":  `{"id":"demo","name":"x","version":"1","entry":"../index.html"}`,
		"backslash entry": `{"id":"demo","name":"x","version":"1","entry":"a\\b.html"}`,
		"empty mime":      `{"id":"demo","name":"x","version":"1","mimes":[""]}`,
		"escaping icon":   `{"id":"demo","name":"x","version":"1","icon":"../i.svg"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if content != "" {
				writeManifest(t, dir, content)
			}
			if _, err := Load(dir); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestLoadServerKindAllowed(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"demo","name":"Demo","version":"1.0.0","kind":"server"}`)
	m, err := Load(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if m.Kind != "server" {
		t.Errorf("kind = %q, want server", m.Kind)
	}
}

func TestReleaseValidation(t *testing.T) {
	valid := t.TempDir()
	writeManifest(t, valid, `{"id":"demo","name":"Demo","version":"1.0.0","release":{"repo":"owner/demo","asset":"^demo-[0-9.]+\\.zip$"}}`)
	m, err := Load(valid)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if m.Release == nil || m.Release.Repo != "owner/demo" {
		t.Fatalf("release = %+v", m.Release)
	}
	cases := []string{
		`{"id":"demo","name":"Demo","version":"1","release":{"repo":"noslash","asset":"^x\\.zip$"}}`,
		`{"id":"demo","name":"Demo","version":"1","release":{"repo":"a/b/c","asset":"^x\\.zip$"}}`,
		`{"id":"demo","name":"Demo","version":"1","release":{"repo":"owner/demo","asset":""}}`,
		`{"id":"demo","name":"Demo","version":"1","release":{"repo":"owner/demo","asset":"("}}`,
		`{"id":"demo","name":"Demo","version":"1","release":{"asset":"^x\\.zip$"}}`,
	}
	for i, content := range cases {
		dir := t.TempDir()
		writeManifest(t, dir, content)
		if _, err := Load(dir); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}
