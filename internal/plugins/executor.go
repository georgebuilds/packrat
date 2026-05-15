package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/georgebuilds/packrat/internal/storage"
)

type Dependency struct {
	Source  string `json:"source"`
	Name    string `json:"name"`
	Version string `json:"version"`
	URL     string `json:"url,omitempty"`
}

type PluginResult struct {
	Dependencies []Dependency           `json:"dependencies"`
	Metadata     map[string]interface{} `json:"metadata,omitempty"`
}

type PluginError struct {
	Plugin string
	Err    error
}

func (e *PluginError) Error() string {
	return fmt.Sprintf("plugin %s: %v", e.Plugin, e.Err)
}

func (e *PluginError) Unwrap() error {
	return e.Err
}

// Execute runs a plugin and returns parsed results.
// Exit codes: 0 = success, 1 = error, 2 = skip (returns empty result).
func Execute(pluginName, repoPath, manifestFile, storageBase string) (*PluginResult, error) {
	pluginPath, err := findPlugin(pluginName)
	if err != nil {
		return nil, &PluginError{pluginName, err}
	}
	if pluginPath == "" {
		return nil, &PluginError{pluginName, fmt.Errorf("plugin not found")}
	}

	cmd := exec.Command(pluginPath)
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("PACKRAT_REPO_PATH=%s", repoPath),
		fmt.Sprintf("PACKRAT_MANIFEST_FILE=%s", manifestFile),
		fmt.Sprintf("PACKRAT_STORAGE_BASE=%s", storageBase),
	)

	stdout, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			if exitErr.ExitCode() == 2 {
				return &PluginResult{Dependencies: []Dependency{}}, nil
			}
			stderr := string(exitErr.Stderr)
			if stderr == "" {
				stderr = exitErr.Error()
			}
			return nil, &PluginError{pluginName, fmt.Errorf("%s", stderr)}
		}
		return nil, &PluginError{pluginName, err}
	}

	var result PluginResult
	if err := json.Unmarshal(stdout, &result); err != nil {
		return nil, &PluginError{pluginName, fmt.Errorf("invalid JSON output: %w", err)}
	}

	return &result, nil
}

// findPlugin searches for plugin in user dir, then built-in dir.
// User plugins take precedence over built-in. The plugin name is validated as
// a single safe path segment so that values containing "/" or ".." cannot be
// used to execute arbitrary scripts outside the plugin directories.
func findPlugin(name string) (string, error) {
	if _, err := storage.SafeSegment(name); err != nil {
		return "", fmt.Errorf("invalid plugin name %q: %w", name, err)
	}

	home, _ := os.UserHomeDir()
	if home != "" {
		userPath := filepath.Join(home, ".packrat", "plugins", name+".sh")
		if fileExists(userPath) && isExecutable(userPath) {
			return userPath, nil
		}
	}

	builtinDir := getBuiltinPluginDir()
	if builtinDir != "" {
		builtinPath := filepath.Join(builtinDir, name+".sh")
		if fileExists(builtinPath) && isExecutable(builtinPath) {
			return builtinPath, nil
		}
	}

	return "", nil
}

// getBuiltinPluginDir returns the directory packrat searches for built-in
// plugin scripts. Resolution order:
//
//  1. PACKRAT_DEV_PLUGINS env var (explicit user override).
//  2. <exeDir>/../share/packrat/plugins, the standard unix install layout.
//
// We deliberately do NOT fall back to <exeDir>/plugins: when packrat is
// installed under e.g. /usr/local/bin, that path is world-relevant and any
// user with write access could drop in a malicious script that runs as the
// invoking user. Developers who want to run packrat against an in-tree
// plugin set should set PACKRAT_DEV_PLUGINS explicitly.
func getBuiltinPluginDir() string {
	if devPath := os.Getenv("PACKRAT_DEV_PLUGINS"); devPath != "" {
		return devPath
	}

	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exeDir := filepath.Dir(exe)

	unixPath := filepath.Join(exeDir, "..", "share", "packrat", "plugins")
	if dirExists(unixPath) {
		return unixPath
	}

	return ""
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode()&0111 != 0
}
