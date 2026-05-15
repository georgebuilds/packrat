package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/cli"
	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/deps"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: packrat-deps <repo-url>")
		os.Exit(1)
	}

	repoURL := os.Args[1]

	manifestPath, err := cli.ManifestPath()
	cli.FailOnError(err, "Error")

	manifest, err := config.LoadManifest(manifestPath)
	cli.FailOnError(err, "Error loading manifest %s", manifestPath)

	var targetRepo config.Repo
	found := false
	for _, repo := range manifest.Repos {
		if repo.URL == repoURL {
			targetRepo = repo
			found = true
			break
		}
	}

	if !found {
		fmt.Fprintf(os.Stderr, "Repo not found in manifest: %s\n", repoURL)
		os.Exit(1)
	}

	result, err := deps.Resolve(targetRepo, manifest.Settings.StorageBase)
	cli.FailOnError(err, "Error")

	fmt.Printf("Repository: %s\n", result.RepoURL)
	fmt.Printf("Plugins run: %v\n", result.PluginsRun)
	fmt.Printf("\nDependencies (%d):\n", len(result.Dependencies))

	for _, dep := range result.Dependencies {
		fmt.Printf("  %s: %s@%s\n", dep.Source, dep.Name, dep.Version)
	}

	if len(result.Errors) > 0 {
		fmt.Printf("\nErrors:\n")
		for _, err := range result.Errors {
			fmt.Printf("  %v\n", err)
		}
		os.Exit(1)
	}
}
