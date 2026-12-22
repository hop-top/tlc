package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

var (
	projectRegDBPath   string
	projectRegSpaceURI string
	projectRegLabel    string
	projectRegStatus   string
	projectRmYes       bool
)

// registryChange is the result record of register / update / rm.
type registryChange struct {
	Action  string                  `json:"action" yaml:"action"`
	DryRun  bool                    `json:"dry_run" yaml:"dry_run"`
	Project string                  `json:"project_id" yaml:"project_id"`
	Before  *core.RegisteredProject `json:"before,omitempty" yaml:"before,omitempty"`
	After   *core.RegisteredProject `json:"after,omitempty" yaml:"after,omitempty"`
}

// absDBPath makes a user-supplied db path absolute against the
// invocation directory, so the registry never stores a path whose
// meaning depends on the cwd of whoever reads it next.
func absDBPath(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(InvocationDir(), p)
}

func registryFormat(cmd *cobra.Command) (string, error) {
	format := output.ExplicitFormat(cmd, viper.GetString("output.format"))
	switch format {
	case "", formatTable:
		return formatTable, nil
	case formatJSON, formatYAML:
		return format, nil
	}
	return "", output.UsageError(fmt.Sprintf("%s: unsupported --format %q (table, json, yaml)", cmd.CommandPath(), format))
}

func renderRegistryChange(cmd *cobra.Command, format string, ch registryChange, human string) error {
	if format == formatJSON || format == formatYAML {
		return output.Render(cmd.OutOrStdout(), format, ch) //nolint:wrapcheck // kit typed errors surface verbatim
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), human)
	return nil
}

func warnMissingDB(cmd *cobra.Command, path string) {
	if _, err := os.Stat(path); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
			"warning: %s does not exist; the row will point at a missing database\n", path)
	}
}

func projectNotRegistered(id string) error {
	return output.NotFoundError(fmt.Sprintf(
		"project %q is not registered; see 'tlc project list' or register it with 'tlc project register'", id))
}

var ProjectRegisterCmd = &cobra.Command{
	Use:   "register <project-id>",
	Short: "Add a project to the registry",
	Long: "Add a registry row for a project: its id, the database holding its tasks (--db-path, " +
		"required), an optional --space-uri and --label (default: last segment of the id). " +
		"Fails when the id is already registered; use 'project update' to change a row. " +
		"The row lands in the registry database the current config resolves to. " +
		"--dry-run shows the row without writing it.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "no",
	},
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := registryFormat(cmd)
		if err != nil {
			return err
		}
		id := args[0]
		if projectRegDBPath == "" {
			return output.UsageError("project register: --db-path is required")
		}
		s, err := openGlobalRegistry()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		ctx := context.Background()

		existing, err := s.LookupProject(ctx, id)
		if err != nil {
			return fmt.Errorf("lookup project %q: %w", id, err)
		}
		if existing != nil {
			return output.ConflictError(fmt.Sprintf(
				"project %q is already registered (db_path %s); change it with 'tlc project update %s'",
				id, existing.DBPath, id))
		}
		label := projectRegLabel
		if label == "" {
			label = inferLabel(id)
		}
		row := &core.RegisteredProject{
			ProjectID: id, DBPath: absDBPath(projectRegDBPath),
			SpaceURI: projectRegSpaceURI, Label: label, Status: "active",
		}
		dry := dryRunSkipsWrite(cmd)
		if !dry {
			warnMissingDB(cmd, row.DBPath)
			if err := s.RegisterProject(ctx, id, row.DBPath, row.SpaceURI, row.Label); err != nil {
				return fmt.Errorf("register project %q: %w", id, err)
			}
		}
		verb := "Registered"
		if dry {
			verb = "Dry run — would register"
		}
		return renderRegistryChange(cmd, format,
			registryChange{Action: "register", DryRun: dry, Project: id, After: row},
			fmt.Sprintf("%s %s (db_path %s)", verb, id, row.DBPath))
	},
}

var ProjectUpdateCmd = &cobra.Command{
	Use:   "update <project-id>",
	Short: "Change a registry row",
	Long: "Change the database path (--db-path), --space-uri, --label or --status of an " +
		"existing registry row; flags left out keep the stored value. Use it to re-point a " +
		"project whose row names a database that does not hold its tasks ('project repair' " +
		"finds those rows). --dry-run shows the change without writing it.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "yes",
	},
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := registryFormat(cmd)
		if err != nil {
			return err
		}
		id := args[0]
		upd := storage.ProjectUpdate{}
		if cmd.Flags().Changed("db-path") {
			if projectRegDBPath == "" {
				return output.UsageError("project update: --db-path must not be empty")
			}
			p := absDBPath(projectRegDBPath)
			upd.DBPath = &p
		}
		if cmd.Flags().Changed("space-uri") {
			upd.SpaceURI = &projectRegSpaceURI
		}
		if cmd.Flags().Changed("label") {
			upd.Label = &projectRegLabel
		}
		if cmd.Flags().Changed("status") {
			upd.Status = &projectRegStatus
		}
		if upd.DBPath == nil && upd.SpaceURI == nil && upd.Label == nil && upd.Status == nil {
			return output.UsageError("project update: nothing to change; pass --db-path, --space-uri, --label or --status")
		}
		s, err := openGlobalRegistry()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		ctx := context.Background()

		before, err := s.LookupProject(ctx, id)
		if err != nil {
			return fmt.Errorf("lookup project %q: %w", id, err)
		}
		if before == nil {
			return projectNotRegistered(id)
		}
		after := *before
		if upd.DBPath != nil {
			after.DBPath = *upd.DBPath
		}
		if upd.SpaceURI != nil {
			after.SpaceURI = *upd.SpaceURI
		}
		if upd.Label != nil {
			after.Label = *upd.Label
		}
		if upd.Status != nil {
			after.Status = *upd.Status
		}
		dry := dryRunSkipsWrite(cmd)
		if !dry {
			if upd.DBPath != nil {
				warnMissingDB(cmd, *upd.DBPath)
			}
			if err := s.UpdateProject(ctx, id, upd); err != nil {
				if errors.Is(err, storage.ErrProjectNotRegistered) {
					return projectNotRegistered(id)
				}
				return fmt.Errorf("update project %q: %w", id, err)
			}
		}
		verb := "Updated"
		if dry {
			verb = "Dry run — would update"
		}
		return renderRegistryChange(cmd, format,
			registryChange{Action: "update", DryRun: dry, Project: id, Before: before, After: &after},
			fmt.Sprintf("%s %s (db_path %s -> %s)", verb, id, before.DBPath, after.DBPath))
	},
}

var ProjectRmCmd = &cobra.Command{
	Use:     "rm <project-id>",
	Aliases: []string{"remove"},
	Short:   "Remove a registry row",
	Long: "Delete one project's registry row. Only the row goes: the project's database and " +
		".tlc directory are left alone, and 'tlc init' registers the project again. Needs --yes " +
		"(or an interactive 'y'); --dry-run shows the row without deleting it. 'project prune' " +
		"removes every row whose database file is gone.",
	Annotations: map[string]string{
		"kit/side-effect": "destructive-local",
		"kit/idempotent":  "yes",
	},
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := registryFormat(cmd)
		if err != nil {
			return err
		}
		id := args[0]
		s, err := openGlobalRegistry()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		ctx := context.Background()

		before, err := s.LookupProject(ctx, id)
		if err != nil {
			return fmt.Errorf("lookup project %q: %w", id, err)
		}
		if before == nil {
			return projectNotRegistered(id)
		}
		dry := dryRunSkipsWrite(cmd)
		if !dry {
			if !projectRmYes && !confirmYesFromStdin(cmd, fmt.Sprintf("Remove registry row %s (db_path %s)? [y/N] ", id, before.DBPath)) {
				return output.ConflictError(fmt.Sprintf("project rm aborted; %s was not removed (pass --yes to confirm)", id))
			}
			if err := s.DeleteProject(ctx, id); err != nil {
				return fmt.Errorf("remove project %q: %w", id, err)
			}
		}
		verb := "Removed"
		if dry {
			verb = "Dry run — would remove"
		}
		return renderRegistryChange(cmd, format,
			registryChange{Action: "rm", DryRun: dry, Project: id, Before: before},
			fmt.Sprintf("%s %s (db_path %s)", verb, id, before.DBPath))
	},
}

// confirmYesFromStdin asks prompt on the command's streams and reports
// whether the answer was y/Y. EOF or anything else is a no.
func confirmYesFromStdin(cmd *cobra.Command, prompt string) bool {
	_, _ = fmt.Fprint(cmd.OutOrStdout(), prompt)
	var answer string
	_, _ = fmt.Fscan(cmd.InOrStdin(), &answer) //nolint:errcheck // interactive prompt
	return answer == "y" || answer == "Y"
}

func init() {
	ProjectRegisterCmd.Flags().StringVar(&projectRegDBPath, "db-path", "", "Database holding the project's tasks (required)")
	ProjectRegisterCmd.Flags().StringVar(&projectRegSpaceURI, "space-uri", "", "Space URI of the project's workspace")
	ProjectRegisterCmd.Flags().StringVar(&projectRegLabel, "label", "", "Display label (default: last segment of the id)")

	ProjectUpdateCmd.Flags().StringVar(&projectRegDBPath, "db-path", "", "Re-point the row at this database")
	ProjectUpdateCmd.Flags().StringVar(&projectRegSpaceURI, "space-uri", "", "Set the space URI")
	ProjectUpdateCmd.Flags().StringVar(&projectRegLabel, "label", "", "Set the display label")
	ProjectUpdateCmd.Flags().StringVar(&projectRegStatus, "status", "", "Set the row status (active, ...)")

	ProjectRmCmd.Flags().BoolVarP(&projectRmYes, "yes", "y", false, "Skip confirmation prompt")
	installConfirmBridge(ProjectRmCmd, "yes")

	ProjectCmd.AddCommand(ProjectRegisterCmd)
	ProjectCmd.AddCommand(ProjectUpdateCmd)
	ProjectCmd.AddCommand(ProjectRmCmd)
}
