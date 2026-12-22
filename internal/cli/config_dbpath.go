package cli

import (
	"os"
	"path/filepath"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/tlc/internal/config"
)

// A relative storage.db_path set by a project config names a file under
// the project root: the directory holding .tlc/ (standalone) or .hop/
// (hop hub), or the directory of a flat .tlc.yaml. It does not mean
// "relative to wherever the command was run": the same config must open
// the same database from the root, from a subdirectory and with -C.
//
// The anchor is kept beside viper rather than written into it: viper's
// merged settings are what `config set` writes back to disk, and an
// absolute path baked into the file would break the file's portability.
// Values that come from anywhere else — an environment variable, a
// `-c key=value` override, the user config — keep their ordinary meaning.
var (
	projectDBPathRaw  string // storage.db_path exactly as the closest project config wrote it
	projectDBPathRoot string // project root that config anchors it at
	// dbPathOverridden is set when a `-c storage.db_path=...` override is
	// in force; the project config is then not the source of the value.
	dbPathOverridden bool
)

// recordProjectDBPath remembers the closest project config that sets
// storage.db_path. configs is closest first, as resolveProjectConfigs
// returns it. Called on every initConfig so a previous run never leaks.
func recordProjectDBPath(configs []string) {
	for _, path := range configs {
		raw := readConfigFileDBPath(path)
		if raw == "" {
			continue
		}
		projectDBPathRaw = raw
		projectDBPathRoot = projectRootOfConfigFile(path)
		return
	}
}

// projectRootOfConfigFile maps a project config file to the project root
// its relative paths are anchored at.
func projectRootOfConfigFile(path string) string {
	dir := filepath.Dir(path)
	if filepath.Base(path) == "config.yaml" {
		return config.ProjectRootFromConfigDir(dir)
	}
	// Flat files: .tlc.yaml sits in the root; .hop/tlc.yaml in .hop/.
	if filepath.Base(dir) == ".hop" {
		return filepath.Dir(dir)
	}
	return dir
}

func readConfigFileDBPath(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Storage struct {
			DBPath string `yaml:"db_path"`
		} `yaml:"storage"`
		Flat string `yaml:"storage.db_path"`
	}
	if yaml.Unmarshal(raw, &doc) != nil {
		return ""
	}
	if doc.Storage.DBPath != "" {
		return doc.Storage.DBPath
	}
	return doc.Flat
}

// resolveStorageDBPath makes p absolute when it is the relative value the
// closest project config set, anchoring it at that project's root. Any
// other value is returned unchanged.
func resolveStorageDBPath(p string) string {
	// The environment and -c key=value beat the project config; a value
	// from either keeps its working-directory meaning even when it spells
	// the same string as the config's.
	if os.Getenv("TLC_STORAGE_DB_PATH") != "" || dbPathOverridden {
		return p
	}
	if p == "" || filepath.IsAbs(p) || projectDBPathRoot == "" || p != projectDBPathRaw {
		return p
	}
	return filepath.Clean(filepath.Join(projectDBPathRoot, p))
}

// storageDBPath is the configured storage.db_path, resolved. Every reader
// of the key goes through it so none disagrees with the database that
// getStorageRaw actually opens.
func storageDBPath() string {
	return resolveStorageDBPath(viper.GetString("storage.db_path"))
}

// displayConfigValue is what `config get` and `config list` print: the
// resolved value for storage.db_path, the stored value for every other key.
func displayConfigValue(key string) any {
	if key == "storage.db_path" {
		return storageDBPath()
	}
	return viper.Get(key)
}
