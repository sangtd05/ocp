package updater

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/sangtd05/ocp/internal/manifest"
)

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type Source struct {
	ID           string
	Repo         string
	AssetPattern string
	AssetRegex   *regexp.Regexp
	Name         string
	Entry        string
	Mimes        []string
	Icon         string
}

func LoadSources(path string) ([]Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseSources(path, string(data))
}

func parseSources(path, data string) ([]Source, error) {
	var sources []Source
	seen := map[string]bool{}
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 && len(parts) != 4 {
			return nil, fmt.Errorf("%s:%d: expected id|owner/repo|asset-regex[|key=value;...]", path, i+1)
		}
		src := Source{
			ID:           strings.TrimSpace(parts[0]),
			Repo:         strings.TrimSpace(parts[1]),
			AssetPattern: strings.TrimSpace(parts[2]),
		}
		if len(parts) == 4 {
			if err := parseSourceMeta(&src, parts[3]); err != nil {
				return nil, fmt.Errorf("%s:%d: %w", path, i+1, err)
			}
		}
		if !manifest.ValidID(src.ID) {
			return nil, fmt.Errorf("%s:%d: invalid id %q", path, i+1, src.ID)
		}
		if seen[src.ID] {
			return nil, fmt.Errorf("%s:%d: duplicate id %q", path, i+1, src.ID)
		}
		if !repoPattern.MatchString(src.Repo) {
			return nil, fmt.Errorf("%s:%d: invalid repo %q", path, i+1, src.Repo)
		}
		re, err := regexp.Compile(src.AssetPattern)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: invalid asset regex: %w", path, i+1, err)
		}
		src.AssetRegex = re
		seen[src.ID] = true
		sources = append(sources, src)
	}
	return sources, nil
}

func parseSourceMeta(src *Source, raw string) error {
	for _, item := range strings.Split(raw, ";") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, value, ok := strings.Cut(item, "=")
		if !ok {
			return fmt.Errorf("invalid metadata %q", item)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "name":
			src.Name = value
		case "entry":
			if err := manifest.ValidateRel(value); err != nil {
				return fmt.Errorf("entry: %w", err)
			}
			src.Entry = value
		case "icon":
			if err := manifest.ValidateRel(value); err != nil {
				return fmt.Errorf("icon: %w", err)
			}
			src.Icon = value
		case "mimes":
			for _, m := range strings.Split(value, ",") {
				m = strings.TrimSpace(m)
				if m == "" {
					return errors.New("empty mime")
				}
				src.Mimes = append(src.Mimes, m)
			}
		default:
			return fmt.Errorf("unknown metadata key %q", key)
		}
	}
	return nil
}

func LoadManifestSources(appsDir string) ([]Source, error) {
	entries, err := os.ReadDir(appsDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sources []Source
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
		if m.Release == nil {
			continue
		}
		re, err := regexp.Compile(m.Release.Asset)
		if err != nil {
			return nil, fmt.Errorf("%s: release asset regex: %w", entry.Name(), err)
		}
		sources = append(sources, Source{
			ID:           m.ID,
			Repo:         m.Release.Repo,
			AssetPattern: m.Release.Asset,
			AssetRegex:   re,
			Name:         m.Name,
			Entry:        m.Entry,
			Mimes:        m.Mimes,
			Icon:         m.Icon,
		})
	}
	return sources, nil
}

func CollectSources(sourcesPath, appsDir string) ([]Source, error) {
	fileSources, err := LoadSources(sourcesPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	manifestSources, err := LoadManifestSources(appsDir)
	if err != nil {
		return nil, err
	}
	byID := map[string]Source{}
	for _, src := range fileSources {
		byID[src.ID] = src
	}
	for _, src := range manifestSources {
		byID[src.ID] = src
	}
	out := make([]Source, 0, len(byID))
	for _, src := range byID {
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
