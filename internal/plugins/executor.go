package plugins

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	pluginPath := findPlugin(pluginName)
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
// User plugins take precedence over built-in.
func findPlugin(name string) string {
	home, _ := os.UserHomeDir()
	userPath := filepath.Join(home, ".packrat", "plugins", name+".sh")
	if fileExists(userPath) && isExecutable(userPath) {
		return userPath
	}

	builtinPath := filepath.Join(getBuiltinPluginDir(), name+".sh")
	if fileExists(builtinPath) && isExecutable(builtinPath) {
		return builtinPath
	}

	return ""
}

func getBuiltinPluginDir() string {
	if devPath := os.Getenv("PACKRAT_DEV_PLUGINS"); devPath != "" {
		return devPath
	}

	exe, _ := os.Executable()
	exeDir := filepath.Dir(exe)

	unixPath := filepath.Join(exeDir, "..", "share", "packrat", "plugins")
	if dirExists(unixPath) {
		return unixPath
	}

	return filepath.Join(exeDir, "plugins")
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
