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

var (
	projectRepairYes bool
	projectRepairAll bool
)

// Row verdicts of `project repair`.
const (
	repairOK         = "ok"         // the row's database holds the project's tasks
	repairMismatch   = "mismatch"   // the tasks live in exactly one other database
	repairSplit      = "split"      // the tasks live in more than one database
	repairMissing    = "missing"    // the row's database file does not exist
	repairEmpty      = "empty"      // no known database holds tasks for the project
	repairUnreadable = "unreadable" // the row's database cannot be read
)

// dbTasks is one piece of evidence: how many tasks a database holds for
// the project.
type dbTasks struct {
	DBPath string `json:"db_path" yaml:"db_path"`
	Tasks  int    `json:"tasks" yaml:"tasks"`
	Note   string `json:"note,omitempty" yaml:"note,omitempty"`
}

// repairRow is the verdict for one registry row.
type repairRow struct {
	ProjectID string    `json:"project_id" yaml:"project_id"`
	Status    string    `json:"status" yaml:"status"`
	DBPath    string    `json:"db_path" yaml:"db_path"`
	Evidence  []dbTasks `json:"evidence" yaml:"evidence"`
	// Target is the database a mismatched row would be re-pointed at.
	Target  string `json:"target,omitempty" yaml:"target,omitempty"`
	Applied bool   `json:"applied" yaml:"applied"`
}

type repairReport struct {
	DryRun   bool           `json:"dry_run" yaml:"dry_run"`
	Registry string         `json:"registry" yaml:"registry"`
	Summary  map[string]int `json:"summary" yaml:"summary"`
	Rows     []repairRow    `json:"rows" yaml:"rows"`
	Warnings []string       `json:"warnings,omitempty" yaml:"warnings,omitempty"`
}

// dbKey names a database file independent of how a path spells it
// (relative segments, symlinked parents).
func dbKey(path string) string {
	p := filepath.Clean(path)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// analyzeRegistry checks every registry row against the databases that
// could hold its tasks: the registry database itself plus every
// database any row names. It reads each database once, read-only, and
// never creates one.
func analyzeRegistry(ctx context.Context, registryDB string, rows []core.RegisteredProject) ([]repairRow, []string) {
	type dbInfo struct {
		path   string
		counts map[string]int
		err    error
	}
	dbs := map[string]*dbInfo{}
	var order []string
	load := func(path string) *dbInfo {
		k := dbKey(path)
		if d, ok := dbs[k]; ok {
			return d
		}
		d := &dbInfo{path: path}
		d.counts, d.err = storage.TaskCountsByProject(ctx, path)
		dbs[k] = d
		order = append(order, k)
		return d
	}
	load(registryDB)
	for _, r := range rows {
		load(r.DBPath)
	}

	var warnings []string
	for _, k := range order {
		d := dbs[k]
		if d.err != nil && !errors.Is(d.err, os.ErrNotExist) {
			warnings = append(warnings, fmt.Sprintf("cannot read %s: %v", d.path, d.err))
		}
	}

	out := make([]repairRow, 0, len(rows))
	for _, r := range rows {
		own := load(r.DBPath)
		row := repairRow{ProjectID: r.ProjectID, DBPath: r.DBPath, Evidence: []dbTasks{}}

		var homes []*dbInfo
		for _, k := range order {
			d := dbs[k]
			if k == dbKey(r.DBPath) || d.err != nil || d.counts[r.ProjectID] == 0 {
				continue
			}
			homes = append(homes, d)
		}
		sort.Slice(homes, func(i, j int) bool { return homes[i].path < homes[j].path })

		ownEv := dbTasks{DBPath: r.DBPath, Tasks: own.counts[r.ProjectID]}
		switch {
		case errors.Is(own.err, os.ErrNotExist):
			ownEv.Note = "file missing"
		case own.err != nil:
			ownEv.Note = "unreadable"
		}
		row.Evidence = append(row.Evidence, ownEv)
		for _, h := range homes {
			row.Evidence = append(row.Evidence, dbTasks{DBPath: h.path, Tasks: h.counts[r.ProjectID]})
		}

		switch {
		case errors.Is(own.err, os.ErrNotExist):
			row.Status = repairMissing
		case own.err != nil:
			row.Status = repairUnreadable
		case own.counts[r.ProjectID] > 0 && len(homes) == 0:
			row.Status = repairOK
		case own.counts[r.ProjectID] > 0:
			row.Status = repairSplit
		case len(homes) == 0:
			row.Status = repairEmpty
		case len(homes) == 1:
			row.Status = repairMismatch
			row.Target = homes[0].path
		default:
			row.Status = repairSplit
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ProjectID < out[j].ProjectID })
	return out, warnings
}

var ProjectRepairCmd = &cobra.Command{
	Use:   "repair [project-id...]",
	Short: "Find and fix registry rows that point at the wrong database",
	Long: "Check every registry row (or only the named projects): does the row's database hold " +
		"tasks for that project_id? When it does not, look for them in the registry database and " +
		"every other database a row names.\n\n" +
		"Verdicts: ok (row's database holds the tasks); mismatch (tasks live in exactly one " +
		"other database); split (tasks live in more than one database; needs a merge, never " +
		"re-pointed); missing (the row's database file is gone; see 'project prune'); empty " +
		"(no known database holds tasks); unreadable.\n\n" +
		"Reports by default, with the task count per database as evidence. --yes re-points the " +
		"mismatched rows at the database that holds their tasks and touches nothing else; " +
		"--dry-run keeps a --yes run read-only. Databases are only read, never created.\n\n" +
		"--adopt-local instead scans the current project's task database and every database a " +
		"row names for projects rows the registry should hold. A row the registry lacks is copied " +
		"in (db_path made absolute) and deleted from the task database (adopted); a row the " +
		"registry already holds with the same database is only deleted (duplicate removed); a row " +
		"whose database file is missing is never adopted and is deleted (stale), as is a row whose " +
		"file is missing while the registry's exists; a row the registry holds with another " +
		"database is left alone and reported with task counts (conflict). Each task database is written in one step with the registry; tasks are never moved.",
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "yes",
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		format, err := registryFormat(cmd)
		if err != nil {
			return err
		}
		if projectRepairAdoptLocal {
			return runAdoptLocal(cmd, args, format)
		}
		s, err := openGlobalRegistry()
		if err != nil {
			return err
		}
		defer func() { _ = s.Close() }()
		ctx := context.Background()

		rows, err := s.ListAllProjects(ctx)
		if err != nil {
			return fmt.Errorf("failed to list projects: %w", err)
		}
		registryDB := s.Path()
		verdicts, warnings := analyzeRegistry(ctx, registryDB, rows)

		if len(args) > 0 {
			want := map[string]bool{}
			for _, a := range args {
				want[a] = true
			}
			kept := verdicts[:0]
			for _, v := range verdicts {
				if want[v.ProjectID] {
					kept = append(kept, v)
					delete(want, v.ProjectID)
				}
			}
			for _, a := range args {
				if want[a] {
					return projectNotRegistered(a)
				}
			}
			verdicts = kept
		}

		apply := projectRepairYes && !dryRunSkipsWrite(cmd)
		if apply {
			for i := range verdicts {
				v := &verdicts[i]
				if v.Status != repairMismatch {
					continue
				}
				target := v.Target
				if err := s.UpdateProject(ctx, v.ProjectID, storage.ProjectUpdate{DBPath: &target}); err != nil {
					return fmt.Errorf("re-point %s: %w", v.ProjectID, err)
				}
				v.Applied = true
			}
		}

		report := repairReport{
			DryRun: !apply, Registry: registryDB, Rows: verdicts, Warnings: warnings,
			Summary: map[string]int{},
		}
		for _, v := range verdicts {
			report.Summary[v.Status]++
		}
		if format == formatJSON || format == formatYAML {
			return output.Render(cmd.OutOrStdout(), format, report)
		}
		renderRepairReport(cmd, report, projectRepairAll)
		return nil
	},
}

func renderRepairReport(cmd *cobra.Command, rep repairReport, all bool) {
	w := cmd.OutOrStdout()
	shown := 0
	for _, v := range rep.Rows {
		if v.Status == repairOK && !all {
			continue
		}
		shown++
		verb := v.Status
		if v.Applied {
			verb = "repaired"
		}
		_, _ = fmt.Fprintf(w, "%-10s %s\n", verb, v.ProjectID)
		for _, e := range v.Evidence {
			note := ""
			if e.Note != "" {
				note = " (" + e.Note + ")"
			}
			mark := " "
			if e.DBPath == v.DBPath {
				mark = "*"
			}
			_, _ = fmt.Fprintf(w, "    %s %4d tasks  %s%s\n", mark, e.Tasks, e.DBPath, note)
		}
		if v.Status == repairMismatch {
			arrow := "would re-point to"
			if v.Applied {
				arrow = "re-pointed to"
			}
			_, _ = fmt.Fprintf(w, "    %s %s\n", arrow, v.Target)
		}
	}
	if shown > 0 {
		_, _ = fmt.Fprintln(w, "    (* = database the registry row names)")
	}
	for _, msg := range rep.Warnings {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", msg)
	}

	var parts []string
	for _, st := range []string{repairOK, repairMismatch, repairSplit, repairMissing, repairEmpty, repairUnreadable} {
		if n := rep.Summary[st]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, st))
		}
	}
	if len(parts) == 0 {
		_, _ = fmt.Fprintln(w, "No projects registered.")
		return
	}
	_, _ = fmt.Fprintf(w, "%d row(s) checked in %s: %s\n", len(rep.Rows), rep.Registry, strings.Join(parts, ", "))
	if n := rep.Summary[repairMismatch]; n > 0 && rep.DryRun {
		_, _ = fmt.Fprintf(w, "Nothing re-pointed: re-run with --yes (and without --dry-run) to re-point the %d mismatched row(s).\n", n)
	}
	if n := rep.Summary[repairSplit]; n > 0 {
		_, _ = fmt.Fprintf(w, "%d split row(s) need their tasks merged into one database; repair leaves them alone.\n", n)
	}
}

func init() {
	ProjectRepairCmd.Flags().BoolVarP(&projectRepairYes, "yes", "y", false, "Re-point mismatched rows (default: report only)")
	ProjectRepairCmd.Flags().BoolVar(&projectRepairAll, "all", false, "List rows that are ok too (table output)")
	ProjectCmd.AddCommand(ProjectRepairCmd)
}
