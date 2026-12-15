package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/georgebuilds/packrat/internal/config"
)

func TestSyncReportsItemErrorsInQuietMode(t *testing.T) {
	if os.Getenv("PACKRAT_TEST_QUIET_SYNC") == "1" {
		runSync([]string{"--quiet"})
		return
	}
	for _, source := range []string{"git", "ipfs", "wiki", "rss", "osm"} {
		t.Run(source, func(t *testing.T) {
			home := t.TempDir()
			path := filepath.Join(home, ".packrat", "packrat.toml")
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				t.Fatal(err)
			}
			m := &config.Manifest{Settings: config.Settings{StorageBase: filepath.Join(home, "archive")}}
			switch source {
			case "git":
				m.Repos = []config.Repo{{URL: ":", Enabled: true}}
			case "ipfs":
				m.Snapshots = []config.Snapshot{{URL: ":", Enabled: true}}
			case "wiki":
				m.WikiPages = []config.WikiPage{{URL: ":", Enabled: true}}
			case "rss":
				m.Feeds = []config.Feed{{URL: ":", Enabled: true}}
			case "osm":
				m.OSMRegions = []config.OSMRegion{{Name: "Missing URL", Source: "custom", Enabled: true}}
			}
			if err := config.WriteManifest(path, m); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestSyncReportsItemErrorsInQuietMode$")
			homeKey := "HOME"
			if runtime.GOOS == "windows" {
				homeKey = "USERPROFILE"
			}
			cmd.Env = append(os.Environ(), "PACKRAT_TEST_QUIET_SYNC=1", homeKey+"="+home)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 || len(out) != 0 {
				t.Fatalf("quiet sync output %q, exit %v", out, err)
			}
		})
	}
}

func TestSyncPrintsGitRepoErrorsToStderr(t *testing.T) {
	if os.Getenv("PACKRAT_TEST_GIT_SYNC_ERR") == "1" {
		runSync(nil)
		return
	}
	home := t.TempDir()
	path := filepath.Join(home, ".packrat", "packrat.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &config.Manifest{
		Settings: config.Settings{StorageBase: filepath.Join(home, "archive")},
		Repos:    []config.Repo{{URL: ":", Enabled: true}},
	}
	if err := config.WriteManifest(path, m); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSyncPrintsGitRepoErrorsToStderr$")
	homeKey := "HOME"
	if runtime.GOOS == "windows" {
		homeKey = "USERPROFILE"
	}
	cmd.Env = append(os.Environ(), "PACKRAT_TEST_GIT_SYNC_ERR=1", homeKey+"="+home)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got err=%v stderr=%q", err, stderr.String())
	}
	if !strings.Contains(stderr.String(), "git sync error:") {
		t.Fatalf("expected stderr to include git sync error diagnostic, got %q", stderr.String())
	}
}
