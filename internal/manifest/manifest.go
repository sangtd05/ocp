package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

const FileName = "ocp.json"

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

type Manifest struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Kind        string       `json:"kind,omitempty"`
	Description string       `json:"description,omitempty"`
	Entry       string       `json:"entry,omitempty"`
	Mimes       []string     `json:"mimes,omitempty"`
	Icon        string       `json:"icon,omitempty"`
	Release     *ReleaseSpec `json:"release,omitempty"`
}

type ReleaseSpec struct {
	Repo  string `json:"repo"`
	Asset string `json:"asset"`
}

func ValidID(id string) bool {
	return idPattern.MatchString(id)
}

func Load(dir string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		return Manifest{}, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, fmt.Errorf("parse %s: %w", FileName, err)
	}
	m.Normalize()
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func (m *Manifest) Normalize() {
	if m.Kind == "" {
		m.Kind = "tool"
	}
	if m.Entry == "" {
		m.Entry = "index.html"
	}
}

func (m Manifest) Validate() error {
	if !ValidID(m.ID) {
		return fmt.Errorf("invalid id %q", m.ID)
	}
	if strings.TrimSpace(m.Name) == "" {
		return errors.New("name is required")
	}
	if strings.TrimSpace(m.Version) == "" {
		return errors.New("version is required")
	}
	switch m.Kind {
	case "tool", "server":
	default:
		return fmt.Errorf("invalid kind %q", m.Kind)
	}
	if err := ValidateRel(m.Entry); err != nil {
		return fmt.Errorf("entry: %w", err)
	}
	for _, mime := range m.Mimes {
		if strings.TrimSpace(mime) == "" {
			return errors.New("empty mime")
		}
	}
	if m.Icon != "" {
		if err := ValidateRel(m.Icon); err != nil {
			return fmt.Errorf("icon: %w", err)
		}
	}
	if m.Release != nil {
		if err := ValidateRelease(m.Release); err != nil {
			return fmt.Errorf("release: %w", err)
		}
	}
	return nil
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func ValidateRelease(spec *ReleaseSpec) error {
	if !repoPattern.MatchString(spec.Repo) {
		return fmt.Errorf("invalid repo %q", spec.Repo)
	}
	if strings.TrimSpace(spec.Asset) == "" {
		return errors.New("asset regex is required")
	}
	if _, err := regexp.Compile(spec.Asset); err != nil {
		return fmt.Errorf("invalid asset regex: %w", err)
	}
	return nil
}

func ValidateRel(p string) error {
	if p == "" || strings.HasPrefix(p, "/") {
		return errors.New("must be relative")
	}
	if strings.Contains(p, "\\") {
		return errors.New("invalid separator")
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.New("escapes app directory")
	}
	return nil
}
