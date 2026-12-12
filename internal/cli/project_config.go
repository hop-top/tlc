package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
)

// readConfigFile parses a project config file into a mapping with string
// keys at every level. A missing or empty file yields a nil map.
func readConfigFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(raw) == 0 {
		return nil, nil
	}
	return normalizeConfigMap(raw), nil
}

// normalizeConfigMap is normalizeConfigValue for a top-level mapping.
func normalizeConfigMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = normalizeConfigValue(v)
	}
	return out
}

// normalizeConfigValue rewrites every mapping to string keys so the value
// marshals as JSON as well as YAML.
func normalizeConfigValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[k] = normalizeConfigValue(val)
		}
		return out
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalizeConfigValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = normalizeConfigValue(val)
		}
		return out
	default:
		return v
	}
}

// exportProjectConfig returns the project's own config file, exactly as it
// stands, for an export. It is nil when no project config dir resolves or
// holds a config.yaml; an unreadable file is warned about and left out so
// the rest of the export still succeeds.
func exportProjectConfig(stderr io.Writer, configDir string) map[string]any {
	if configDir == "" {
		return nil
	}
	cfg, err := readConfigFile(filepath.Join(configDir, "config.yaml"))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "warning: project config not exported: %v\n", err)
		return nil
	}
	return cfg
}

// currentProjectConfig returns the config of the project the command runs
// in: the resolved config dir's config.yaml, else a config file in the
// invocation directory. ok is false when there is none.
func currentProjectConfig() (cfg map[string]any, ok bool) {
	if dir := resolveConfigDir(); dir != "" {
		p := filepath.Join(dir, "config.yaml")
		if _, err := os.Stat(p); err == nil {
			cfg, _ = readConfigFile(p) //nolint:errcheck // an unreadable config compares as empty
			return cfg, true
		}
	}
	if p, _, found := config.ExistingLocalConfig(InvocationDir()); found {
		cfg, _ = readConfigFile(p) //nolint:errcheck // an unreadable config compares as empty
		return cfg, true
	}
	return nil, false
}

// configLookup reads a dotted path from a nested mapping.
func configLookup(m map[string]any, path ...string) (any, bool) {
	var cur any = m
	for _, k := range path {
		mm, isMap := cur.(map[string]any)
		if !isMap {
			return nil, false
		}
		v, found := mm[k]
		if !found {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

// warnExportConfig tells the user when the export's project config would
// point the project somewhere else than the current one. Warnings only: the
// import itself is not affected.
func warnExportConfig(w io.Writer, file string, exp *core.ProjectExport) {
	if len(exp.Config) == 0 {
		return
	}
	current, ok := currentProjectConfig()
	if !ok {
		_, _ = fmt.Fprintf(w, "warning: no project config in this directory; the export carries one\n"+
			"hint: recreate it first with: tlc init --from-export %s\n", file)
		return
	}

	var keys []string
	seen := map[string]bool{}
	for _, m := range []map[string]any{exp.Config, current} {
		if st, isMap := m["storage"].(map[string]any); isMap {
			for k := range st {
				if !seen[k] {
					seen[k] = true
					keys = append(keys, "storage."+k)
				}
			}
		}
	}
	sort.Strings(keys)

	differs := false
	for _, key := range keys {
		path := splitConfigKey(key)
		have, haveOK := configLookup(current, path...)
		want, wantOK := configLookup(exp.Config, path...)
		if haveOK == wantOK && fmt.Sprint(have) == fmt.Sprint(want) {
			continue
		}
		differs = true
		_, _ = fmt.Fprintf(w, "warning: %s differs: this project has %s, the export has %s\n",
			key, describeConfigValue(have, haveOK), describeConfigValue(want, wantOK))
	}
	if differs {
		_, _ = fmt.Fprintf(w, "hint: align the project config with: tlc init --force --from-export %s\n", file)
	}
}

// checkExportProjectID refuses an export whose project_id differs from the
// id of the project the command runs in: its rows would be written under
// the file's id, where the current project never finds them. Nothing is
// checked when no project resolves or either id is empty.
func checkExportProjectID(file string, exp *core.ProjectExport) error {
	det := core.DetectProject()
	if det == nil || !det.InProject || det.ProjectID == "" || exp.ProjectID == "" {
		return nil
	}
	if det.ProjectID == exp.ProjectID {
		return nil
	}
	msg := fmt.Sprintf("project import: %s belongs to project %q, this project is %q",
		file, exp.ProjectID, det.ProjectID)
	if len(exp.Config) > 0 {
		msg += "; recreate the config with: tlc init --force --from-export " + file
	}
	return output.UsageError(msg)
}

func splitConfigKey(key string) []string {
	for i := 0; i < len(key); i++ {
		if key[i] == '.' {
			return []string{key[:i], key[i+1:]}
		}
	}
	return []string{key}
}

func describeConfigValue(v any, ok bool) string {
	if !ok {
		return "(unset)"
	}
	return fmt.Sprintf("%q", fmt.Sprint(v))
}
