package registry

import (
	"os"
	"path/filepath"
	"testing"
)

func writeApp(t *testing.T, appsDir, id, manifest, entry string) {
	t.Helper()
	dir := filepath.Join(appsDir, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(dir, "ocp.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if entry != "" {
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(entry), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScan(t *testing.T) {
	appsDir := t.TempDir()
	writeApp(t, appsDir, "beta", `{"id":"beta","name":"Beta","version":"2.0.0","mimes":["text/plain"]}`, "beta")
	writeApp(t, appsDir, "alpha", `{"id":"alpha","name":"Alpha","version":"1.0.0"}`, "alpha")
	if err := os.WriteFile(filepath.Join(appsDir, "alpha", StampFileName), []byte("release:v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appsDir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(appsDir, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appsDir, "stray.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	apps, err := Scan(appsDir, "/ocp/")
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if len(apps) != 2 {
		t.Fatalf("len = %d, want 2", len(apps))
	}
	if apps[0].ID != "alpha" || apps[1].ID != "beta" {
		t.Fatalf("order = %v, %v", apps[0].ID, apps[1].ID)
	}
	if apps[0].URL != "/ocp/apps/alpha/" {
		t.Errorf("url = %q", apps[0].URL)
	}
	if apps[0].Release != "release:v1.0.0" {
		t.Errorf("release = %q", apps[0].Release)
	}
	if apps[1].Kind != "tool" || apps[1].Entry != "index.html" {
		t.Errorf("beta = %+v", apps[1])
	}
	app, ok, err := Get(appsDir, "/ocp", "beta")
	if err != nil || !ok || app.Name != "Beta" {
		t.Fatalf("get beta = %+v ok=%v err=%v", app, ok, err)
	}
	if _, ok, err := Get(appsDir, "/ocp", "missing"); err != nil || ok {
		t.Fatalf("get missing ok=%v err=%v", ok, err)
	}
}

func TestScanEmptyDir(t *testing.T) {
	apps, err := Scan(filepath.Join(t.TempDir(), "missing"), "/ocp")
	if err != nil {
		t.Fatalf("scan missing: %v", err)
	}
	if len(apps) != 0 {
		t.Fatalf("len = %d", len(apps))
	}
}

func TestScanErrors(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"bad manifest": func(t *testing.T, dir string) {
			writeApp(t, dir, "demo", `{`, "")
		},
		"id mismatch": func(t *testing.T, dir string) {
			writeApp(t, dir, "demo", `{"id":"other","name":"Demo","version":"1"}`, "x")
		},
		"missing entry": func(t *testing.T, dir string) {
			writeApp(t, dir, "demo", `{"id":"demo","name":"Demo","version":"1"}`, "")
		},
		"server kind": func(t *testing.T, dir string) {
			writeApp(t, dir, "demo", `{"id":"demo","name":"Demo","version":"1","kind":"server"}`, "x")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setup(t, dir)
			if _, err := Scan(dir, "/ocp"); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestStamp(t *testing.T) {
	dir := t.TempDir()
	if got := ReadStamp(dir); got != "" {
		t.Fatalf("missing stamp = %q", got)
	}
	if err := WriteStamp(dir, "release:v1"); err != nil {
		t.Fatal(err)
	}
	if got := ReadStamp(dir); got != "release:v1" {
		t.Fatalf("stamp = %q", got)
	}
}
