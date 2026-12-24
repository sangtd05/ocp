package updater

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/sangtd05/ocp/internal/manifest"
)

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

type Source struct {
	ID           string
	Repo         string
	AssetPattern string
	AssetRegex   *regexp.Regexp
}

func LoadSources(path string) ([]Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sources []Source
	seen := map[string]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) != 3 {
			return nil, fmt.Errorf("%s:%d: expected id|owner/repo|asset-regex", path, i+1)
		}
		id := strings.TrimSpace(parts[0])
		repo := strings.TrimSpace(parts[1])
		pattern := strings.TrimSpace(parts[2])
		if !manifest.ValidID(id) {
			return nil, fmt.Errorf("%s:%d: invalid id %q", path, i+1, id)
		}
		if seen[id] {
			return nil, fmt.Errorf("%s:%d: duplicate id %q", path, i+1, id)
		}
		if !repoPattern.MatchString(repo) {
			return nil, fmt.Errorf("%s:%d: invalid repo %q", path, i+1, repo)
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("%s:%d: invalid asset regex: %w", path, i+1, err)
		}
		seen[id] = true
		sources = append(sources, Source{ID: id, Repo: repo, AssetPattern: pattern, AssetRegex: re})
	}
	return sources, nil
}
