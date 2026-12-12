package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
)

const initFromExportFlag = "from-export"

// addInitFromExportFlag registers --from-export on an init command.
func addInitFromExportFlag(cmd *cobra.Command) {
	cmd.Flags().String(initFromExportFlag, "", "Create the project config from the config of an export file "+
		"(YAML or JSON); explicit flags win over the file, the file over defaults; "+
		"storage.db_path is applied as written, relative stays relative")
}

// initSeed is the project config carried by an export file.
type initSeed struct {
	cfg map[string]any
}

// loadInitSeed reads the export named by --from-export. It returns nil when
// the flag is unset. A file that cannot be read, is not an export or has no
// config is a usage error; callers run it before writing anything.
func loadInitSeed(cmd *cobra.Command) (*initSeed, error) {
	path, err := cmd.Flags().GetString(initFromExportFlag)
	if err != nil || path == "" {
		return nil, nil //nolint:nilnil // no flag, no seed
	}
	data, err := os.ReadFile(path) //nolint:gosec // path is the user's own export file
	if err != nil {
		return nil, output.UsageError(fmt.Sprintf("init: --from-export: cannot read %s: %v", path, err))
	}
	var exp core.ProjectExport
	if err := yaml.Unmarshal(data, &exp); err != nil || exp.Version == "" {
		return nil, output.UsageError(fmt.Sprintf("init: --from-export: %s is not a project export", path))
	}
	if len(exp.Config) == 0 {
		return nil, output.UsageError(fmt.Sprintf("init: --from-export: %s has no config (exported before configs were included)", path))
	}
	return &initSeed{cfg: normalizeConfigValue(exp.Config).(map[string]any)}, nil //nolint:forcetypeassert // map in, map out
}

// projectID is the project id the file carries, or fallback.
func (s *initSeed) projectID(fallback string) string {
	if s == nil {
		return fallback
	}
	if id, ok := configLookup(s.cfg, "project", "id"); ok {
		if str, isStr := id.(string); isStr && str != "" {
			return str
		}
	}
	return fallback
}

// initFlagKeys maps the init flags that override the file to the config
// keys they set.
var initFlagKeys = map[string][2]string{
	"storage":               {"storage", "backend"},
	"db-path":               {"storage", "db_path"},
	"fallback-mode":         {"project", "fallback_mode"},
	"duplicate-id-strategy": {"project", "duplicate_id_strategy"},
}

// apply builds the final config: the file's values over defaults, then the
// explicitly passed flags over both. project.id stays the one init settled
// on, which already follows the file.
func (s *initSeed) apply(cmd *cobra.Command, defaults map[string]interface{}) map[string]interface{} {
	if s == nil {
		return defaults
	}
	out := mergeConfigMaps(defaults, s.cfg)
	for flag, key := range initFlagKeys {
		if !cmd.Flags().Changed(flag) {
			continue
		}
		if v, ok := configLookup(defaults, key[0], key[1]); ok {
			setConfigKey(out, key[0], key[1], v)
		}
	}
	if id, ok := configLookup(defaults, "project", "id"); ok {
		setConfigKey(out, "project", "id", id)
	}
	return out
}

// mergeConfigMaps returns base with every key of over laid on top,
// descending into mappings present on both sides.
func mergeConfigMaps(base, over map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(over))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		bm, baseIsMap := out[k].(map[string]interface{})
		om, overIsMap := v.(map[string]any)
		if baseIsMap && overIsMap {
			out[k] = mergeConfigMaps(bm, om)
			continue
		}
		out[k] = v
	}
	return out
}

func setConfigKey(m map[string]any, section, key string, v any) {
	sec, ok := m[section].(map[string]any)
	if !ok {
		sec = map[string]any{}
	} else {
		cp := make(map[string]any, len(sec)+1)
		for k, val := range sec {
			cp[k] = val
		}
		sec = cp
	}
	sec[key] = v
	m[section] = sec
}
