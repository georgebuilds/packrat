package main

import (
	"fmt"
	"os"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/deps"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: packrat-deps <repo-url>")
		os.Exit(1)
	}

	repoURL := os.Args[1]

	manifestPath, err := config.DefaultManifestPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	manifest, err := config.LoadManifest(manifestPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading manifest %s: %v\n", manifestPath, err)
		os.Exit(1)
	}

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
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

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
