package cli

// The registry row `tlc init` writes must name the database the project's
// config resolves to: a project whose tasks live in the global database
// is registered there, not at an empty local .tlc/db.sqlite.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/storage"
)

func TestInit_DBPathFlagIsRegisteredAbsolute(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)

	if out, code := f.run(t, "init", "--db-path", "data/probe.sqlite"); code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	id := readConfigProjectID(t, filepath.Join(f.proj, ".tlc", "config.yaml"))
	proj, err := filepath.EvalSymlinks(f.proj) // init records the resolved invocation dir
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(proj, "data", "probe.sqlite")
	if got := registeredDBPath(t, f.dbPath, id); got != want {
		t.Errorf("registered db_path = %q, want %q", got, want)
	}
}

func TestInit_ReconnectRepointsStaleRow(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	cfgDir := filepath.Join(f.proj, ".tlc")
	id := readConfigProjectID(t, filepath.Join(cfgDir, "config.yaml"))

	// A row pointing somewhere else.
	stale := filepath.Join(f.home, "elsewhere.sqlite")
	s, err := storage.NewSQLiteStorage(f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateProjectPath(t.Context(), id, stale); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()

	if err := os.RemoveAll(cfgDir); err != nil {
		t.Fatal(err)
	}
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("re-init exit %d:\n%s", code, out)
	}
	if got := registeredDBPath(t, f.dbPath, id); got != localDB(t, f) {
		t.Errorf("reconnect left db_path = %q, want %q", got, localDB(t, f))
	}
}

func TestInitDryRun_RegistryLineNamesResolvedDatabase(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	if err := os.RemoveAll(filepath.Join(f.proj, ".tlc")); err != nil {
		t.Fatal(err)
	}
	out, code := f.run(t, "init", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "Registry") {
			line = l
		}
	}
	want := localDB(t, f)
	if !strings.Contains(line, "reconnect") || !strings.Contains(line, "db_path "+want+" -> "+want) {
		t.Errorf("Registry line should show the row keeping the resolved local database %s:\n%s", want, line)
	}
}

func TestResolvedInitDBPath(t *testing.T) {
	cwd := "/work/proj"
	if got := resolvedInitDBPath(cwd, "rel/x.sqlite"); got != "/work/proj/rel/x.sqlite" {
		t.Errorf("relative: got %q", got)
	}
	if got := resolvedInitDBPath(cwd, "/abs/../abs/db.sqlite"); got != "/abs/db.sqlite" {
		t.Errorf("absolute: got %q", got)
	}
}

// localDB is the project's own database as init resolves it (the
// invocation directory has symlinks expanded).
func localDB(t *testing.T, f initDryRunFixture) string {
	t.Helper()
	proj, err := filepath.EvalSymlinks(f.proj)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(proj, ".tlc", "db.sqlite")
}

func registeredDBPath(t *testing.T, registryDB, id string) string {
	t.Helper()
	s, err := storage.NewSQLiteStorage(registryDB)
	if err != nil {
		t.Fatalf("open registry: %v", err)
	}
	defer func() { _ = s.Close() }()
	p, err := s.LookupProject(t.Context(), id)
	if err != nil || p == nil {
		t.Fatalf("lookup %q: %v (row %v)", id, err, p)
	}
	return p.DBPath
}
