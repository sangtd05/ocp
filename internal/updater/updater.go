package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sangtd05/ocp/internal/manifest"
	"github.com/sangtd05/ocp/internal/registry"
)

const (
	maxArchiveBytes      = 512 << 20
	maxUncompressedBytes = 1 << 30
)

const (
	StatusUpdated      = "updated"
	StatusUpToDate     = "up-to-date"
	StatusSkippedLocal = "skipped-local"
	StatusDryRun       = "dry-run"
)

type Options struct {
	DryRun bool
	Force  bool
}

type Result struct {
	ID     string
	From   string
	Tag    string
	Status string
}

type Release struct {
	Tag         string
	AssetName   string
	AssetURL    string
	DigestHex   string
	PublishedAt time.Time
}

type Updater struct {
	AppsDir     string
	BackupsDir  string
	Client      *http.Client
	APIBase     string
	Token       string
	KeepBackups int
	Logger      *slog.Logger
	Now         func() time.Time
}

func New(appsDir, backupsDir string) *Updater {
	return &Updater{
		AppsDir:     appsDir,
		BackupsDir:  backupsDir,
		Client:      &http.Client{Timeout: 10 * time.Minute},
		APIBase:     "https://api.github.com",
		KeepBackups: 5,
		Logger:      slog.Default(),
		Now:         time.Now,
	}
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []ghAsset `json:"assets"`
}

func (u *Updater) LatestRelease(ctx context.Context, repo string, assetRe *regexp.Regexp) (Release, error) {
	endpoint := strings.TrimSuffix(u.APIBase, "/") + "/repos/" + repo + "/releases?per_page=25"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ocp")
	if u.Token != "" {
		req.Header.Set("Authorization", "Bearer "+u.Token)
	}
	resp, err := u.Client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return Release{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("github api %s: status %d", repo, resp.StatusCode)
	}
	var releases []ghRelease
	if err := json.Unmarshal(body, &releases); err != nil {
		return Release{}, fmt.Errorf("github api %s: %w", repo, err)
	}
	sort.SliceStable(releases, func(i, j int) bool {
		return releases[i].PublishedAt.After(releases[j].PublishedAt)
	})
	for _, rel := range releases {
		if rel.Draft || rel.Prerelease || rel.TagName == "" {
			continue
		}
		for _, asset := range rel.Assets {
			if !assetRe.MatchString(asset.Name) {
				continue
			}
			digest, err := parseDigest(asset.Digest)
			if err != nil {
				return Release{}, fmt.Errorf("%s %s: %w", repo, asset.Name, err)
			}
			return Release{
				Tag:         rel.TagName,
				AssetName:   asset.Name,
				AssetURL:    asset.BrowserDownloadURL,
				DigestHex:   digest,
				PublishedAt: rel.PublishedAt,
			}, nil
		}
	}
	return Release{}, fmt.Errorf("no release asset matching %s in %s", assetRe, repo)
}

func parseDigest(value string) (string, error) {
	raw, ok := strings.CutPrefix(value, "sha256:")
	if !ok {
		return "", errors.New("release asset has no sha256 digest")
	}
	decoded, err := hex.DecodeString(raw)
	if err != nil || len(decoded) != sha256.Size {
		return "", errors.New("release asset has invalid sha256 digest")
	}
	return hex.EncodeToString(decoded), nil
}

func (u *Updater) UpdateApp(ctx context.Context, src Source, opts Options) (Result, error) {
	res := Result{ID: src.ID}
	appDir := filepath.Join(u.AppsDir, src.ID)
	stamp := registry.ReadStamp(appDir)
	res.From = stamp
	rel, err := u.LatestRelease(ctx, src.Repo, src.AssetRegex)
	if err != nil {
		return res, err
	}
	res.Tag = rel.Tag
	if stamp == "release:"+rel.Tag {
		res.Status = StatusUpToDate
		return res, nil
	}
	_, statErr := os.Stat(appDir)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return res, statErr
	}
	if exists && !opts.Force && (stamp == "" || strings.HasPrefix(stamp, "local:")) {
		res.Status = StatusSkippedLocal
		return res, nil
	}
	if opts.DryRun {
		res.Status = StatusDryRun
		return res, nil
	}
	if err := os.MkdirAll(u.AppsDir, 0o755); err != nil {
		return res, err
	}
	stage, err := os.MkdirTemp(u.AppsDir, ".stage-"+src.ID+"-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stage)
	archive := filepath.Join(stage, "archive.zip")
	if err := u.downloadAndVerify(ctx, rel, archive); err != nil {
		return res, err
	}
	extractDir := filepath.Join(stage, "extract")
	if err := extractZip(archive, extractDir); err != nil {
		return res, err
	}
	root, err := locateApp(extractDir, src, rel.Tag)
	if err != nil {
		return res, err
	}
	backupPath := ""
	if exists {
		backupPath, err = u.backupApp(src.ID, appDir)
		if err != nil {
			return res, err
		}
		if err := os.RemoveAll(appDir); err != nil {
			return res, err
		}
	}
	if err := os.Rename(root, appDir); err != nil {
		if backupPath != "" {
			_ = restoreDir(backupPath, appDir)
		}
		return res, fmt.Errorf("install: %w", err)
	}
	if err := registry.WriteStamp(appDir, "release:"+rel.Tag); err != nil {
		if backupPath != "" {
			_ = os.RemoveAll(appDir)
			_ = restoreDir(backupPath, appDir)
		}
		return res, fmt.Errorf("write stamp: %w", err)
	}
	res.Status = StatusUpdated
	u.Logger.Info("app updated", "app", src.ID, "from", stamp, "to", rel.Tag)
	return res, nil
}

func (u *Updater) downloadAndVerify(ctx context.Context, rel Release, dest string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rel.AssetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ocp")
	resp, err := u.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", rel.AssetName, resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, maxArchiveBytes+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxArchiveBytes {
		return errors.New("release asset too large")
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, rel.DigestHex) {
		return fmt.Errorf("digest mismatch for %s", rel.AssetName)
	}
	return nil
}

func extractZip(archive, dest string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	defer root.Close()
	var total uint64
	for _, f := range zr.File {
		name := f.Name
		if name == "" {
			continue
		}
		if strings.Contains(name, "\\") || strings.HasPrefix(name, "/") {
			return fmt.Errorf("invalid archive path %q", name)
		}
		clean := path.Clean(name)
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("archive path escapes root %q", name)
		}
		if clean == "." {
			if f.FileInfo().IsDir() {
				continue
			}
			return fmt.Errorf("invalid archive path %q", name)
		}
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive symlink not allowed %q", name)
		}
		if f.FileInfo().IsDir() {
			if err := root.MkdirAll(filepath.FromSlash(clean), 0o755); err != nil {
				return err
			}
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("archive entry not a regular file %q", name)
		}
		total += f.UncompressedSize64
		if total > maxUncompressedBytes {
			return errors.New("archive too large when extracted")
		}
		if dir := path.Dir(clean); dir != "." {
			if err := root.MkdirAll(filepath.FromSlash(dir), 0o755); err != nil {
				return err
			}
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := root.OpenFile(filepath.FromSlash(clean), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(rc, maxUncompressedBytes+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}

func locateApp(extractDir string, src Source, tag string) (string, error) {
	var roots []string
	err := filepath.WalkDir(extractDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if _, err := os.Stat(filepath.Join(p, manifest.FileName)); err == nil {
			roots = append(roots, p)
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(roots) == 0 {
		return synthesizeApp(extractDir, src, tag)
	}
	root := shallowest(roots)
	m, err := manifest.Load(root)
	if err != nil {
		return "", err
	}
	if m.ID != src.ID {
		return "", fmt.Errorf("archive app id %q does not match source %q", m.ID, src.ID)
	}
	if m.Kind != "tool" {
		return "", fmt.Errorf("unsupported kind %q", m.Kind)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(m.Entry))); err != nil {
		return "", fmt.Errorf("entry %s missing: %w", m.Entry, err)
	}
	return root, nil
}

func synthesizeApp(extractDir string, src Source, tag string) (string, error) {
	if strings.TrimSpace(src.Name) == "" {
		return "", errors.New("archive contains no ocp.json and source has no name metadata")
	}
	entry := src.Entry
	if entry == "" {
		entry = "index.html"
	}
	var roots []string
	err := filepath.WalkDir(extractDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(extractDir, p)
		if err != nil {
			return err
		}
		if filepath.ToSlash(rel) == entry || strings.HasSuffix(filepath.ToSlash(rel), "/"+entry) {
			roots = append(roots, filepath.Dir(p))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(roots) == 0 {
		return "", fmt.Errorf("archive contains no ocp.json and no %s", entry)
	}
	root := shallowest(roots)
	version := strings.TrimPrefix(tag, "v")
	if version == "" {
		version = tag
	}
	m := manifest.Manifest{
		ID:      src.ID,
		Name:    src.Name,
		Version: version,
		Kind:    "tool",
		Entry:   entry,
		Mimes:   src.Mimes,
		Icon:    src.Icon,
		Release: &manifest.ReleaseSpec{Repo: src.Repo, Asset: src.AssetPattern},
	}
	m.Normalize()
	if err := m.Validate(); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(root, manifest.FileName), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	return root, nil
}

func shallowest(paths []string) string {
	sorted := append([]string(nil), paths...)
	sort.Slice(sorted, func(i, j int) bool {
		di := strings.Count(sorted[i], string(filepath.Separator))
		dj := strings.Count(sorted[j], string(filepath.Separator))
		if di != dj {
			return di < dj
		}
		return sorted[i] < sorted[j]
	})
	return sorted[0]
}

func (u *Updater) backupApp(id, appDir string) (string, error) {
	base := filepath.Join(u.BackupsDir, id)
	if err := os.MkdirAll(base, 0o755); err != nil {
		return "", err
	}
	ts := u.Now().UTC().Format("20060102-150405")
	dst := filepath.Join(base, ts)
	for i := 1; ; i++ {
		if _, err := os.Stat(dst); errors.Is(err, os.ErrNotExist) {
			break
		}
		dst = filepath.Join(base, fmt.Sprintf("%s-%d", ts, i))
	}
	if err := copyDir(appDir, dst); err != nil {
		return "", err
	}
	u.pruneBackups(base)
	return dst, nil
}

func (u *Updater) pruneBackups(base string) {
	if u.KeepBackups <= 0 {
		return
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for len(names) > u.KeepBackups {
		_ = os.RemoveAll(filepath.Join(base, names[0]))
		names = names[1:]
	}
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if d.Type()&os.ModeSymlink != 0 {
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func restoreDir(backup, appDir string) error {
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return err
	}
	return copyDir(backup, appDir)
}
