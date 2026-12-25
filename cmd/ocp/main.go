package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/sangtd05/ocp/internal/server"
	"github.com/sangtd05/ocp/internal/updater"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ocp:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "serve":
		return runServe(args[1:])
	case "update":
		return runUpdate(args[1:])
	case "version", "--version", "-v":
		fmt.Println(version)
		return nil
	case "help", "--help", "-h":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  ocp serve  [flags]
  ocp update [flags] [app...]
  ocp version
`)
}

func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	listen := flags.String("listen", env("OCP_LISTEN", "127.0.0.1:8090"), "listen address")
	appsDir := flags.String("apps-dir", env("OCP_APPS_DIR", "/data/apps"), "apps directory")
	backupsDir := flags.String("backups-dir", env("OCP_BACKUPS_DIR", "/data/backups"), "backups directory")
	basePath := flags.String("base-path", env("OCP_BASE_PATH", "/ocp"), "url base path")
	sourcesPath := flags.String("sources", env("OCP_SOURCES", "/etc/ocp/sources.conf"), "sources file")
	updateInterval := flags.Duration("update-interval", envDuration("OCP_UPDATE_INTERVAL", 6*time.Hour), "update check interval, 0 disables")
	githubToken := flags.String("github-token", os.Getenv("OCP_GITHUB_TOKEN"), "github token")
	keepBackups := flags.Int("keep-backups", envInt("OCP_KEEP_BACKUPS", 5), "backups kept per app")
	if err := flags.Parse(args); err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	u := updater.New(*appsDir, *backupsDir)
	u.Token = *githubToken
	u.KeepBackups = *keepBackups
	u.Logger = logger
	srv := server.New(*appsDir, *basePath, version, logger)
	srv.Updater = u
	srv.SourcesPath = *sourcesPath
	httpSrv := &http.Server{
		Addr:              *listen,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *updateInterval > 0 {
		go func() {
			runScheduledUpdates(ctx, u, *sourcesPath, logger)
			ticker := time.NewTicker(*updateInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					runScheduledUpdates(ctx, u, *sourcesPath, logger)
				}
			}
		}()
	}
	errCh := make(chan error, 1)
	go func() { errCh <- httpSrv.ListenAndServe() }()
	logger.Info("listening", "addr", *listen, "base", srv.BasePath, "apps_dir", *appsDir)
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func runScheduledUpdates(ctx context.Context, u *updater.Updater, sourcesPath string, logger *slog.Logger) {
	sources, err := updater.CollectSources(sourcesPath, u.AppsDir)
	if err != nil {
		logger.Error("load sources failed", "error", err)
		return
	}
	for _, src := range sources {
		res, err := u.UpdateApp(ctx, src, updater.Options{})
		if err != nil {
			logger.Error("update failed", "app", src.ID, "error", err)
			continue
		}
		logger.Info("update check", "app", src.ID, "status", res.Status, "tag", res.Tag)
	}
}

func runUpdate(args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	appsDir := flags.String("apps-dir", env("OCP_APPS_DIR", "/data/apps"), "apps directory")
	backupsDir := flags.String("backups-dir", env("OCP_BACKUPS_DIR", "/data/backups"), "backups directory")
	sourcesPath := flags.String("sources", env("OCP_SOURCES", "/etc/ocp/sources.conf"), "sources file")
	dryRun := flags.Bool("dry-run", false, "show updates without installing")
	force := flags.Bool("force", false, "replace local builds")
	githubToken := flags.String("github-token", os.Getenv("OCP_GITHUB_TOKEN"), "github token")
	keepBackups := flags.Int("keep-backups", envInt("OCP_KEEP_BACKUPS", 5), "backups kept per app")
	if err := flags.Parse(args); err != nil {
		return err
	}
	sources, err := updater.CollectSources(*sourcesPath, *appsDir)
	if err != nil {
		return err
	}
	selected := sources
	if flags.NArg() > 0 {
		byID := map[string]updater.Source{}
		for _, src := range sources {
			byID[src.ID] = src
		}
		selected = nil
		for _, id := range flags.Args() {
			src, ok := byID[id]
			if !ok {
				return fmt.Errorf("unknown app %q", id)
			}
			selected = append(selected, src)
		}
	}
	u := updater.New(*appsDir, *backupsDir)
	u.Token = *githubToken
	u.KeepBackups = *keepBackups
	u.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := updater.Options{DryRun: *dryRun, Force: *force}
	ctx := context.Background()
	failed := 0
	for _, src := range selected {
		res, err := u.UpdateApp(ctx, src, opts)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: error: %v\n", src.ID, err)
			failed++
			continue
		}
		printResult(res)
	}
	if failed > 0 {
		return fmt.Errorf("%d app(s) failed", failed)
	}
	return nil
}

func printResult(res updater.Result) {
	from := res.From
	if from == "" {
		from = "none"
	}
	switch res.Status {
	case updater.StatusUpdated:
		fmt.Printf("%s: updated %s -> release:%s\n", res.ID, from, res.Tag)
	case updater.StatusUpToDate:
		fmt.Printf("%s: up to date (release:%s)\n", res.ID, res.Tag)
	case updater.StatusSkippedLocal:
		fmt.Printf("%s: local build, skipped (use --force to replace)\n", res.ID)
	case updater.StatusDryRun:
		fmt.Printf("%s: would update %s -> release:%s\n", res.ID, from, res.Tag)
	default:
		fmt.Printf("%s: %s\n", res.ID, res.Status)
	}
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return n
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return d
}
