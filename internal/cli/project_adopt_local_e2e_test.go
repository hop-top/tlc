package cli

// `project repair --adopt-local` folds projects rows left in task
// databases into the global registry. Each test runs the real binary
// under a private HOME with an in-repo task database.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"hop.top/tlc/internal/storage"
)

type adoptFixture struct {
	globalRegistryFixture
	localDB                   string
	adoptDB, relDB            string
	conflictGlobal, conflictL string
}

func newAdoptFixture(t *testing.T) adoptFixture {
	t.Helper()
	g := newGlobalRegistryFixture(t)
	f := adoptFixture{
		globalRegistryFixture: g,
		localDB:               filepath.Join(g.local, ".tlc", "db.sqlite"),
		adoptDB:               filepath.Join(g.home, "work", "adopt", "db.sqlite"),
		conflictGlobal:        filepath.Join(g.home, "work", "cg", "db.sqlite"),
		conflictL:             filepath.Join(g.home, "work", "cl", "db.sqlite"),
	}
	f.relDB = filepath.Join(g.local, ".tlc", "rel.sqlite")

	for _, db := range []string{f.adoptDB, f.relDB, f.conflictGlobal, f.conflictL} {
		touchDB(t, db)
	}

	gs, err := storage.NewSQLiteStorage(g.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := gs.RegisterProject(t.Context(), "org/conflict", f.conflictGlobal, "", "conflict"); err != nil {
		t.Fatal(err)
	}
	_ = gs.Close()

	ls, err := storage.NewSQLiteStorage(f.localDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ id, db, space, label string }{
		{"org/adopt", f.adoptDB, "/w/org", "Adopt"},
		{"org/rel", "rel.sqlite", "", ""},
		{"org/target", g.targetDB, "", "target"},
		{"org/conflict", f.conflictL, "", ""},
	} {
		if err := ls.RegisterProject(t.Context(), r.id, r.db, r.space, r.label); err != nil {
			t.Fatal(err)
		}
	}
	_ = ls.Close()
	return f
}

// touchDB creates an empty task database at path, so a row naming it
// is not stale.
func touchDB(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	s, err := storage.NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
}

type adoptJSON struct {
	DryRun   bool           `json:"dry_run"`
	Registry string         `json:"registry"`
	Summary  map[string]int `json:"summary"`
	Rows     []struct {
		ProjectID      string `json:"project_id"`
		Status         string `json:"status"`
		LocalDB        string `json:"local_db"`
		DBPath         string `json:"db_path"`
		RegistryDBPath string `json:"registry_db_path"`
		Reason         string `json:"reason"`
		Applied        bool   `json:"applied"`
		Evidence       []struct {
			DBPath string `json:"db_path"`
			Tasks  int    `json:"tasks"`
		} `json:"evidence"`
	} `json:"rows"`
}

func (f adoptFixture) adoptJSON(t *testing.T, args ...string) adoptJSON {
	t.Helper()
	out, code := f.run(t, append([]string{"project", "repair", "--adopt-local", "--format", "json"}, args...)...)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	i := strings.Index(out, "{")
	var rep adoptJSON
	if err := json.Unmarshal([]byte(out[i:]), &rep); err != nil {
		t.Fatalf("not json: %v\n%s", err, out)
	}
	return rep
}

func (f adoptFixture) localHas(t *testing.T, id string) bool {
	t.Helper()
	return f.rowIn(t, f.localDB, id) != nil
}

func TestAdoptLocal_DryRunReportsAndChangesNothing(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	for _, args := range [][]string{nil, {"--yes", "--dry-run"}} {
		rep := f.adoptJSON(t, args...)
		if !rep.DryRun {
			t.Errorf("%v: dry_run = false", args)
		}
		got := map[string]string{}
		for _, r := range rep.Rows {
			got[r.ProjectID] = r.Status
			if r.Applied {
				t.Errorf("%v: %s applied in a dry run", args, r.ProjectID)
			}
		}
		want := map[string]string{
			"org/adopt": "adopted", "org/rel": "adopted",
			"org/target": "duplicate_removed", "org/conflict": "conflict",
		}
		for id, st := range want {
			if got[id] != st {
				t.Errorf("%v: %s = %q, want %q (all: %v)", args, id, got[id], st, got)
			}
		}
		for _, id := range []string{"org/adopt", "org/rel", "org/target", "org/conflict"} {
			if !f.localHas(t, id) {
				t.Errorf("%v: dry run deleted local row %s", args, id)
			}
		}
		if f.rowIn(t, f.globalDB, "org/adopt") != nil || f.rowIn(t, f.globalDB, "org/rel") != nil {
			t.Errorf("%v: dry run wrote the registry", args)
		}
	}
}

func TestAdoptLocal_YesAppliesPerVerdict(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	rep := f.adoptJSON(t, "--yes")
	if rep.DryRun {
		t.Error("dry_run = true with --yes")
	}

	a := f.rowIn(t, f.globalDB, "org/adopt")
	if a == nil || a.DBPath != f.adoptDB || a.SpaceURI != "/w/org" || a.Label != "Adopt" || a.Status != "active" {
		t.Errorf("adopted row = %+v", a)
	}
	r := f.rowIn(t, f.globalDB, "org/rel")
	relDir, err := filepath.EvalSymlinks(filepath.Dir(f.relDB)) // the CLI records the symlink-resolved invocation dir
	if err != nil {
		t.Fatal(err)
	}
	if r == nil || r.DBPath != filepath.Join(relDir, "rel.sqlite") {
		t.Errorf("relative db_path not resolved against the task database dir: %+v (want %s)", r, f.relDB)
	}
	for _, id := range []string{"org/adopt", "org/rel", "org/target"} {
		if f.localHas(t, id) {
			t.Errorf("local row %s survived", id)
		}
	}
	if t0 := f.rowIn(t, f.globalDB, "org/target"); t0 == nil || t0.DBPath != f.targetDB {
		t.Errorf("duplicate removal changed the registry row: %+v", t0)
	}

	// Conflict: both sides untouched.
	if c := f.rowIn(t, f.globalDB, "org/conflict"); c == nil || c.DBPath != f.conflictGlobal {
		t.Errorf("registry conflict row changed: %+v", c)
	}
	if c := f.rowIn(t, f.localDB, "org/conflict"); c == nil || c.DBPath != f.conflictL {
		t.Errorf("local conflict row changed: %+v", c)
	}
	for _, row := range rep.Rows {
		wantApplied := row.Status != "conflict"
		if row.Applied != wantApplied {
			t.Errorf("%s applied = %v", row.ProjectID, row.Applied)
		}
		if row.Status == "conflict" {
			if row.RegistryDBPath != f.conflictGlobal || row.DBPath != f.conflictL || len(row.Evidence) != 2 {
				t.Errorf("conflict lacks both paths and evidence: %+v", row)
			}
		}
	}

	// Idempotent: a second run only reports the conflict.
	again := f.adoptJSON(t, "--yes")
	if len(again.Rows) != 1 || again.Rows[0].Status != "conflict" {
		t.Errorf("second run rows = %+v", again.Rows)
	}
}

func TestAdoptLocal_JSONShape(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	out, code := f.run(t, "project", "repair", "--adopt-local", "--format", "json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"dry_run", "registry", "summary", "rows"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("report lacks %q: %v", k, raw)
		}
	}
	rows, _ := raw["rows"].([]any)
	if len(rows) == 0 {
		t.Fatal("report has no rows")
	}
	row := rows[0].(map[string]any)
	for _, k := range []string{"project_id", "status", "local_db", "db_path", "evidence", "applied"} {
		if _, ok := row[k]; !ok {
			t.Errorf("row lacks %q: %v", k, row)
		}
	}
	if raw["registry"] != f.globalDB {
		t.Errorf("registry = %v, want %s", raw["registry"], f.globalDB)
	}
}

func TestAdoptLocal_WarningStopsOnceRowsAreAdopted(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	link := "tlc://org/target/task_01target0000000000000000000"
	out, _ := f.run(t, "task", "show", link)
	if !strings.Contains(out, "not in the registry: org/adopt, org/rel") ||
		!strings.Contains(out, "tlc project repair --adopt-local") {
		t.Fatalf("expected the warning pointing at --adopt-local:\n%s", out)
	}
	f.adoptJSON(t, "--yes")
	out, code := f.run(t, "task", "show", link)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if strings.Contains(out, "not in the registry") || strings.Contains(out, "org/adopt") {
		t.Errorf("warning still names adopted rows:\n%s", out)
	}
	if !strings.Contains(out, "disagreeing with the registry: org/conflict") {
		t.Errorf("the conflict must keep warning:\n%s", out)
	}
}

func TestAdoptLocal_FailureRollsBackBothDatabases(t *testing.T) {
	f := newAdoptFixture(t)
	reg, err := storage.NewSQLiteStorage(f.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reg.Close() }()

	viper.Set("storage.db_path", f.localDB)
	t.Cleanup(viper.Reset)
	rows, _, err := planAdoptLocal(t.Context(), reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	adoptAfterWrites = func() error { return errors.New("injected") }
	t.Cleanup(func() { adoptAfterWrites = nil })

	if err := applyAdoptLocal(t.Context(), reg, rows); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("err = %v, want the injected failure", err)
	}
	for _, v := range rows {
		if v.Applied {
			t.Errorf("%s marked applied after a failed step", v.ProjectID)
		}
	}
	for _, id := range []string{"org/adopt", "org/rel", "org/target", "org/conflict"} {
		if !f.localHas(t, id) {
			t.Errorf("local row %s lost despite the rollback", id)
		}
	}
	for _, id := range []string{"org/adopt", "org/rel"} {
		if f.rowIn(t, f.globalDB, id) != nil {
			t.Errorf("registry kept %s despite the rollback", id)
		}
	}
}

func TestAdoptLocal_ProjectIDsLimitTheRun(t *testing.T) {
	t.Parallel()
	f := newAdoptFixture(t)
	rep := f.adoptJSON(t, "--yes", "org/adopt")
	if len(rep.Rows) != 1 || rep.Rows[0].ProjectID != "org/adopt" {
		t.Fatalf("rows = %+v, want only org/adopt", rep.Rows)
	}
	if f.rowIn(t, f.globalDB, "org/adopt") == nil || f.localHas(t, "org/adopt") {
		t.Error("org/adopt not adopted")
	}
	for _, id := range []string{"org/rel", "org/target", "org/conflict"} {
		if !f.localHas(t, id) {
			t.Errorf("unnamed row %s was touched", id)
		}
	}
}
