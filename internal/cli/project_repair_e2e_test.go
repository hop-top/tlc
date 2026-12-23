package cli

// `tlc project repair`: every verdict, the report-first default, and the
// guarantee that auditing never creates or rewrites a database. Runs the
// real binary against a private HOME and a pinned registry database.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

var repairSeq int

// seedRepairTasks writes n tasks for project into the database at path
// (created when absent). With n == 0 it only creates an empty database.
func seedRepairTasks(t *testing.T, path, project string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	s, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = s.Close() }()
	for range n {
		repairSeq++
		pid := project
		task := &core.Task{
			ID: fmt.Sprintf("task_repair_%04d", repairSeq), Title: "t",
			Status: core.StatusTodo, ProjectID: &pid,
		}
		if err := s.CreateTask(t.Context(), task); err != nil {
			t.Fatalf("seed task: %v", err)
		}
	}
}

type repairDoc struct {
	DryRun  bool           `json:"dry_run"`
	Summary map[string]int `json:"summary"`
	Rows    []struct {
		ProjectID string `json:"project_id"`
		Status    string `json:"status"`
		DBPath    string `json:"db_path"`
		Target    string `json:"target"`
		Applied   bool   `json:"applied"`
		Evidence  []struct {
			DBPath string `json:"db_path"`
			Tasks  int    `json:"tasks"`
			Note   string `json:"note"`
		} `json:"evidence"`
	} `json:"rows"`
}

func (f registryFixture) repair(t *testing.T, args ...string) repairDoc {
	t.Helper()
	out, code := f.run(t, append([]string{"project", "repair", "--format", "json"}, args...)...)
	if code != 0 {
		t.Fatalf("repair %v: exit %d\n%s", args, code, out)
	}
	var doc repairDoc
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &doc); err != nil {
		t.Fatalf("repair output is not JSON: %v\n%s", err, out)
	}
	return doc
}

func (d repairDoc) status(id string) string {
	for _, r := range d.Rows {
		if r.ProjectID == id {
			return r.Status
		}
	}
	return "<absent>"
}

// repairWorld builds a registry with one row per verdict.
func repairWorld(t *testing.T) (registryFixture, map[string]string) {
	t.Helper()
	f := newRegistryFixture(t)
	local := func(name string) string { return filepath.Join(f.home, name, ".tlc", "db.sqlite") }
	paths := map[string]string{}

	// ok: row's own database holds the tasks.
	paths["ok"] = local("ok")
	seedRepairTasks(t, paths["ok"], "org/ok", 2)

	// mismatch: row names an empty local database; the tasks are in the registry (global) database.
	paths["mismatch"] = local("mismatch")
	seedRepairTasks(t, paths["mismatch"], "org/mismatch", 0)
	seedRepairTasks(t, f.regDB, "org/mismatch", 3)

	// split-both: row's database holds some tasks, the global database holds more.
	paths["split-both"] = local("split-both")
	seedRepairTasks(t, paths["split-both"], "org/split-both", 1)
	seedRepairTasks(t, f.regDB, "org/split-both", 2)

	// split-other: row's database is empty; tasks sit in two other databases.
	paths["split-other"] = local("split-other")
	seedRepairTasks(t, paths["split-other"], "org/split-other", 0)
	seedRepairTasks(t, f.regDB, "org/split-other", 1)
	seedRepairTasks(t, local("elsewhere"), "org/split-other", 4)

	// missing: row's database file does not exist.
	paths["missing"] = local("missing")

	// empty: no database holds tasks for it.
	paths["empty"] = local("empty")
	seedRepairTasks(t, paths["empty"], "org/empty", 0)

	for name, p := range paths {
		f.seedRow(t, "org/"+name, p)
	}
	// "elsewhere" is itself registered (as another project) so it is a known database.
	f.seedRow(t, "org/other", local("elsewhere"))
	return f, paths
}

func TestProjectRepair_Verdicts(t *testing.T) {
	t.Parallel()
	f, paths := repairWorld(t)
	doc := f.repair(t)

	want := map[string]string{
		"org/ok": "ok", "org/mismatch": "mismatch", "org/split-both": "split",
		"org/split-other": "split", "org/missing": "missing", "org/empty": "empty",
	}
	for id, st := range want {
		if got := doc.status(id); got != st {
			t.Errorf("%s: status %q, want %q", id, got, st)
		}
	}
	if !doc.DryRun {
		t.Error("report without --yes must be a dry run")
	}

	for _, r := range doc.Rows {
		switch r.ProjectID {
		case "org/mismatch":
			if r.Target != f.regDB {
				t.Errorf("mismatch target %q, want the registry database %q", r.Target, f.regDB)
			}
			counts := map[string]int{}
			for _, e := range r.Evidence {
				counts[e.DBPath] = e.Tasks
			}
			if counts[paths["mismatch"]] != 0 || counts[f.regDB] != 3 {
				t.Errorf("mismatch evidence = %v, want row db 0 and registry db 3", counts)
			}
		case "org/split-other":
			if r.Target != "" {
				t.Errorf("split row has a re-point target %q", r.Target)
			}
			if len(r.Evidence) != 3 {
				t.Errorf("split-other evidence has %d entries, want row db + 2 homes: %+v", len(r.Evidence), r.Evidence)
			}
		case "org/missing":
			if len(r.Evidence) == 0 || r.Evidence[0].Note != "file missing" {
				t.Errorf("missing row evidence = %+v", r.Evidence)
			}
		}
	}
}

func TestProjectRepair_ReportChangesNothing(t *testing.T) {
	t.Parallel()
	f, paths := repairWorld(t)
	before := treeSnapshot(t, f.home)
	rowBefore := f.row(t, "org/mismatch")

	for _, args := range [][]string{{}, {"--dry-run"}, {"--yes", "--dry-run"}} {
		out, code := f.run(t, append([]string{"project", "repair"}, args...)...)
		if code != 0 {
			t.Fatalf("repair %v: exit %d\n%s", args, code, out)
		}
	}
	if got := f.row(t, "org/mismatch"); got.DBPath != rowBefore.DBPath {
		t.Errorf("a report re-pointed the row: %s -> %s", rowBefore.DBPath, got.DBPath)
	}
	if _, err := os.Stat(paths["missing"]); !os.IsNotExist(err) {
		t.Errorf("auditing created the missing database (stat err: %v)", err)
	}
	// Reads leave the project databases byte-identical. The registry
	// database is opened through the normal storage layer, which may
	// touch it, so it is judged by its rows above, not its bytes.
	after := treeSnapshot(t, f.home)
	for k, v := range before {
		if strings.HasSuffix(k, "db.sqlite") && !strings.HasPrefix(k, "registry/") && after[k] != v {
			t.Errorf("%s changed during a report", k)
		}
	}
}

func TestProjectRepair_YesRepointsOnlyMismatches(t *testing.T) {
	t.Parallel()
	f, paths := repairWorld(t)
	rowsBefore := map[string]string{}
	for name := range paths {
		rowsBefore[name] = f.row(t, "org/"+name).DBPath
	}

	doc := f.repair(t, "--yes")
	if doc.DryRun {
		t.Error("--yes run reported as dry run")
	}
	for _, r := range doc.Rows {
		if want := r.ProjectID == "org/mismatch"; r.Applied != want {
			t.Errorf("%s applied=%v, want %v", r.ProjectID, r.Applied, want)
		}
	}
	if got := f.row(t, "org/mismatch"); got.DBPath != f.regDB {
		t.Errorf("mismatch row db_path = %q, want %q", got.DBPath, f.regDB)
	}
	for _, name := range []string{"ok", "split-both", "split-other", "missing", "empty"} {
		if got := f.row(t, "org/"+name).DBPath; got != rowsBefore[name] {
			t.Errorf("%s was re-pointed: %q -> %q", name, rowsBefore[name], got)
		}
	}

	// A second run finds the repaired row ok and reports nothing to fix.
	again := f.repair(t)
	if st := again.status("org/mismatch"); st != "ok" {
		t.Errorf("after repair: %q, want ok", st)
	}
}

func TestProjectRepair_ScopedToNamedProjects(t *testing.T) {
	t.Parallel()
	f, _ := repairWorld(t)
	doc := f.repair(t, "org/ok", "org/mismatch")
	if len(doc.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(doc.Rows))
	}
	out, code := f.run(t, "project", "repair", "org/ghost")
	if code != ExitNotFound {
		t.Errorf("unknown project exit %d, want %d:\n%s", code, ExitNotFound, out)
	}
}

func TestProjectRepair_TableOutputHidesOkRows(t *testing.T) {
	t.Parallel()
	f, paths := repairWorld(t)
	out, code := f.run(t, "project", "repair")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, want := range []string{"mismatch", "org/mismatch", "split", "missing", paths["mismatch"], "--yes"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\nok ") || strings.Contains(out, "org/ok\n") {
		t.Errorf("ok rows listed without --all:\n%s", out)
	}
	out, _ = f.run(t, "project", "repair", "--all")
	if !strings.Contains(out, "org/ok") {
		t.Errorf("--all does not list ok rows:\n%s", out)
	}
}

func TestProjectRepair_YesWithDryRunSaysNothingApplied(t *testing.T) {
	t.Parallel()
	f, _ := repairWorld(t)
	out, code := f.run(t, "project", "repair", "--yes", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if !strings.Contains(out, "Nothing re-pointed") {
		t.Errorf("--yes --dry-run applied nothing but did not say so:\n%s", out)
	}
}
