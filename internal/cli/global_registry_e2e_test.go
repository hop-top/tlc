package cli

// The projects registry is global: a project keeping its tasks in an
// in-repo database resolves, lists, registers and warns against the same
// registry as a project on the global database. Each test runs the real
// binary under a private HOME and XDG dirs with no database override, so
// the global registry is <XDG_DATA_HOME>/tlc/db.sqlite of that HOME.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

type globalRegistryFixture struct {
	bin, home, globalDB string
	local               string // project root with an in-repo database
	target, targetDB    string // project registered only globally
	env                 []string
}

func newGlobalRegistryFixture(t *testing.T) globalRegistryFixture {
	t.Helper()
	home := t.TempDir()
	env := e2eEnv(t, home, "")
	kept := env[:0]
	for _, e := range env {
		if !strings.HasPrefix(e, "TLC_STORAGE_DB_PATH=") {
			kept = append(kept, e)
		}
	}

	f := globalRegistryFixture{
		bin:      buildTLCBinary(t),
		home:     home,
		globalDB: filepath.Join(home, ".local", "share", "tlc", "db.sqlite"),
		local:    filepath.Join(home, "work", "localproj"),
		target:   filepath.Join(home, "work", "target"),
		env:      kept,
	}
	f.targetDB = filepath.Join(f.target, ".tlc", "db.sqlite")
	for _, d := range []string{filepath.Dir(f.globalDB), filepath.Join(f.local, ".tlc"), filepath.Join(f.target, ".tlc")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	cfg := "version: 0.1\nproject:\n  id: org/localproj\nstorage:\n  backend: sqlite\n  db_path: .tlc/db.sqlite\n"
	if err := os.WriteFile(filepath.Join(f.local, ".tlc", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	pid := "org/target"
	seed, err := storage.NewSQLiteStorage(f.targetDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.CreateTask(t.Context(), &core.Task{
		ID: "task_01target0000000000000000000", Title: "target task", Status: core.StatusTodo, ProjectID: &pid,
	}); err != nil {
		t.Fatal(err)
	}
	_ = seed.Close()

	g, err := storage.NewSQLiteStorage(f.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.RegisterProject(t.Context(), "org/target", f.targetDB, "", "target"); err != nil {
		t.Fatal(err)
	}
	_ = g.Close()
	return f
}

func (f globalRegistryFixture) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return runTLC(t, f.bin, f.local, f.env, args...)
}

func (f globalRegistryFixture) rowIn(t *testing.T, db, id string) *core.RegisteredProject {
	t.Helper()
	s, err := storage.NewSQLiteStorage(db)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	p, err := s.LookupProject(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGlobalRegistry_LocalDBProjectResolvesCrossProjectLink(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	out, code := f.run(t, "task", "show", "tlc://org/target/task_01target0000000000000000000")
	if code != 0 || !strings.Contains(out, "target task") {
		t.Fatalf("exit %d, want the target task:\n%s", code, out)
	}
}

func TestGlobalRegistry_UnregisteredProjectErrorPointsAtRegistryCommands(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	out, code := f.run(t, "task", "show", "tlc://org/nowhere/task_01zzzzzzzzzzzzzzzzzzzzzzzz")
	if code != ExitNotFound {
		t.Fatalf("exit %d, want %d:\n%s", code, ExitNotFound, out)
	}
	for _, want := range []string{`"org/nowhere"`, "global registry", "tlc project list", "tlc project register"} {
		if !strings.Contains(out, want) {
			t.Errorf("error lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "tlc init") {
		t.Errorf("error still sends the user to 'tlc init':\n%s", out)
	}
}

func TestGlobalRegistry_ProjectListFromLocalDBProjectShowsGlobalRows(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	// A row only the local database holds must not appear.
	s, err := storage.NewSQLiteStorage(filepath.Join(f.local, ".tlc", "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RegisterProject(t.Context(), "org/stray", "/nowhere/db.sqlite", "", "stray"); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	out, code := f.run(t, "project", "list")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "org/target") {
		t.Errorf("global row missing:\n%s", out)
	}
	if strings.Contains(out, "org/stray") {
		t.Errorf("local-only row listed:\n%s", out)
	}
}

func TestGlobalRegistry_RegisterAndRmUseGlobalRegistry(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	if out, code := f.run(t, "project", "register", "org/added", "--db-path", filepath.Join(f.home, "added.sqlite")); code != 0 {
		t.Fatalf("register exit %d:\n%s", code, out)
	}
	if f.rowIn(t, f.globalDB, "org/added") == nil {
		t.Error("register did not write the global registry")
	}
	if _, err := os.Stat(filepath.Join(f.local, ".tlc", "db.sqlite")); err == nil && f.rowIn(t, filepath.Join(f.local, ".tlc", "db.sqlite"), "org/added") != nil {
		t.Error("register wrote the local task database")
	}
	if out, code := f.run(t, "project", "rm", "org/added", "--yes"); code != 0 {
		t.Fatalf("rm exit %d:\n%s", code, out)
	}
	if f.rowIn(t, f.globalDB, "org/added") != nil {
		t.Error("rm left the global row")
	}
}

func TestGlobalRegistry_InitInLocalDBProjectRegistersGlobally(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	localDB := filepath.Join(f.local, ".tlc", "db.sqlite")
	// The project's config names the in-repo database, so init opens
	// that one for tasks; the registry row still belongs in the global one.
	out, code := f.run(t, "init", "--force", "--db-path", ".tlc/db.sqlite")
	if code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	id := readConfigProjectID(t, filepath.Join(f.local, ".tlc", "config.yaml"))
	row := f.rowIn(t, f.globalDB, id)
	if row == nil {
		t.Fatalf("init did not register %q in the global registry:\n%s", id, out)
	}
	wantDir, err := filepath.EvalSymlinks(filepath.Dir(localDB))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(wantDir, "db.sqlite"); row.DBPath != want {
		t.Errorf("row db_path = %q, want the project's resolved database %q", row.DBPath, want)
	}
	if f.rowIn(t, localDB, id) != nil {
		t.Error("init wrote a projects row into the local task database")
	}
}

func TestGlobalRegistry_StrayLocalRowsWarnWithoutMerging(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	localDB := filepath.Join(f.local, ".tlc", "db.sqlite")
	s, err := storage.NewSQLiteStorage(localDB)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, r := range []struct{ id, db string }{
		{"org/stray", "/old/stray.sqlite"},   // not in the registry
		{"org/target", "/old/target.sqlite"}, // registry says another db
	} {
		if err := s.RegisterProject(ctx, r.id, r.db, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.Close()

	out, code := f.run(t, "task", "show", "tlc://org/target/task_01target0000000000000000000")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	for _, want := range []string{"not in the registry: org/stray", "disagreeing with the registry: org/target"} {
		if !strings.Contains(out, want) {
			t.Errorf("warning lacks %q:\n%s", want, out)
		}
	}
	if f.rowIn(t, f.globalDB, "org/stray") != nil {
		t.Error("stray local row was merged into the registry")
	}
	if got := f.rowIn(t, f.globalDB, "org/target"); got == nil || got.DBPath != f.targetDB {
		t.Errorf("registry row for org/target changed: %+v", got)
	}
}

func TestStrayProjectRows(t *testing.T) {
	dir := t.TempDir()
	open := func(name string) *storage.SQLiteStorage {
		s, err := storage.NewSQLiteStorage(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	local, reg := open("local.sqlite"), open("reg.sqlite")
	ctx := t.Context()
	for _, r := range [][2]string{
		{"same", "/a/db"}, {"gone", "/b/db"}, {"moved", "/c/old"},
	} {
		_ = local.RegisterProject(ctx, r[0], r[1], "", "")
	}
	_ = reg.RegisterProject(ctx, "same", "/a/db", "", "")
	_ = reg.RegisterProject(ctx, "moved", "/c/new", "", "")

	missing, conflicting := strayProjectRows(ctx, local, reg)
	if len(missing) != 1 || missing[0] != "gone" || len(conflicting) != 1 || conflicting[0] != "moved" {
		t.Errorf("missing=%v conflicting=%v", missing, conflicting)
	}
}
