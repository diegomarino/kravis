// Package workspace finds the workspace a command runs on and keeps the
// local configuration of the person on this machine.
package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/diegomarino/kravis/internal/storage"
)

// Find returns the workspace to use: flagWorkspace (--workspace) when set,
// else envWorkspace (KRAVIS_WORKSPACE), else the nearest folder from start
// upwards that holds kravis.json. A bucket URL (s3://<bucket>/<prefix>) is
// returned as it is, and no folder is searched; a relative folder is taken
// from the current one. ok is false outside any workspace. The returned
// source is "flag", "environment" or "search".
func Find(start, flagWorkspace, envWorkspace string) (root, source string, ok bool) {
	for _, given := range []struct{ value, source string }{{flagWorkspace, "flag"}, {envWorkspace, "environment"}} {
		switch {
		case given.value == "":
		case strings.HasPrefix(given.value, storage.S3Scheme):
			return given.value, given.source, true
		default:
			if abs, err := filepath.Abs(given.value); err == nil {
				return abs, given.source, true
			}
			return given.value, given.source, true
		}
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", "", false
	}
	for {
		if info, err := os.Stat(filepath.Join(dir, "kravis.json")); err == nil && !info.IsDir() {
			return dir, "search", true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", false
		}
		dir = parent
	}
}

// ConfigPath is the local configuration file: $XDG_CONFIG_HOME/kravis/config.json,
// by default ~/.config/kravis/config.json, and %AppData%\kravis\config.json on
// Windows. It is never os.UserConfigDir, which points elsewhere on macOS.
func ConfigPath() (string, error) {
	home, _ := os.UserHomeDir()
	return configPath(runtime.GOOS, os.Getenv("XDG_CONFIG_HOME"), os.Getenv("APPDATA"), home)
}

func configPath(goos, xdg, appData, home string) (string, error) {
	var dir string
	switch {
	case goos == "windows" && appData != "":
		dir = appData
	case goos != "windows" && xdg != "":
		dir = xdg
	case home != "":
		dir = filepath.Join(home, ".config")
		if goos == "windows" {
			dir = filepath.Join(home, "AppData", "Roaming")
		}
	default:
		return "", errors.New("cannot find the local configuration folder: set HOME or XDG_CONFIG_HOME")
	}
	return filepath.Join(dir, "kravis", "config.json"), nil
}

// localConfig is the local configuration: each workspace ID's default actor.
type localConfig struct {
	Workspaces map[string]entry `json:"workspaces"`
}

type entry struct {
	Actor string `json:"actor"`
}

func unavailable(path string, err error) error {
	return fmt.Errorf("local configuration %s: %w", path, errors.Join(storage.ErrUnavailable, err))
}

func read() (localConfig, string, error) {
	path, err := ConfigPath()
	if err != nil {
		return localConfig{}, "", errors.Join(storage.ErrUnavailable, err)
	}
	var cfg localConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, path, nil
	}
	if err != nil {
		return cfg, path, unavailable(path, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, path, unavailable(path, err)
	}
	return cfg, path, nil
}

// DefaultActor returns the default actor stored for the workspace, or ""
// when there is none.
func DefaultActor(workspaceID string) (string, error) {
	cfg, _, err := read()
	return cfg.Workspaces[workspaceID].Actor, err
}

// SetDefaultActor stores the workspace's default actor and reports whether
// that changed the file. With onlyIfAbsent it keeps an actor that is already
// stored.
func SetDefaultActor(workspaceID, actor string, onlyIfAbsent bool) (changed bool, err error) {
	cfg, path, err := read()
	if err != nil {
		return false, err
	}
	have := cfg.Workspaces[workspaceID].Actor
	if have == actor || (onlyIfAbsent && have != "") {
		return false, nil
	}
	if cfg.Workspaces == nil {
		cfg.Workspaces = map[string]entry{}
	}
	cfg.Workspaces[workspaceID] = entry{Actor: actor}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return false, unavailable(path, err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*")
	if err != nil {
		return false, unavailable(path, err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), path)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return false, unavailable(path, werr)
	}
	return true, nil
}
