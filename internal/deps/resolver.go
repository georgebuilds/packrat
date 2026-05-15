package deps

import (
	"fmt"

	"github.com/georgebuilds/packrat/internal/config"
	"github.com/georgebuilds/packrat/internal/plugins"
	"github.com/georgebuilds/packrat/internal/storage"
)

type ResolveResult struct {
	RepoURL      string
	Dependencies []plugins.Dependency
	PluginsRun   []string
	Errors       []error
}

// ErrBareMirrorNoWorktree is returned by Resolve when dependency resolution
// is requested for a repo whose only on-disk form is a bare git mirror.
// Plugin detection inspects manifest files (package.json, go.mod, ...) on the
// filesystem; bare mirrors don't have a working tree, so detection cannot
// succeed without a separate checkout step.
var ErrBareMirrorNoWorktree = fmt.Errorf("dependency resolution requires a working tree but only a bare mirror is available")

// Resolve finds all dependencies for a repository by running matching plugins
// against the local mirror checkout.
//
// TODO(deps): bare mirrors have no working tree, so DetectPlugins never finds
// manifests. Either checkout a temporary worktree
// (git --work-tree=tmpdir checkout HEAD --) or use
// 'git ls-tree -r HEAD --name-only' to enumerate file paths and read their
// content via 'git show HEAD:<path>'. Currently this function is a no-op for
// bare repos.
func Resolve(repo config.Repo, storageBase string) (*ResolveResult, error) {
	mirrorPath, err := storage.MirrorPath(storageBase, repo.URL)
	if err != nil {
		return nil, err
	}

	result := &ResolveResult{
		RepoURL: repo.URL,
	}

	// If the caller asked for dependency resolution at all, surface the
	// bare-mirror limitation explicitly instead of returning an empty result
	// that looks like success. Callers that did not opt in (no
	// DependencyPlugins and ResolveDeps == false) get the trivial empty
	// result with no error, preserving the no-op contract for the common
	// case.
	if !repo.ResolveDeps && len(repo.DependencyPlugins) == 0 {
		return result, nil
	}

	var pluginsToRun []plugins.PluginMatch

	if len(repo.DependencyPlugins) > 0 {
		detected := plugins.DetectPlugins(mirrorPath)
		byName := make(map[string]plugins.PluginMatch, len(detected))
		for _, m := range detected {
			byName[m.Plugin] = m
		}
		for _, pluginName := range repo.DependencyPlugins {
			if m, ok := byName[pluginName]; ok {
				pluginsToRun = append(pluginsToRun, m)
			}
		}
	} else if repo.ResolveDeps {
		pluginsToRun = plugins.DetectPlugins(mirrorPath)
	}

	if len(pluginsToRun) == 0 {
		return result, fmt.Errorf("%s: %w", repo.URL, ErrBareMirrorNoWorktree)
	}

	for _, match := range pluginsToRun {
		pluginResult, err := plugins.Execute(
			match.Plugin,
			mirrorPath,
			match.ManifestFile,
			storageBase,
		)

		result.PluginsRun = append(result.PluginsRun, match.Plugin)

		if err != nil {
			result.Errors = append(result.Errors, err)
			continue
		}

		result.Dependencies = append(result.Dependencies, pluginResult.Dependencies...)
	}

	return result, nil
}
