package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sangtd05/ocp/internal/manifest"
)

const StampFileName = ".ocp-release"

type App struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Kind        string   `json:"kind"`
	Description string   `json:"description,omitempty"`
	Entry       string   `json:"entry"`
	Mimes       []string `json:"mimes,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	URL         string   `json:"url"`
	Release     string   `json:"release,omitempty"`
}

func Scan(appsDir, basePath string) ([]App, error) {
	entries, err := os.ReadDir(appsDir)
	if os.IsNotExist(err) {
		return []App{}, nil
	}
	if err != nil {
		return nil, err
	}
	base := strings.TrimSuffix(basePath, "/")
	apps := make([]App, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(appsDir, entry.Name())
		m, err := manifest.Load(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		if m.ID != entry.Name() {
			return nil, fmt.Errorf("%s: manifest id %q does not match directory name", entry.Name(), m.ID)
		}
		if m.Kind != "tool" {
			return nil, fmt.Errorf("%s: unsupported kind %q", m.ID, m.Kind)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(m.Entry))); err != nil {
			return nil, fmt.Errorf("%s: entry %s: %w", m.ID, m.Entry, err)
		}
		apps = append(apps, App{
			ID:          m.ID,
			Name:        m.Name,
			Version:     m.Version,
			Kind:        m.Kind,
			Description: m.Description,
			Entry:       m.Entry,
			Mimes:       m.Mimes,
			Icon:        m.Icon,
			URL:         base + "/apps/" + m.ID + "/",
			Release:     ReadStamp(dir),
		})
	}
	sort.Slice(apps, func(i, j int) bool { return apps[i].ID < apps[j].ID })
	return apps, nil
}

func Get(appsDir, basePath, id string) (App, bool, error) {
	apps, err := Scan(appsDir, basePath)
	if err != nil {
		return App{}, false, err
	}
	for _, app := range apps {
		if app.ID == id {
			return app, true, nil
		}
	}
	return App{}, false, nil
}

func ReadStamp(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, StampFileName))
	if err != nil {
		return ""
	}
	line, _, _ := strings.Cut(string(data), "\n")
	return strings.TrimSpace(line)
}

func WriteStamp(dir, value string) error {
	if err := os.WriteFile(filepath.Join(dir, StampFileName), []byte(value+"\n"), 0o644); err != nil {
		return err
	}
	if ReadStamp(dir) != value {
		return fmt.Errorf("cannot verify stamp %q", value)
	}
	return nil
}
