package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

var projectPruneYes bool

var (
	projectImportForce bool
)

var ProjectCmd = &cobra.Command{
	Use:   "project",
	Short: "Project management",
}

var ProjectExportCmd = &cobra.Command{
	Use:   "export [file]",
	Short: "Export project tasks, tracks and logs",
	Long: "Export all tasks, tracks (every status, archived included), logs and the " +
		"task and track sequence counters, and the project's own config file under \"config\", " +
		"to a YAML or JSON file. Each track also carries " +
		"the UTF-8 files (up to 1 MiB) in its directory as documents; others are skipped with a " +
		"warning. Each task's log entries are written oldest first. Writes to stdout if no file is specified.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "yes",
	},
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		exportFormat := output.ExplicitFormat(cmd, formatYAML)
		switch exportFormat {
		case formatYAML, formatJSON:
		default:
			return output.UsageError(fmt.Sprintf("project export: unsupported --format %q (yaml, json)", exportFormat))
		}
		ctx := context.Background()
		s, err := getStorage()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()

		// Get all tasks (no filters, high limit).
		query := core.Query{
			Limit:           10000,
			IncludeArchived: true,
			AllProjects:     false,
		}
		tasks, err := s.ListTasks(ctx, query)
		if err != nil {
			return fmt.Errorf("failed to list tasks: %w", err)
		}

		if tasks == nil {
			tasks = []*core.Task{}
		}

		// Collect logs for each task.
		var allLogs []*core.LogEntry
		for _, t := range tasks {
			logs, err := s.GetTaskLogs(ctx, t.ID)
			if err != nil {
				return fmt.Errorf("failed to get logs for %s: %w", t.ID, err)
			}
			allLogs = append(allLogs, logsOldestFirst(logs)...)
		}

		projectID := ""
		det := core.DetectProject()
		if det != nil && det.ProjectID != "" {
			projectID = det.ProjectID
		}

		// Tracks in every status: archived and abandoned rows are still
		// referenced by tasks, so dropping them would dangle track_id.
		tracks, err := s.ListTracks(ctx, core.TrackQuery{})
		if err != nil {
			return fmt.Errorf("failed to list tracks: %w", err)
		}
		if tracks == nil {
			tracks = []*core.Track{}
		}

		nextTask, nextTrack, err := s.SequenceCounters(ctx, projectID)
		if err != nil {
			return fmt.Errorf("failed to read sequence counters: %w", err)
		}

		exported := make([]*core.ExportedTrack, 0, len(tracks))
		configDir := resolveConfigDir()
		for _, tr := range tracks {
			exported = append(exported, &core.ExportedTrack{
				Track:     *tr,
				Documents: collectTrackDocuments(cmd.ErrOrStderr(), configDir, tr),
			})
		}

		export := core.ProjectExport{
			Version:   "1",
			ProjectID: projectID,
			Tasks:     tasks,
			Tracks:    exported,
			Logs:      allLogs,
			Sequences: &core.ExportSequences{NextTask: nextTask, NextTrack: nextTrack},
			Config:    exportProjectConfig(cmd.ErrOrStderr(), configDir),
		}

		var data []byte
		switch exportFormat {
		case formatJSON:
			data, err = json.MarshalIndent(export, "", "  ")
		default:
			data, err = yaml.Marshal(export)
		}
		if err != nil {
			return fmt.Errorf("failed to marshal export: %w", err)
		}

		if len(args) > 0 {
			if dryRunSkipsWrite(cmd) {
				_, _ = fmt.Fprintf(cmd.OutOrStdout(),
					"Dry run — would export %d tasks, %d tracks and %d logs to %s\n",
					len(tasks), len(tracks), len(allLogs), args[0])
				return nil
			}
			if err := os.WriteFile(args[0], data, 0o644); err != nil {
				return fmt.Errorf("failed to write file: %w", err)
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Exported %d tasks, %d tracks and %d logs to %s\n",
				len(tasks), len(tracks), len(allLogs), args[0])
		} else {
			_, _ = cmd.OutOrStdout().Write(data) //nolint:errcheck // best-effort stdout
		}
		return nil
	},
}

var ProjectImportCmd = &cobra.Command{
	Use:   "import <file>",
	Short: "Import tasks, tracks and logs from an export file",
	Long: "Import tasks, tracks and logs from a YAML or JSON export, keeping track IDs and " +
		"raising the task and track sequence counters past the imported values. " +
		"Track documents are written under the tracks directory and meta.plans paths are " +
		"re-pointed there; tracks/tracks.md is rebuilt from the track rows. Log entries are inserted " +
		"oldest first so log ids ascend in time order. Skips existing task, track and document files that differ unless " +
		"--force is set. Refuses a file whose project_id differs from the current project's, " +
		"before writing anything.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "yes",
	},
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()

		data, err := os.ReadFile(args[0])
		if err != nil {
			return fmt.Errorf("failed to read file: %w", err)
		}

		var export core.ProjectExport

		// Try YAML first (superset of JSON).
		if err := yaml.Unmarshal(data, &export); err != nil {
			// Fall back to JSON.
			if jsonErr := json.Unmarshal(data, &export); jsonErr != nil {
				return fmt.Errorf("failed to parse export file (tried YAML and JSON): %w", err)
			}
		}

		warnExportConfig(cmd.ErrOrStderr(), args[0], &export)

		s, err := getStorage()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()

		// Reject escaping document paths before anything is written.
		if err := validateExportDocuments(export.Tracks); err != nil {
			return output.UsageError(fmt.Sprintf("project import: %v", err))
		}

		if err := checkExportProjectID(args[0], &export); err != nil {
			return err
		}

		if dryRunSkipsWrite(cmd) {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(),
				"Dry run — would import %d tasks, %d tracks and %d logs\n",
				len(export.Tasks), len(export.Tracks), len(export.Logs))
			return nil
		}

		// Tracks first so every imported task's track_id resolves.
		var tracksCreated, tracksUpdated, tracksSkipped, docsWritten, docsSkipped int
		configDir := resolveConfigDir()
		for _, et := range export.Tracks {
			track := &et.Track
			if len(et.Documents) > 0 && configDir == "" {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
					"warning: no project config dir; not restoring %d document(s) of track %s\n",
					len(et.Documents), track.ID)
			}
			existing, err := s.GetTrack(ctx, track.ID)
			if err != nil {
				return fmt.Errorf("failed to check track %s: %w", track.ID, err)
			}
			// The row keeps its stored slug when it already exists (update
			// never renames), so documents and plan paths follow that slug.
			target := track
			if existing != nil {
				target = existing
			}
			if configDir != "" && trackDirNameError(target) == nil {
				repointTrackPlans(track, trackDocsDir(configDir, target), et.Documents)
			}
			switch {
			case existing == nil:
				if err := s.CreateTrack(ctx, track); err != nil {
					return fmt.Errorf("failed to create track %s: %w", track.ID, err)
				}
				tracksCreated++
			case projectImportForce:
				if err := s.UpdateTrack(ctx, track); err != nil {
					return fmt.Errorf("failed to update track %s: %w", track.ID, err)
				}
				tracksUpdated++
			default:
				tracksSkipped++
			}

			if configDir == "" || len(et.Documents) == 0 {
				continue
			}
			w, sk, err := writeTrackDocuments(cmd.ErrOrStderr(), configDir, target, et.Documents, projectImportForce)
			if err != nil {
				return err
			}
			docsWritten += w
			docsSkipped += sk
		}

		if configDir != "" {
			if err := restoreTracksRegistry(ctx, cmd.ErrOrStderr(), s, configDir); err != nil {
				return err
			}
		}

		var created, skipped, updated int
		for _, task := range export.Tasks {
			existing, err := s.GetTask(ctx, task.ID)
			if err != nil {
				return fmt.Errorf("failed to check task %s: %w", task.ID, err)
			}

			if existing != nil {
				if projectImportForce {
					if err := s.UpdateTask(ctx, task); err != nil {
						return fmt.Errorf("failed to update task %s: %w", task.ID, err)
					}
					updated++
				} else {
					skipped++
				}
				continue
			}

			if err := s.CreateTask(ctx, task); err != nil {
				return fmt.Errorf("failed to create task %s: %w", task.ID, err)
			}
			created++
		}

		if err := restoreImportedSequences(ctx, s, &export); err != nil {
			return err
		}

		var logsImported int
		for _, entry := range orderLogsForImport(export.Logs) {
			if err := s.AddLog(ctx, entry); err != nil {
				return fmt.Errorf("failed to import log for %s: %w", entry.TaskID, err)
			}
			logsImported++
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(),
			"Imported: %d created, %d updated, %d skipped, %d logs; tracks: %d created, %d updated, %d skipped; documents: %d written, %d skipped\n",
			created, updated, skipped, logsImported, tracksCreated, tracksUpdated, tracksSkipped,
			docsWritten, docsSkipped)

		return writeProjection()
	},
}

// restoreImportedSequences raises the project's task and track counters
// to one past the highest imported sequence, or to the exported counter
// when that is higher (a deleted tail leaves the counter ahead of every
// live row). Counters only ever go up.
func restoreImportedSequences(ctx context.Context, s *storage.SQLiteStorage, export *core.ProjectExport) error {
	nextTask := map[string]int64{}
	nextTrack := map[string]int64{}
	bump := func(m map[string]int64, project *string, seq int64) {
		key := ""
		if project != nil {
			key = *project
		}
		if seq+1 > m[key] {
			m[key] = seq + 1
		}
	}
	for _, t := range export.Tasks {
		bump(nextTask, t.ProjectID, t.Seq)
	}
	for _, tr := range export.Tracks {
		bump(nextTrack, tr.ProjectID, tr.Seq)
	}
	if export.Sequences != nil {
		if export.Sequences.NextTask > nextTask[export.ProjectID] {
			nextTask[export.ProjectID] = export.Sequences.NextTask
		}
		if export.Sequences.NextTrack > nextTrack[export.ProjectID] {
			nextTrack[export.ProjectID] = export.Sequences.NextTrack
		}
	}
	projects := map[string]struct{}{}
	for k := range nextTask {
		projects[k] = struct{}{}
	}
	for k := range nextTrack {
		projects[k] = struct{}{}
	}
	for p := range projects {
		if err := s.RaiseSequences(ctx, p, nextTask[p], nextTrack[p]); err != nil {
			return fmt.Errorf("failed to restore sequence counters for %q: %w", p, err)
		}
	}
	return nil
}

var ProjectListCmd = &cobra.Command{
	Use:     "list",
	Short:   "List all registered projects",
	Long:    "List all projects registered in the global registry, including their database path, status, and space URI.",
	Aliases: []string{"ls"},
	Annotations: map[string]string{
		"kit/side-effect": "read",
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := context.Background()
		s, err := openGlobalRegistry()
		if err != nil {
			return fmt.Errorf("failed to open storage: %w", err)
		}
		defer func() { _ = s.Close() }()

		projects, err := s.ListAllProjects(ctx)
		if err != nil {
			return fmt.Errorf("failed to list projects: %w", err)
		}

		format := viper.GetString("output.format")
		if format == "" {
			format = formatTable
		}
		switch format {
		case formatTable, formatJSON, formatYAML:
		default:
			return output.UsageError(fmt.Sprintf("project list: unsupported --format %q (table, json, yaml)", format))
		}

		switch format {
		case formatJSON, formatYAML:
			if err := output.Render(cmd.OutOrStdout(), format, normalizeEmptySlices(projects)); err != nil {
				return err //nolint:wrapcheck // pass-through helper; kit's typed errors surface verbatim
			}
		default:
			renderProjectTable(cmd, projects)
		}
		return nil
	},
}

// projectRow is the row schema for `tlc project list` table output.
// kit/output reads `table:""` tags to derive headers; json tags are
// reused for JSON/YAML output upstream.
type projectRow struct {
	ID       string `table:"ID,id"        json:"project_id" yaml:"project_id"`
	Label    string `table:"Label"     json:"label,omitempty" yaml:"label,omitempty"`
	DBPath   string `table:"DB Path"   json:"db_path" yaml:"db_path"`
	SpaceURI string `table:"Space URI" json:"space_uri,omitempty" yaml:"space_uri,omitempty"`
	Status   string `table:"Status"    json:"status" yaml:"status"`
}

func renderProjectTable(cmd *cobra.Command, projects []core.RegisteredProject) {
	w := cmd.OutOrStdout()

	if len(projects) == 0 {
		dimStyle := lipgloss.NewStyle().Foreground(mutedColor)
		_, _ = fmt.Fprintln(w, dimStyle.Render("No projects registered."))
		return
	}

	rows := make([]projectRow, len(projects))
	for i, p := range projects {
		rows[i] = projectRow{
			ID:       p.ProjectID,
			Label:    p.Label,
			DBPath:   p.DBPath,
			SpaceURI: p.SpaceURI,
			Status:   p.Status,
		}
	}

	_ = renderStyledList(w, formatTable, rows, nil) //nolint:errcheck // best-effort output
}

var ProjectPruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Remove stale project registrations",
	Long:  "Delete registered projects whose database file no longer exists on disk.",
	Annotations: map[string]string{
		"kit/side-effect": "destructive-local",
		"kit/idempotent":  "yes",
	},
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx := context.Background()
		s, err := openGlobalRegistry()
		if err != nil {
			return fmt.Errorf("failed to open storage: %w", err)
		}
		defer func() { _ = s.Close() }()

		projects, err := s.ListAllProjects(ctx)
		if err != nil {
			return fmt.Errorf("failed to list projects: %w", err)
		}

		var stale []core.RegisteredProject
		for _, p := range projects {
			if _, statErr := os.Stat(p.DBPath); os.IsNotExist(statErr) {
				stale = append(stale, p)
			}
		}

		if len(stale) == 0 {
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), "No stale projects found.")
			return nil
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Found %d stale project(s):\n", len(stale))
		for _, p := range stale {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  %s  (%s)\n", p.ProjectID, p.DBPath)
		}

		if !projectPruneYes {
			_, _ = fmt.Fprint(cmd.OutOrStdout(), "Remove these projects? [y/N] ")
			var answer string
			_, _ = fmt.Fscan(cmd.InOrStdin(), &answer) //nolint:errcheck // interactive prompt
			if answer != "y" && answer != "Y" {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Aborted.")
				return nil
			}
		}

		removed := 0
		for _, p := range stale {
			if delErr := s.DeleteProject(ctx, p.ProjectID); delErr != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "failed to remove %s: %v\n", p.ProjectID, delErr)
				continue
			}
			removed++
		}

		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Removed %d project(s).\n", removed)
		return nil
	},
}

func init() {
	ProjectImportCmd.Flags().BoolVar(&projectImportForce, "force", false, "Overwrite existing tasks, tracks and track documents on conflict")
	ProjectPruneCmd.Flags().BoolVarP(&projectPruneYes, "yes", "y", false, "Skip confirmation prompt")

	ProjectCmd.AddCommand(ProjectExportCmd)
	ProjectCmd.AddCommand(ProjectImportCmd)
	ProjectCmd.AddCommand(ProjectInitCmd)
	ProjectCmd.AddCommand(ProjectListCmd)
	ProjectCmd.AddCommand(ProjectPruneCmd)
	RootCmd.AddCommand(ProjectCmd)
}
