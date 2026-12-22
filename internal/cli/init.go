package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/huh/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

func shouldTrackTLC(cmd *cobra.Command) (bool, error) {
	// Check CLI flags first (highest priority)
	if cmd.Flags().Changed("track") {
		return true, nil
	}
	if cmd.Flags().Changed("no-track") {
		return false, nil
	}

	// Check config value
	if viper.IsSet("git.track") {
		return viper.GetBool("git.track"), nil
	}

	// Skip prompt if not in a git repo
	if _, err := os.Stat(".git"); os.IsNotExist(err) {
		return false, nil
	}

	// A dry run never asks: it takes the answer a non-interactive run takes.
	if dryRunSkipsWrite(cmd) {
		return false, nil
	}

	// Skip prompt unless attached to a usable interactive terminal — stdin and
	// stdout both character devices AND /dev/tty openable (huh/bubbletea grab
	// it directly and would crash otherwise). Use the shared gate so cmd's
	// in/out overrides are honored consistently with every other huh dialog.
	if !interactiveAvailable(cmd) {
		return false, nil
	}

	// Prompt user
	var shouldTrack bool
	form := huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Title("Add .tlc/ to .gitignore?").
				Description("This will exclude your TLC configuration from version control").
				Value(&shouldTrack),
		),
	)

	// Use accessible mode for testing (bypasses TUI)
	if err := form.WithAccessible(true).Run(); err != nil {
		return false, fmt.Errorf("failed to run form: %w", err)
	}

	return shouldTrack, nil
}

var (
	storageBackend      string
	dbPath              string
	initGlobal          bool
	force               bool
	fallbackMode        string
	duplicateIDStrategy string
)

const (
	strategyShare = "share"
)

// inferSpaceURI detects the workspace space URI from the directory
// structure. If cwd is under $HOME/.w/<org>/, returns that path.
func inferSpaceURI() string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	home := os.Getenv("HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return ""
		}
	}
	wDir := filepath.Join(home, ".w")
	compareWDir := wDir
	compareCwd := cwd
	if resolvedWDir, err := filepath.EvalSymlinks(compareWDir); err == nil {
		compareWDir = resolvedWDir
	}
	if resolvedCwd, err := filepath.EvalSymlinks(compareCwd); err == nil {
		compareCwd = resolvedCwd
	}
	rel, err := filepath.Rel(compareWDir, compareCwd)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	// rel is like "org/repo/..." — extract the first segment
	parts := strings.SplitN(rel, string(filepath.Separator), 2)
	if len(parts) == 0 || parts[0] == "" {
		return ""
	}
	return filepath.Join(wDir, parts[0])
}

// inferLabel returns the last path segment of a project ID as label.
func inferLabel(projectID string) string {
	parts := strings.Split(projectID, "/")
	if len(parts) == 0 {
		return projectID
	}
	return parts[len(parts)-1]
}

// ensureGitignoreEntry ensures dir has a .gitignore when dir is a git
// worktree, and appends entry to it when addEntry is set and the entry
// is not already present.
//
// The file is created even when addEntry is false: `init --no-track`
// still expects a .gitignore to exist, and callers read it back.
//
// The entry stays a RELATIVE name — an absolute path matches nothing git
// evaluates — while the file it is written into is pinned to dir, the
// invocation directory, alongside every other write this command makes.
//
// Every failure is advisory: a missing or unwritable .gitignore must not
// fail an init that has already written its config.
func ensureGitignoreEntry(dir, entry string, addEntry bool) {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return
	}
	path := filepath.Join(dir, ".gitignore")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	content, _ := os.ReadFile(path) //nolint:errcheck // file may not exist yet
	if !addEntry || strings.Contains(string(content), entry) {
		return
	}
	if _, err := f.WriteString(entry + "\n"); err != nil {
		log.Warn("Failed to update .gitignore", "error", err)
	}
}

func runInit(cmd *cobra.Command, storageBackend *string, dbPath *string, force *bool, fallbackMode *string, duplicateIDStrategy *string) error {
	mode := config.DetectMode()

	if *dbPath != "" && initGlobal {
		return output.UsageError("init: --global and --db-path are mutually exclusive: " +
			"--global selects the global database, --db-path names another one")
	}

	seed, err := loadInitSeed(cmd)
	if err != nil {
		return err
	}

	// Pin every path this command writes to the directory the command
	// was invoked from, recorded by Execute before any command body
	// ran. runInit does substantial work between here and its writes —
	// storage access, prompts, project registration — and anything that
	// moves the process in that window would otherwise redirect those
	// writes to wherever the process ended up. That failure is silent,
	// because .tlc/ is gitignored.
	cwd := InvocationDir()
	configDir := config.LocalConfigDirAt(cwd, mode)
	// The relative layout name, captured before the local `config` map
	// below shadows the package. Used for messages and the .gitignore
	// entry, where the absolute path would be wrong.
	configDirName := config.LocalConfigDir(mode)

	// Refuse to init if a disagreeing standalone/hop pair already exists.
	if conflictErr := config.CheckConfigConflict(cwd); conflictErr != nil && !*force {
		return configConflictExit(conflictErr)
	}

	// Never write a second config next to an existing one, in either
	// layout. The one tolerated case is the mode's own config dir
	// auto-created by DetectProject with fallback_mode=auto (GH-1):
	// those are minimal (no storage section) and a full init completes
	// them in place.
	if !*force {
		if existing, _, ok := config.ExistingLocalConfig(cwd); ok {
			if filepath.Dir(existing) != configDir || !isAutoCreatedConfig(configDir) {
				return errAlreadyInitialized(existing)
			}
		} else if _, err := os.Stat(configDir); err == nil {
			// A config dir with no config.yaml still anchors tracks,
			// tasks and the DB; do not overwrite it silently.
			return errAlreadyInitialized(configDir)
		}
	}

	// The database the project's tasks will live in: --db-path, else the
	// global database under --global, else the export's path, else the
	// project's own database inside its config dir.
	chosenDB := chooseInitDBPath(seed, configDir, *dbPath, initGlobal)
	if *dbPath == "" && !initGlobal && seed != nil {
		if _, fromFile := seed.values[[2]string{"storage", "db_path"}]; fromFile {
			if err := checkSeedDBPathInside(cwd, chosenDB); err != nil {
				return output.UsageError("init: --from-export: storage.db_path " + err.Error() +
					"; pass --db-path or --global to say where the database lives")
			}
		}
	}

	if dryRunSkipsWrite(cmd) {
		return previewInit(cmd, seed.preview(cmd, initPreviewInput{
			cwd: cwd, configDir: configDir, configDirName: configDirName,
			mode: mode, force: *force, storageBackend: *storageBackend,
			dbPath: chosenDB, fallbackMode: *fallbackMode,
			duplicateIDStrategy: *duplicateIDStrategy,
		}))
	}

	config := make(map[string]interface{})
	config["version"] = 0.1

	output := make(map[string]interface{})
	output["format"] = "table"
	output["color"] = true
	config["output"] = output

	projectCfg := make(map[string]interface{})
	detectedID := seed.projectID(core.DetectProjectID())
	finalProjectID := detectedID

	ctx := context.Background()
	s, storErr := getStorageRaw()
	if storErr == nil {
		defer func() { _ = s.Close() }()

		id, err := settleInitProjectID(ctx, cmd, s, detectedID, *duplicateIDStrategy)
		if err != nil {
			return err
		}
		finalProjectID = id
	}

	projectCfg["id"] = finalProjectID

	fallbackModeVal := *fallbackMode
	if fallbackModeVal == "" {
		fallbackModeVal = "auto"
	}
	projectCfg["fallback_mode"] = fallbackModeVal

	duplicateIDStrategyVal := *duplicateIDStrategy
	if duplicateIDStrategyVal == "" {
		duplicateIDStrategyVal = strategyShare
	}
	projectCfg["duplicate_id_strategy"] = duplicateIDStrategyVal
	config["project"] = projectCfg

	storageCfg := make(map[string]interface{})
	storageCfg["backend"] = *storageBackend
	storageCfg["db_path"] = chosenDB
	config["storage"] = storageCfg

	gitCfg := make(map[string]interface{})
	config["git"] = gitCfg

	track, err := shouldTrackTLC(cmd)
	if err != nil {
		return fmt.Errorf("failed to determine track setting: %w", err)
	}

	if !cmd.Flags().Changed("track") && !cmd.Flags().Changed("no-track") && !viper.IsSet("git.track") && track {
		gitCfg["track"] = true
	}

	finalCfg := seed.apply(cmd, config)
	data, err := yaml.Marshal(finalCfg)
	if err != nil {
		return fmt.Errorf("failed to marshal config: %w", err)
	}

	// Create the database first, register second and write the config
	// last, so a failure leaves nothing behind that a retry trips over.
	// Only what this run created is removed on failure.
	dirExisted := fileExists(configDir)
	createdDB, err := createProjectDB(cwd, finalCfg)
	if err != nil {
		removeCreatedDB(createdDB)
		return err
	}
	undo := func() {
		removeCreatedDB(createdDB)
		if !dirExisted {
			_ = os.RemoveAll(configDir)
		}
	}

	// Register or reconnect the project in the global projects table, now
	// that its database exists.
	if storErr == nil {
		projDBPath := resolvedInitDBPath(cwd, chosenDB)
		spaceURI := inferSpaceURI()
		label := inferLabel(finalProjectID)

		if reg, regErr := s.Registry(); regErr != nil {
			log.Warn("Failed to open project registry", "error", regErr)
		} else {
			registerInitProject(ctx, reg, finalProjectID, projDBPath, spaceURI, label)
		}
	}

	if err := os.MkdirAll(configDir, 0o750); err != nil {
		undo()
		return fmt.Errorf("failed to create %s directory: %w", configDirName, err)
	}

	configFilePath := filepath.Join(configDir, "config.yaml")
	if err := os.WriteFile(configFilePath, data, 0o600); err != nil {
		undo()
		return fmt.Errorf("failed to write config.yaml: %w", err)
	}

	// The .gitignore ENTRY stays the relative name — an absolute path
	// would not match anything git evaluates — while the .gitignore
	// FILE it is written into is pinned to the invocation directory
	// alongside every other write.
	ensureGitignoreEntry(cwd, configDirName+"/", track)

	// Keep projected task files and the sqlite database (plus its WAL
	// sidecars and backups) out of git even when the user commits .tlc/.
	innerGitignore := filepath.Join(configDir, ".gitignore")
	innerContent, _ := os.ReadFile(innerGitignore) //nolint:errcheck // file may not exist yet
	if missing := missingGitignoreEntries(string(innerContent)); len(missing) > 0 {
		if err := appendGitignoreEntries(innerGitignore, string(innerContent), missing); err != nil {
			log.Warn("Failed to update inner .gitignore", "error", err)
		}
	}

	log.Info("Initialized TLC", "directory", filepath.Base(os.Getenv("PWD")), "project_id", finalProjectID, "mode", mode)
	return nil
}

// settleInitProjectID applies the duplicate-id strategy when detectedID
// already has tasks in s, and returns the id the project is recorded under.
func settleInitProjectID(
	ctx context.Context, cmd *cobra.Command, s *storage.SQLiteStorage, detectedID, strategyFlag string,
) (string, error) {
	existingTasks, err := s.ListTasks(ctx, core.Query{
		Filters: []core.FieldFilter{{Field: "project_id", Value: detectedID}},
		Limit:   1,
	})
	if err != nil {
		return detectedID, nil //nolint:nilerr // an unreadable listing means no known duplicate, as before
	}
	if len(existingTasks) == 0 {
		return detectedID, nil
	}
	n := len(existingTasks)
	unique := func() string {
		id := generateUniqueProjectID(ctx, s, detectedID)
		log.Info("Created unique project", "project_id", id, "parent", detectedID)
		return id
	}
	switch resolveDuplicateIDStrategy(strategyFlag) {
	case "unique":
		return unique(), nil
	case "prompt":
		if cmd.Flags().Changed("duplicate-id-strategy") {
			// Strategy explicitly set via flag — just save it, don't prompt now
			log.Warn("Sharing existing project (prompt strategy set for future use)", "project_id", detectedID, "task_count", n)
			return detectedID, nil
		}
		if !interactiveAvailable(cmd) {
			// No usable terminal: default to sharing (recommended)
			// rather than crashing in huh opening /dev/tty.
			log.Warn("Sharing existing project (non-interactive)", "project_id", detectedID, "task_count", n)
			return detectedID, nil
		}
		choice, err := promptDuplicateIDStrategy(detectedID, n)
		if err != nil {
			return "", fmt.Errorf("failed to prompt for duplicate strategy: %w", err)
		}
		if choice == "unique" {
			return unique(), nil
		}
	}
	log.Warn("Sharing existing project", "project_id", detectedID, "task_count", n)
	return detectedID, nil
}

func projectExists(ctx context.Context, s *storage.SQLiteStorage, projectID string) bool {
	tasks, err := s.ListTasks(ctx, core.Query{
		Filters: []core.FieldFilter{{Field: "project_id", Value: projectID}},
		Limit:   1,
	})
	return err == nil && len(tasks) > 0
}

func generateUniqueProjectID(ctx context.Context, s *storage.SQLiteStorage, baseID string) string {
	return uniqueProjectID(baseID, func(id string) bool { return projectExists(ctx, s, id) })
}

// uniqueProjectID picks the first free candidate derived from baseID;
// exists reports whether a candidate already has tasks.
func uniqueProjectID(baseID string, exists func(string) bool) string {
	cwd, _ := os.Getwd() //nolint:errcheck // best-effort; Base(".") returns "."
	dirName := filepath.Base(cwd)

	if !strings.Contains(baseID, dirName) {
		candidate := fmt.Sprintf("%s-%s", baseID, dirName)
		if !exists(candidate) {
			return candidate
		}
	}

	for i := 2; i <= 10; i++ {
		candidate := fmt.Sprintf("%s-%d", baseID, i)
		if !exists(candidate) {
			return candidate
		}
	}

	ts := time.Now().Format("20060102")
	return fmt.Sprintf("%s-%s", baseID, ts)
}

// resolveDuplicateIDStrategy picks the duplicate-ID strategy: the
// --duplicate-id-strategy flag, else the `project.duplicate_id_strategy`
// config key, else the built-in default.
//
// The config step is what makes that key mean anything. `tlc init`
// writes it, ProjectConfig.Validate rejects a bad value, and the
// interactive setup prompts for it — but the flag is registered with
// StringVar and never bound to viper, so nothing read the recorded
// answer back. Re-running init in the same project silently reverted to
// "share" no matter what the file said.
func resolveDuplicateIDStrategy(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if fromConfig := viper.GetString("project.duplicate_id_strategy"); fromConfig != "" {
		return fromConfig
	}
	return strategyShare
}

func promptDuplicateIDStrategy(projectID string, taskCount int) (string, error) {
	var choice string

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title(fmt.Sprintf("Project '%s' already exists with %d tasks", projectID, taskCount)).
				Description("How should TLC handle this clone?").
				Options(
					huh.NewOption("Share existing project (recommended)", strategyShare),
					huh.NewOption("Create unique project for this clone", "unique"),
				).
				Value(&choice),
		),
	)

	err := form.Run()
	return choice, fmt.Errorf("failed to run form: %w", err)
}

// isAutoCreatedConfig returns true when configDir was auto-created by
// DetectProject's fallback_mode=auto path (CreateConfigWithInferredID).
// Auto-created configs contain only version + project.id; a full init
// additionally writes storage, output, and git sections.
func isAutoCreatedConfig(configDir string) bool {
	data, err := os.ReadFile(filepath.Join(configDir, "config.yaml"))
	if err != nil {
		return false
	}
	var cfg map[string]interface{}
	if yaml.Unmarshal(data, &cfg) != nil {
		return false
	}
	// A full init always writes a "storage" section; auto-created configs
	// from CreateConfigWithInferredID do not.
	_, hasStorage := cfg["storage"]
	return !hasStorage
}

func addInitFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&storageBackend, "storage", "sqlite", "Storage backend: local, sqlite")
	cmd.Flags().StringVar(&dbPath, "db-path", "", "Database file path (default: <config dir>/db.sqlite)")
	cmd.Flags().BoolVarP(&initGlobal, "global", "g", false, "Use the global database instead of the project's own (cannot be combined with --db-path)")
	cmd.Flags().BoolVar(&force, "force", false, "Overwrite existing config")
	cmd.Flags().Bool("track", false, "Add .tlc/ to .gitignore")
	cmd.Flags().Bool("no-track", false, "Do not add .tlc/ to .gitignore")
	cmd.Flags().StringVar(&fallbackMode, "fallback-mode", "", "Project fallback mode: auto, detected, prompt (default: auto)")
	cmd.Flags().StringVar(&duplicateIDStrategy, "duplicate-id-strategy", "", "Duplicate ID strategy: share, unique, prompt (default: "+strategyShare+")")
	addInitFromExportFlag(cmd)
}

var InitCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize TLC in current directory",
	Long:  "Create .tlc directory and default configuration file.",
	Annotations: map[string]string{
		"kit/side-effect":    "write-local",
		"kit/idempotent":     "yes",
		"kit/top-level-verb": "true",
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runInit(cmd, &storageBackend, &dbPath, &force, &fallbackMode, &duplicateIDStrategy)
	},
}

// ProjectInitCmd is InitCmd registered under `tlc project init`.
var ProjectInitCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize TLC in current directory",
	Long:  "Create .tlc directory and default configuration file.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "yes",
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runInit(cmd, &storageBackend, &dbPath, &force, &fallbackMode, &duplicateIDStrategy)
	},
}

func init() {
	addInitFlags(InitCmd)
	addInitFlags(ProjectInitCmd)

	RootCmd.AddCommand(InitCmd)
}

// registerInitProject records the project in the global registry, or
// re-points the row it already has at db_path.
func registerInitProject(ctx context.Context, reg *storage.SQLiteStorage, projectID, dbPath, spaceURI, label string) {
	existing, err := reg.LookupProject(ctx, projectID)
	if err == nil && existing != nil {
		if updateErr := reg.UpdateProjectPath(ctx, projectID, dbPath); updateErr != nil {
			log.Warn("Failed to update project path", "error", updateErr)
			return
		}
		log.Info("Reconnected to existing project",
			"project_id", projectID,
			"registered", DisplayTime(existing.RegisteredAt, LayoutDate))
		return
	}
	if regErr := reg.RegisterProject(ctx, projectID, dbPath, spaceURI, label); regErr != nil {
		log.Warn("Failed to register project", "error", regErr)
		return
	}
	log.Info("Registered new project", "project_id", projectID)
}

// chooseInitDBPath returns the storage.db_path init records. Precedence:
// --db-path, --global (the global database, the one the project registry
// lives in), the export's path, then the project's own database in its
// config dir.
func chooseInitDBPath(seed *initSeed, configDir, flagPath string, global bool) string {
	switch {
	case flagPath != "":
		return flagPath
	case global:
		return registryDBPath()
	}
	if seed != nil {
		if v, ok := seed.values[[2]string{"storage", "db_path"}].(string); ok {
			return v
		}
	}
	return filepath.Join(configDir, "db.sqlite")
}

// createProjectDB creates the database the final config points at when
// it is a sqlite file that does not exist yet, so the project is usable
// at once. An existing file is left alone.
func createProjectDB(cwd string, cfg map[string]interface{}) (created string, err error) {
	if b, ok := configLookup(cfg, "storage", "backend"); ok && b != backendSQLite {
		return "", nil
	}
	chosen, ok := configLookup(cfg, "storage", "db_path")
	if !ok {
		return "", nil
	}
	str, _ := chosen.(string) //nolint:errcheck // written by init as a string
	if str == "" {
		return "", nil
	}
	p := resolvedInitDBPath(cwd, str)
	if fileExists(p) {
		return "", nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return "", fmt.Errorf("failed to create database directory for %s: %w", p, err)
	}
	db, err := storage.NewSQLiteStorage(p)
	if err != nil {
		return p, fmt.Errorf("failed to create project database %s: %w", p, err)
	}
	_ = db.Close()
	return p, nil
}

// removeCreatedDB removes a database file this run created, with its WAL
// sidecars. An empty path (nothing was created) is a no-op.
func removeCreatedDB(p string) {
	if p == "" {
		return
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(p + suffix)
	}
}
