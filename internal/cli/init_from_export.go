package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
)

const initFromExportFlag = "from-export"

// addInitFromExportFlag registers --from-export on an init command.
func addInitFromExportFlag(cmd *cobra.Command) {
	cmd.Flags().String(initFromExportFlag, "", "Seed the project config from an export file (YAML or JSON). Only project.id, "+
		"project.fallback_mode, project.duplicate_id_strategy, storage.backend, storage.db_path, "+
		"output.format, output.color and git.track are taken from it; every other key is listed as "+
		"not applied. Explicit flags win over the file, the file over defaults. storage.db_path "+
		"is used only when relative and inside the project; otherwise the project keeps its own database, or pass --db-path or --global")
}

// seedKey is one config key init takes from an export file.
type seedKey struct {
	section, key string
	valid        func(v any) error
}

func (k seedKey) path() string { return k.section + "." + k.key }

// initSeedKeys is the closed set of keys `init --from-export` takes from a
// file. The file is untrusted input and a project config can hold keys
// that run commands (task.stale.hooks, tracks.plan_extractor), reach
// outside systems (sync, workspaces) or move where tlc writes (tracks.dir,
// recipe.dir, output.log_file, task.todo_file, ...). Only the settings
// init writes itself are taken, each validated; nothing else is ever
// written, whatever the file holds. Adding a key here is a deliberate,
// reviewed change.
var initSeedKeys = []seedKey{
	{"project", "id", validProjectID},
	{"project", "fallback_mode", oneOf("auto", "detected", "prompt")},
	{"project", "duplicate_id_strategy", oneOf("share", "unique", "prompt")},
	{"storage", "backend", oneOf("local", "sqlite")},
	{"storage", "db_path", validDBPath},
	{"output", "format", oneOf("table", "json", "yaml", "tls", "summary", "counters", "vtodo")},
	{"output", "color", isBool},
	{"git", "track", isBool},
}

func oneOf(allowed ...string) func(any) error {
	return func(v any) error {
		s, ok := v.(string)
		if ok {
			for _, a := range allowed {
				if s == a {
					return nil
				}
			}
		}
		return fmt.Errorf("%q is not one of %s", fmt.Sprint(v), strings.Join(allowed, ", "))
	}
}

func isBool(v any) error {
	if _, ok := v.(bool); !ok {
		return fmt.Errorf("%q is not a boolean", fmt.Sprint(v))
	}
	return nil
}

func validProjectID(v any) error {
	s, ok := v.(string)
	if !ok || s == "" || len(s) > 255 {
		return fmt.Errorf("%q is not a project id", fmt.Sprint(v))
	}
	if strings.HasPrefix(s, "/") || strings.Contains(s, `\`) {
		return fmt.Errorf("%q is not a project id", s)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%q is not a project id", s)
		}
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return fmt.Errorf("%q is not a project id", s)
		}
	}
	return nil
}

func validDBPath(v any) error {
	s, ok := v.(string)
	if !ok || s == "" || !filepath.IsLocal(s) {
		return fmt.Errorf("%q is not a relative path inside the project", fmt.Sprint(v))
	}
	// The sqlite driver reads `?`, `#`, `%` and a `file:` prefix as URI
	// syntax (connection parameters), not as part of a file name.
	if strings.ContainsAny(s, "?#%") || strings.HasPrefix(strings.ToLower(s), "file:") {
		return fmt.Errorf("%q contains database URI syntax (a question mark, hash, percent sign or file: prefix)", s)
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%q contains a control character", s)
		}
	}
	return nil
}

// initSeed holds the allowlisted, validated values of an export's config
// and the key paths that were left out.
type initSeed struct {
	values  map[[2]string]any
	skipped []string
}

// loadInitSeed reads the export named by --from-export. It returns nil when
// the flag is unset. A file that cannot be read, is not an export, has no
// config or carries an invalid allowlisted value is a usage error; callers
// run it before writing anything.
func loadInitSeed(cmd *cobra.Command) (*initSeed, error) {
	path, err := cmd.Flags().GetString(initFromExportFlag)
	if err != nil {
		return nil, fmt.Errorf("init: --from-export: %w", err)
	}
	if path == "" {
		return nil, nil //nolint:nilnil // no flag, no seed
	}
	data, err := os.ReadFile(path)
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
	cfg := normalizeConfigMap(exp.Config)

	seed := &initSeed{values: map[[2]string]any{}}
	taken := map[string]map[string]bool{}
	for _, k := range initSeedKeys {
		if taken[k.section] == nil {
			taken[k.section] = map[string]bool{}
		}
		taken[k.section][k.key] = true
		v, ok := configLookup(cfg, k.section, k.key)
		if !ok || v == nil {
			continue
		}
		if err := k.valid(v); err != nil {
			if k.key == "db_path" {
				if cmd.Flags().Changed("db-path") || cmd.Flags().Changed("global") {
					continue // the flag decides; the file's value is not used
				}
				return nil, output.UsageError(fmt.Sprintf(
					"init: --from-export: storage.db_path %s; pass --db-path or --global to say where the database lives", err))
			}
			return nil, output.UsageError(fmt.Sprintf("init: --from-export: %s: %v", k.path(), err))
		}
		seed.values[[2]string{k.section, k.key}] = v
	}

	for name, v := range cfg {
		if name == "version" { // init writes its own
			continue
		}
		keys, isSection := taken[name]
		sub, isMap := v.(map[string]any)
		if !isSection || !isMap {
			seed.skipped = append(seed.skipped, name)
			continue
		}
		for sk := range sub {
			if !keys[sk] {
				seed.skipped = append(seed.skipped, name+"."+sk)
			}
		}
	}
	sort.Strings(seed.skipped)
	return seed, nil
}

// projectID is the project id the file carries, or fallback.
func (s *initSeed) projectID(fallback string) string {
	if s == nil {
		return fallback
	}
	if id, ok := s.values[[2]string{"project", "id"}].(string); ok {
		return id
	}
	return fallback
}

// initFlagKeys maps the init flags that override the file to the config
// keys they set.
var initFlagKeys = map[string][2]string{
	"storage":               {"storage", "backend"},
	"db-path":               {"storage", "db_path"},
	"global":                {"storage", "db_path"},
	"fallback-mode":         {"project", "fallback_mode"},
	"duplicate-id-strategy": {"project", "duplicate_id_strategy"},
}

// overlay returns defaults with the file's allowlisted values laid over
// them and the explicitly passed flags over both. project.id stays the one
// init settled on, which already follows the file.
func (s *initSeed) overlay(cmd *cobra.Command, defaults map[string]interface{}) map[string]interface{} {
	out := make(map[string]any, len(defaults))
	for k, v := range defaults {
		out[k] = v
	}
	for key, v := range s.values {
		setConfigKey(out, key[0], key[1], v)
	}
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

// apply builds the final config from init's defaults plus the file's
// allowlisted values, then the explicitly passed flags over both, and
// lists the keys it did not take on stderr.
func (s *initSeed) apply(cmd *cobra.Command, defaults map[string]interface{}) map[string]interface{} {
	if s == nil {
		return defaults
	}
	s.printNotice(cmd)
	return s.overlay(cmd, defaults)
}

func (s *initSeed) printNotice(cmd *cobra.Command) {
	if len(s.skipped) == 0 {
		return
	}
	w := cmd.ErrOrStderr()
	_, _ = fmt.Fprintln(w, "notice: not applied from the export (copy by hand if the file is trusted):")
	for _, k := range s.skipped {
		_, _ = fmt.Fprintf(w, "  %q\n", k)
	}
}

// preview resolves the project id, storage backend and database path a
// real run would write, through the same overlay apply uses, and prints
// the not-applied notice. It returns in unchanged when there is no seed.
func (s *initSeed) preview(cmd *cobra.Command, in initPreviewInput) initPreviewInput {
	if s == nil {
		return in
	}
	s.printNotice(cmd)
	defaults := map[string]any{"storage": map[string]any{"backend": in.storageBackend}}
	if in.dbPath != "" {
		setConfigKey(defaults, "storage", "db_path", in.dbPath)
	}
	setConfigKey(defaults, "project", "id", s.projectID(""))
	out := s.overlay(cmd, defaults)
	if v, ok := configLookup(out, "storage", "backend"); ok {
		in.storageBackend, _ = v.(string) //nolint:errcheck // validated string
	}
	if v, ok := configLookup(out, "storage", "db_path"); ok {
		in.dbPath, _ = v.(string) //nolint:errcheck // validated string
	}
	in.projectID = s.projectID("")
	return in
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
