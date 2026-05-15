package deps

import (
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

// Resolve finds all dependencies for a repository by running matching plugins
// against the local mirror checkout.
func Resolve(repo config.Repo, storageBase string) (*ResolveResult, error) {
	mirrorPath, err := storage.MirrorPath(storageBase, repo.URL)
	if err != nil {
		return nil, err
	}

	result := &ResolveResult{
		RepoURL: repo.URL,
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
