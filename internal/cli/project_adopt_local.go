package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

var projectRepairAdoptLocal bool

// Verdicts of `project repair --adopt-local`.
const (
	adoptAdopted   = "adopted"           // registry lacked the row: copied in, local row deleted
	adoptDuplicate = "duplicate_removed" // registry holds an equal row: local row deleted
	adoptConflict  = "conflict"          // registry names another database: nothing touched
	adoptStale     = "stale"             // the row's database file is gone: local row deleted, never adopted
)

// reasonDBPathMissing explains a stale verdict.
const reasonDBPathMissing = "db_path missing"

// adoptRow is the verdict for one stray projects row of a task database.
type adoptRow struct {
	ProjectID string `json:"project_id" yaml:"project_id"`
	Status    string `json:"status" yaml:"status"`
	// LocalDB is the task database that holds the stray row.
	LocalDB string `json:"local_db" yaml:"local_db"`
	// DBPath is the stray row's db_path, resolved and absolute.
	DBPath string `json:"db_path" yaml:"db_path"`
	// RegistryDBPath is the registry row's db_path when it has one.
	RegistryDBPath string    `json:"registry_db_path,omitempty" yaml:"registry_db_path,omitempty"`
	Evidence       []dbTasks `json:"evidence" yaml:"evidence"`
	// Reason says why a row is stale.
	Reason  string `json:"reason,omitempty" yaml:"reason,omitempty"`
	Applied bool   `json:"applied" yaml:"applied"`

	row core.RegisteredProject
}

type adoptReport struct {
	DryRun   bool           `json:"dry_run" yaml:"dry_run"`
	Registry string         `json:"registry" yaml:"registry"`
	Summary  map[string]int `json:"summary" yaml:"summary"`
	Rows     []adoptRow     `json:"rows" yaml:"rows"`
	Warnings []string       `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// adoptAfterWrites runs between the writes and the commits of each
// database's adoption. Tests inject a failure here.
var adoptAfterWrites func() error

// resolveRowPath makes a stray row's db_path absolute. A relative path is
// read against the directory of the database that holds the row.
func resolveRowPath(localDB, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(filepath.Dir(localDB), p)
}

// adoptCandidates lists the task databases to scan: the current
// project's, then every database a registry row names. The registry
// itself is never a candidate.
func adoptCandidates(registry *storage.SQLiteStorage, rows []core.RegisteredProject) []string {
	seen := map[string]bool{dbKey(registry.Path()): true}
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(InvocationDir(), p)
		}
		if k := dbKey(p); !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	add(taskDatabasePath())
	sorted := append([]core.RegisteredProject(nil), rows...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ProjectID < sorted[j].ProjectID })
	for _, r := range sorted {
		add(r.DBPath)
	}
	return out
}

// fileMissing reports a database file that is certainly absent. Any
// other stat outcome counts as present: only a clear absence may cost a
// row.
func fileMissing(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, os.ErrNotExist)
}

func taskEvidence(ctx context.Context, path, projectID string) dbTasks {
	ev := dbTasks{DBPath: path}
	counts, err := storage.TaskCountsByProject(ctx, path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		ev.Note = "file missing"
	case err != nil:
		ev.Note = "unreadable"
	default:
		ev.Tasks = counts[projectID]
	}
	return ev
}

// planAdoptLocal classifies every stray row. Rows are judged against the
// registry as it will be once earlier rows of the same run are adopted.
func planAdoptLocal(ctx context.Context, registry *storage.SQLiteStorage, only map[string]bool) ([]adoptRow, []string, error) {
	regRows, err := registry.ListAllProjects(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list projects: %w", err)
	}
	known := make(map[string]string, len(regRows))
	for _, r := range regRows {
		known[r.ProjectID] = r.DBPath
	}

	var (
		out      []adoptRow
		warnings []string
	)
	for _, dbPath := range adoptCandidates(registry, regRows) {
		stray, err := storage.ProjectRowsAt(ctx, dbPath)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("cannot read %s: %v", dbPath, err))
			continue
		}
		sort.Slice(stray, func(i, j int) bool { return stray[i].ProjectID < stray[j].ProjectID })
		for _, r := range stray {
			if len(only) > 0 && !only[r.ProjectID] {
				continue
			}
			r.DBPath = resolveRowPath(dbPath, r.DBPath)
			v := adoptRow{
				ProjectID: r.ProjectID, LocalDB: dbPath, DBPath: r.DBPath, row: r,
				Evidence: []dbTasks{taskEvidence(ctx, r.DBPath, r.ProjectID)},
			}
			localGone := fileMissing(r.DBPath)
			switch regPath, ok := known[r.ProjectID]; {
			case !ok && localGone:
				v.Status = adoptStale
				v.Reason = reasonDBPathMissing
			case !ok:
				v.Status = adoptAdopted
				known[r.ProjectID] = r.DBPath
			case sameDatabase(regPath, r.DBPath):
				v.Status = adoptDuplicate
				v.RegistryDBPath = regPath
			case localGone && !fileMissing(regPath):
				v.Status = adoptStale
				v.Reason = reasonDBPathMissing
				v.RegistryDBPath = regPath
				v.Evidence = append(v.Evidence, taskEvidence(ctx, regPath, r.ProjectID))
			default:
				v.Status = adoptConflict
				v.RegistryDBPath = regPath
				v.Evidence = append(v.Evidence, taskEvidence(ctx, regPath, r.ProjectID))
			}
			out = append(out, v)
		}
	}
	return out, warnings, nil
}

// applyAdoptLocal writes the adopted rows and deletes the duplicates, one
// task database at a time. Conflicts are never touched.
func applyAdoptLocal(ctx context.Context, registry *storage.SQLiteStorage, rows []adoptRow) error {
	byDB := map[string][]int{}
	var order []string
	for i, v := range rows {
		if v.Status == adoptConflict {
			continue
		}
		if _, ok := byDB[v.LocalDB]; !ok {
			order = append(order, v.LocalDB)
		}
		byDB[v.LocalDB] = append(byDB[v.LocalDB], i)
	}
	for _, dbPath := range order {
		if err := adoptOneDB(ctx, registry, dbPath, rows, byDB[dbPath]); err != nil {
			return err
		}
	}
	return nil
}

func adoptOneDB(ctx context.Context, registry *storage.SQLiteStorage, dbPath string, rows []adoptRow, idx []int) error {
	local, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		return fmt.Errorf("open %s: %w", dbPath, err)
	}
	defer func() { _ = local.Close() }()

	batch := make([]storage.RowAdoption, 0, len(idx))
	for _, i := range idx {
		batch = append(batch, storage.RowAdoption{Row: rows[i].row, Insert: rows[i].Status == adoptAdopted})
	}
	if err := storage.AdoptProjectRows(ctx, local, registry, batch, adoptAfterWrites); err != nil {
		return fmt.Errorf("adopt rows of %s: %w", dbPath, err)
	}
	for _, i := range idx {
		rows[i].Applied = true
	}
	return nil
}

func runAdoptLocal(cmd *cobra.Command, args []string, format string) error {
	registry, err := openGlobalRegistry()
	if err != nil {
		return err
	}
	defer func() { _ = registry.Close() }()
	ctx := context.Background()

	only := map[string]bool{}
	for _, a := range args {
		only[a] = true
	}
	rows, warnings, err := planAdoptLocal(ctx, registry, only)
	if err != nil {
		return err
	}

	apply := projectRepairYes && !dryRunSkipsWrite(cmd)
	if apply {
		if err := applyAdoptLocal(ctx, registry, rows); err != nil {
			return err
		}
	}

	rep := adoptReport{DryRun: !apply, Registry: registry.Path(), Rows: rows, Warnings: warnings, Summary: map[string]int{}}
	if rep.Rows == nil {
		rep.Rows = []adoptRow{}
	}
	for _, v := range rows {
		rep.Summary[v.Status]++
	}
	if format == formatJSON || format == formatYAML {
		return output.Render(cmd.OutOrStdout(), format, rep) //nolint:wrapcheck // kit typed errors surface verbatim
	}
	renderAdoptReport(cmd, rep)
	return nil
}

func renderAdoptReport(cmd *cobra.Command, rep adoptReport) {
	w := cmd.OutOrStdout()
	for _, v := range rep.Rows {
		verb := strings.ReplaceAll(v.Status, "_", " ")
		if v.Status == adoptStale {
			verb = "removed (stale)"
		}
		if !v.Applied && v.Status != adoptConflict {
			verb = "would be " + verb
		}
		_, _ = fmt.Fprintf(w, "%s  %s\n", verb, v.ProjectID)
		_, _ = fmt.Fprintf(w, "    in %s\n", v.LocalDB)
		for _, e := range v.Evidence {
			note := ""
			if e.Note != "" {
				note = " (" + e.Note + ")"
			}
			_, _ = fmt.Fprintf(w, "    %4d tasks  %s%s\n", e.Tasks, e.DBPath, note)
		}
		if v.Reason != "" {
			_, _ = fmt.Fprintf(w, "    reason: %s\n", v.Reason)
		}
		if v.Status == adoptConflict {
			_, _ = fmt.Fprintf(w, "    registry names %s; left alone: decide with 'tlc project update'\n", v.RegistryDBPath)
		}
	}
	for _, msg := range rep.Warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", msg)
	}
	var parts []string
	for _, st := range []string{adoptAdopted, adoptDuplicate, adoptStale, adoptConflict} {
		if n := rep.Summary[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, strings.ReplaceAll(st, "_", " ")))
		}
	}
	if len(parts) == 0 {
		_, _ = fmt.Fprintf(w, "No stray projects rows found for registry %s.\n", rep.Registry)
		return
	}
	_, _ = fmt.Fprintf(w, "%d stray row(s) for registry %s: %s\n", len(rep.Rows), rep.Registry, strings.Join(parts, ", "))
	if rep.DryRun && (rep.Summary[adoptAdopted]+rep.Summary[adoptDuplicate]+rep.Summary[adoptStale]) > 0 {
		_, _ = fmt.Fprintln(w, "Nothing changed: re-run with --yes (and without --dry-run) to apply.")
	}
}

func init() {
	ProjectRepairCmd.Flags().BoolVar(&projectRepairAdoptLocal, "adopt-local", false,
		"Fold projects rows left in task databases into the global registry")
}
