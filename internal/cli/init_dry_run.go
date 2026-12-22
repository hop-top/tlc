package cli

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	kitcli "hop.top/kit/go/console/cli"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
)

// initPreviewInput is what runInit has resolved by the time it would
// start writing: the invocation directory, the layout, and the flag
// values. previewInit reports from these alone.
type initPreviewInput struct {
	cwd, configDir, configDirName string
	mode                          config.EntryMode
	force                         bool
	storageBackend, dbPath        string
	fallbackMode                  string
	duplicateIDStrategy           string
	// projectID is the id an export file supplies; empty means detect.
	projectID string
}

// previewLine is one row of the preview: a label for the text form and,
// for --format json|yaml, the effect the same row stands for.
type previewLine struct {
	label  string
	text   string
	effect *kitcli.Effect
	// detail replaces text as the effect's detail when set.
	detail string
}

// previewInit reports what a real `tlc init` would write, and writes
// nothing: no config dir, no config.yaml, no .gitignore, no database, no
// registry row.
//
// It runs after runInit's refusals (conflicting layouts, an existing
// config without --force), so a dry run fails exactly where the real run
// fails. Where the real run would ask a question it takes the answer a
// non-interactive run takes and says so.
func previewInit(cmd *cobra.Command, in initPreviewInput) error {
	configFile := filepath.Join(in.configDir, "config.yaml")
	var lines []previewLine
	var warnings []string

	// Config file.
	cfgKind, cfgText := "create", "create "+configFile
	if _, err := os.Stat(configFile); err == nil {
		cfgKind, cfgText = "update", "overwrite existing "+configFile
	}
	lines = append(lines, previewLine{
		label: "Config", text: cfgText,
		effect: &kitcli.Effect{Kind: cfgKind, Target: "file:" + configFile, Reversible: cfgKind == "create"},
	})

	// Project id, with the duplicate-id decision a real run makes.
	registryDB := registryDatabasePath()
	detectedID := in.projectID
	if detectedID == "" {
		detectedID = core.DetectProjectID()
	}
	finalID, idNote := previewProjectID(cmd, in, registryDB, detectedID, &warnings)
	lines = append(lines, previewLine{label: "Project ID", text: finalID + idNote})

	// Storage.
	backend := in.storageBackend
	dbText := newConfigDatabaseText(in, configFile)
	lines = append(lines, previewLine{
		label: "Storage",
		text:  fmt.Sprintf("%s, database %s", backend, dbText),
	})
	lines[0].detail = fmt.Sprintf("%s project.id=%s storage.backend=%s database=%s",
		cfgText, finalID, backend, dbText)

	// .gitignore changes.
	track, err := shouldTrackTLC(cmd)
	if err != nil {
		return fmt.Errorf("failed to determine track setting: %w", err)
	}
	lines = append(lines, previewGitignore(cmd, in, track)...)

	// Registry.
	lines = append(lines, previewRegistry(in, registryDB, finalID, configFile))

	if structuredPreview(cmd) {
		plan := kitcli.Plan{Warnings: warnings}
		for _, l := range lines {
			if l.effect != nil {
				e := *l.effect
				e.Detail = l.text
				if l.detail != "" {
					e.Detail = l.detail
				}
				plan.Effects = append(plan.Effects, e)
			}
		}
		if err := kitcli.RenderPlan(cmd, plan); err != nil {
			return fmt.Errorf("render plan: %w", err)
		}
		return nil
	}
	printInitPreview(cmd.OutOrStdout(), in.cwd, lines, warnings)
	return nil
}

// structuredPreview reports whether the dry run renders as kit's plan
// document, the way `task create --dry-run` and `track create --dry-run`
// do under --format json|yaml.
func structuredPreview(cmd *cobra.Command) bool {
	ro, err := resolveRecordOpts(cmd, nil)
	if err != nil {
		return false
	}
	if ro.format != formatJSON && ro.format != formatYAML {
		return false
	}
	if f := cmd.Flags().Lookup("format"); f != nil && f.Value.String() != ro.format {
		_ = f.Value.Set(ro.format) //nolint:errcheck // json and yaml are always accepted
	}
	return true
}

func printInitPreview(w io.Writer, cwd string, lines []previewLine, warnings []string) {
	_, _ = fmt.Fprintf(w, "Dry run — would initialize TLC in %s\n", cwd)
	for _, l := range lines {
		_, _ = fmt.Fprintf(w, "  %-11s %s\n", l.label+":", l.text)
	}
	for _, msg := range warnings {
		_, _ = fmt.Fprintf(w, "  Note:       %s\n", msg)
	}
}

// newConfigDatabaseText describes the database the config a real run
// writes resolves to, and what that run drops from the config it replaces.
//
// It is not the registry database: the effective viper value includes the
// project config about to be overwritten, so a path that file sets would
// be reported for a config that no longer sets it.
func newConfigDatabaseText(in initPreviewInput, configFile string) string {
	old := existingConfigDBPath(configFile)
	var text string
	switch {
	case in.dbPath != "":
		text = in.dbPath
		if old != "" && old != in.dbPath {
			text += fmt.Sprintf(" (replaces storage.db_path %q in the current config)", old)
		}
		return text
	default:
		inherited := inheritedDBPath(configFile)
		if inherited != "" {
			text = inherited + " (from the environment or another config)"
		} else {
			text = filepath.Join(config.UserDataDir(), "db.sqlite") + " (global default)"
		}
	}
	if old != "" {
		text += fmt.Sprintf(" (storage.db_path %q in the current config is dropped)", old)
	}
	return text
}

// existingConfigDBPath reads storage.db_path from the config file a
// real run would overwrite; "" when absent or unreadable.
func existingConfigDBPath(configFile string) string {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return ""
	}
	var doc struct {
		Storage struct {
			DBPath string `yaml:"db_path"`
		} `yaml:"storage"`
	}
	if yaml.Unmarshal(data, &doc) != nil {
		return ""
	}
	return doc.Storage.DBPath
}

// inheritedDBPath resolves storage.db_path the way initConfig layers it,
// leaving out the project config that is about to be replaced: the
// environment, then the user and system config, then any other project
// config in the cascade.
func inheritedDBPath(replaced string) string {
	v := viper.New()
	v.SetEnvPrefix("TLC")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	v.SetConfigType("yaml")
	v.SetConfigName("config")
	if dir, err := config.UserConfigDir(); err == nil {
		v.AddConfigPath(dir)
	}
	v.AddConfigPath(config.SystemConfigDir())
	_ = v.ReadInConfig() //nolint:errcheck // an absent base config is normal
	if cwd, err := os.Getwd(); err == nil {
		configs, _ := resolveProjectConfigs(cwd, resolveProjectConfigBoundary(cwd), config.DetectMode()) //nolint:errcheck // a conflict was refused before the preview
		for i := len(configs) - 1; i >= 0; i-- {
			if filepath.Clean(configs[i]) == filepath.Clean(replaced) {
				continue
			}
			v.SetConfigFile(configs[i])
			_ = v.MergeInConfig() //nolint:errcheck // unreadable layers are skipped, as initConfig does
		}
	}
	return v.GetString("storage.db_path")
}

// resolvedInitDBPath is the database the project's tasks will live in
// once init has written its config: --db-path when given, else
// whatever storage.db_path resolves to without the project config init
// is about to replace, else the global default. This is what the
// registry row must record. A project whose config resolves to the
// global database used to be registered at its (never created) local
// .tlc/db.sqlite, so every cross-project reference to it looked up an
// empty database.
//
// A relative path is made absolute against cwd, the directory init was
// invoked from, so the row means the same thing to every later reader.
func resolvedInitDBPath(cwd, flagPath, configFile string) string {
	p := flagPath
	if p == "" {
		p = viper.GetString("storage.db_path")
		// The value came from the config init is replacing; the new
		// config will not carry it, so look beneath it.
		if old := existingConfigDBPath(configFile); old != "" && old == p {
			p = inheritedDBPath(configFile)
		}
	}
	if p == "" {
		p = filepath.Join(config.UserDataDir(), "db.sqlite")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	return filepath.Clean(p)
}

// registryDatabasePath is the database a real run registers the project
// in: storage.db_path, else the global data dir (getStorageRaw's rule).
func registryDatabasePath() string {
	if p := viper.GetString("storage.db_path"); p != "" {
		return p
	}
	return filepath.Join(config.UserDataDir(), dbFileName())
}

// previewProjectID mirrors the duplicate-id decision in runInit using
// read-only database access. It returns the id a real run would record
// and a parenthetical saying why when that is not the detected id.
func previewProjectID(
	cmd *cobra.Command, in initPreviewInput, registryDB, detectedID string, warnings *[]string,
) (id, note string) {
	if viper.GetString("storage.backend") != backendSQLite || !projectHasTasks(registryDB, detectedID) {
		return detectedID, ""
	}
	switch resolveDuplicateIDStrategy(in.duplicateIDStrategy) {
	case strategyShare:
		return detectedID, " (shares the existing project)"
	case "unique":
		return uniqueProjectID(detectedID, func(c string) bool { return projectHasTasks(registryDB, c) }),
			fmt.Sprintf(" (unique: %s already has tasks)", detectedID)
	case "prompt":
		if cmd.Flags().Changed("duplicate-id-strategy") {
			return detectedID, " (shares the existing project; prompt strategy kept for later)"
		}
		*warnings = append(*warnings, fmt.Sprintf(
			"a real run asks how to handle the existing project %q when a terminal is attached; "+
				"a dry run never asks and takes the non-interactive answer (share)", detectedID))
		return detectedID, " (shares the existing project, non-interactive answer)"
	}
	return detectedID, ""
}

// previewGitignore reports the repo-level .gitignore and the config
// dir's own .gitignore a real run would touch.
func previewGitignore(cmd *cobra.Command, in initPreviewInput, track bool) []previewLine {
	var out []previewLine

	if _, err := os.Stat(filepath.Join(in.cwd, ".git")); err == nil {
		entry := in.configDirName + "/"
		path := filepath.Join(in.cwd, ".gitignore")
		content, readErr := os.ReadFile(path)
		exists := readErr == nil
		var text, kind string
		switch {
		case track && strings.Contains(string(content), entry):
			text = path + " already lists " + entry
		case track && exists:
			text, kind = "append "+entry+" to "+path, "update"
		case track:
			text, kind = "create "+path+" with "+entry, "create"
		case exists:
			text = path + " left unchanged (" + trackReason(cmd) + ")"
		default:
			text, kind = "create empty "+path+" ("+trackReason(cmd)+")", "create"
		}
		l := previewLine{label: ".gitignore", text: text}
		if kind != "" {
			l.effect = &kitcli.Effect{Kind: kind, Target: "file:" + path, Reversible: true}
		}
		out = append(out, l)
	}

	inner := filepath.Join(in.configDir, ".gitignore")
	content, readErr := os.ReadFile(inner)
	switch {
	case readErr == nil && strings.Contains(string(content), "tasks/"):
		out = append(out, previewLine{label: ".gitignore", text: inner + " already lists tasks/"})
	case readErr == nil:
		out = append(out, previewLine{
			label: ".gitignore", text: "append tasks/ to " + inner,
			effect: &kitcli.Effect{Kind: "update", Target: "file:" + inner, Reversible: true},
		})
	default:
		out = append(out, previewLine{
			label: ".gitignore", text: "create " + inner + " with tasks/",
			effect: &kitcli.Effect{Kind: "create", Target: "file:" + inner, Reversible: true},
		})
	}
	return out
}

// trackReason says why the .tlc/ entry is not added: the flag or config
// that decided it, or the non-interactive answer a dry run takes in place
// of the "Add .tlc/ to .gitignore?" question.
func trackReason(cmd *cobra.Command) string {
	switch {
	case cmd.Flags().Changed("no-track"):
		return "--no-track"
	case cmd.Flags().Changed("track"), viper.IsSet("git.track"):
		return "git.track is off"
	}
	return "non-interactive answer: not asked under --dry-run, defaults to no"
}

// previewRegistry reports the project registry row a real run writes.
func previewRegistry(in initPreviewInput, registryDB, projectID, configFile string) previewLine {
	target := "project:" + projectID
	if viper.GetString("storage.backend") != backendSQLite {
		return previewLine{label: "Registry", text: "none (unsupported global storage backend)"}
	}
	projDB := resolvedInitDBPath(in.cwd, in.dbPath, configFile)
	registered := registeredProjectPath(registryDB, projectID)
	switch {
	case registered != "":
		return previewLine{
			label: "Registry",
			text:  fmt.Sprintf("reconnect %s in %s (db_path %s -> %s)", projectID, registryDB, registered, projDB),
			effect: &kitcli.Effect{
				Kind: "update", Target: target, Reversible: true,
			},
		}
	case !fileExists(registryDB):
		return previewLine{
			label: "Registry",
			text:  fmt.Sprintf("create %s and register %s (db_path %s)", registryDB, projectID, projDB),
			effect: &kitcli.Effect{
				Kind: "create", Target: target, Reversible: true,
			},
		}
	}
	return previewLine{
		label: "Registry",
		text:  fmt.Sprintf("register %s in %s (db_path %s)", projectID, registryDB, projDB),
		effect: &kitcli.Effect{
			Kind: "create", Target: target, Reversible: true,
		},
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// openReadOnly opens an existing database without creating, migrating
// or backing it up. A missing file is an error, not a new database.
//
// immutable=1 rather than mode=ro: a read-only connection to a WAL
// database still creates the -shm and -wal sidecars, and nothing deletes
// them afterwards, which is a write. The cost is that pages still in a
// live writer's WAL are not seen; a preview tolerates that.
func openReadOnly(path string) (*sql.DB, error) {
	if !fileExists(path) {
		return nil, os.ErrNotExist
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	return db, nil
}

// projectHasTasks reports whether any task carries projectID. An absent
// or unreadable database, or one without the tables yet, holds none.
func projectHasTasks(dbPath, projectID string) bool {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return false
	}
	defer func() { _ = db.Close() }()
	var one int
	err = db.QueryRowContext(context.Background(),
		"SELECT 1 FROM tasks WHERE project_id = ? LIMIT 1", projectID).Scan(&one)
	return err == nil
}

// registeredProjectPath returns the db_path recorded for projectID, or
// "" when the project is not registered.
func registeredProjectPath(dbPath, projectID string) string {
	db, err := openReadOnly(dbPath)
	if err != nil {
		return ""
	}
	defer func() { _ = db.Close() }()
	var p string
	if err := db.QueryRowContext(context.Background(),
		"SELECT db_path FROM projects WHERE project_id = ?", projectID).Scan(&p); err != nil {
		return ""
	}
	return p
}
