package cli

// `project repair --adopt-local` treats a stray row whose database file
// is gone as stale: never adopted, deleted with --yes.

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"hop.top/tlc/internal/storage"
)

type staleFixture struct {
	adoptFixture
	goneDB, regLiveDB, regGoneDB string
}

// newStaleFixture adds four stray rows to the adopt fixture:
//   - org/stale: db file missing, id unknown to the registry
//   - org/stale-conflict: local file missing, registry file exists
//   - org/both-gone: both files missing
//   - org/conflict (from the base fixture): both files exist
func newStaleFixture(t *testing.T) staleFixture {
	t.Helper()
	f := staleFixture{adoptFixture: newAdoptFixture(t)}
	work := filepath.Join(f.home, "work")
	f.goneDB = filepath.Join(work, "gone", "db.sqlite")
	f.regLiveDB = filepath.Join(work, "reglive", "db.sqlite")
	f.regGoneDB = filepath.Join(work, "reggone", "db.sqlite")
	touchDB(t, f.regLiveDB)

	gs, err := storage.NewSQLiteStorage(f.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct{ id, db string }{
		{"org/stale-conflict", f.regLiveDB},
		{"org/both-gone", f.regGoneDB},
	} {
		if err := gs.RegisterProject(t.Context(), r.id, r.db, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = gs.Close()

	ls, err := storage.NewSQLiteStorage(f.localDB)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"org/stale", "org/stale-conflict", "org/both-gone"} {
		if err := ls.RegisterProject(t.Context(), id, f.goneDB, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = ls.Close()
	return f
}

func statusByID(rep adoptJSON) map[string]string {
	got := map[string]string{}
	for _, r := range rep.Rows {
		got[r.ProjectID] = r.Status
	}
	return got
}

func TestAdoptLocal_StaleVerdicts(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t)
	rep := f.adoptJSON(t)
	got := statusByID(rep)
	want := map[string]string{
		"org/stale":          "stale",    // missing file, unknown id: not adopted
		"org/stale-conflict": "stale",    // local missing, registry exists
		"org/conflict":       "conflict", // both exist
		"org/both-gone":      "conflict", // both missing: no guess
		"org/adopt":          "adopted",  // existing file still adopts
		"org/target":         "duplicate_removed",
	}
	for id, st := range want {
		if got[id] != st {
			t.Errorf("%s = %q, want %q (all: %v)", id, got[id], st, got)
		}
	}
	for _, r := range rep.Rows {
		switch r.Status {
		case "stale":
			if r.Reason != "db_path missing" {
				t.Errorf("%s reason = %q", r.ProjectID, r.Reason)
			}
		default:
			if r.Reason != "" {
				t.Errorf("%s (%s) carries reason %q", r.ProjectID, r.Status, r.Reason)
			}
		}
	}
	if rep.Summary["stale"] != 2 {
		t.Errorf("summary = %v, want 2 stale", rep.Summary)
	}
}

func TestAdoptLocal_StaleDryRunRemovesNothing(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t)
	for _, args := range [][]string{nil, {"--yes", "--dry-run"}} {
		rep := f.adoptJSON(t, args...)
		for _, r := range rep.Rows {
			if r.Applied {
				t.Errorf("%v: %s applied in a dry run", args, r.ProjectID)
			}
		}
		for _, id := range []string{"org/stale", "org/stale-conflict"} {
			if !f.localHas(t, id) {
				t.Errorf("%v: dry run removed %s", args, id)
			}
		}
		if f.rowIn(t, f.globalDB, "org/stale") != nil {
			t.Errorf("%v: dry run registered the stale row", args)
		}
	}
	out, _ := f.run(t, "project", "repair", "--adopt-local")
	if !strings.Contains(out, "would be removed (stale)  org/stale") || !strings.Contains(out, "db_path missing") {
		t.Errorf("table output lacks the stale verdict and reason:\n%s", out)
	}
}

func TestAdoptLocal_StaleYesRemovesOnlyStale(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t)
	rep := f.adoptJSON(t, "--yes")
	for _, r := range rep.Rows {
		if r.Status == "stale" && !r.Applied {
			t.Errorf("%s not applied", r.ProjectID)
		}
	}
	for _, id := range []string{"org/stale", "org/stale-conflict"} {
		if f.localHas(t, id) {
			t.Errorf("stale row %s survived", id)
		}
	}
	if f.rowIn(t, f.globalDB, "org/stale") != nil {
		t.Error("stale row was adopted into the registry")
	}
	if r := f.rowIn(t, f.globalDB, "org/stale-conflict"); r == nil || r.DBPath != f.regLiveDB {
		t.Errorf("registry row changed: %+v", r)
	}
	for _, id := range []string{"org/conflict", "org/both-gone"} {
		if !f.localHas(t, id) {
			t.Errorf("conflict row %s was removed", id)
		}
	}
	if f.rowIn(t, f.globalDB, "org/adopt") == nil {
		t.Error("existing-file row not adopted")
	}

	again := f.adoptJSON(t, "--yes")
	got := statusByID(again)
	if len(got) != 2 || got["org/conflict"] != "conflict" || got["org/both-gone"] != "conflict" {
		t.Errorf("second run = %v, want only the two conflicts", got)
	}
}

func TestAdoptLocal_StaleWarningStopsAfterRemoval(t *testing.T) {
	t.Parallel()
	f := newStaleFixture(t)
	link := "tlc://org/target/task_01target0000000000000000000"
	out, _ := f.run(t, "task", "show", link)
	if !strings.Contains(out, "org/stale") {
		t.Fatalf("expected the stray-row warning to name org/stale:\n%s", out)
	}
	f.adoptJSON(t, "--yes")
	out, _ = f.run(t, "task", "show", link)
	if strings.Contains(out, "org/stale") {
		t.Errorf("warning still names removed stale rows:\n%s", out)
	}
}

func TestAdoptLocal_StaleRollsBackWithTheBatch(t *testing.T) {
	f := newStaleFixture(t)
	reg, err := storage.NewSQLiteStorage(f.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reg.Close() }()
	rows := f.plan(t, reg)
	adoptAfterWrites = func() error { return errors.New("injected") }
	t.Cleanup(func() { adoptAfterWrites = nil })
	if err := applyAdoptLocal(t.Context(), reg, rows); err == nil {
		t.Fatal("want the injected failure")
	}
	for _, id := range []string{"org/stale", "org/stale-conflict", "org/adopt"} {
		if !f.localHas(t, id) {
			t.Errorf("local row %s lost despite the rollback", id)
		}
	}
	if f.rowIn(t, f.globalDB, "org/adopt") != nil {
		t.Error("registry kept org/adopt despite the rollback")
	}
}

func (f staleFixture) plan(t *testing.T, reg *storage.SQLiteStorage) []adoptRow {
	t.Helper()
	viper.Set("storage.db_path", f.localDB)
	t.Cleanup(viper.Reset)
	rows, _, err := planAdoptLocal(t.Context(), reg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
