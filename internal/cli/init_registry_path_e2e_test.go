package cli

// The registry row `tlc init` writes must name the database the project's
// config resolves to. It used to name <project>/.tlc/db.sqlite whatever
// the config said, so a project whose tasks live in the global database
// was registered at an empty local one and cross-project references to
// it could not resolve.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"hop.top/tlc/internal/storage"
)

func TestInit_RegistersResolvedDatabase(t *testing.T) {
	f := newInitDryRunFixture(t)

	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	id := readConfigProjectID(t, filepath.Join(f.proj, ".tlc", "config.yaml"))
	if got := registeredDBPath(t, f.dbPath, id); got != f.dbPath {
		t.Errorf("registered db_path = %q, want the resolved (global) database %q", got, f.dbPath)
	}
	if _, err := os.Stat(filepath.Join(f.proj, ".tlc", "db.sqlite")); !os.IsNotExist(err) {
		t.Errorf("init created a local database although the config resolves elsewhere (stat err: %v)", err)
	}
}

func TestInit_DBPathFlagIsRegisteredAbsolute(t *testing.T) {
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
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("init exit %d:\n%s", code, out)
	}
	cfgDir := filepath.Join(f.proj, ".tlc")
	id := readConfigProjectID(t, filepath.Join(cfgDir, "config.yaml"))

	// The row a pre-fix init left behind: the empty local path.
	stale := filepath.Join(cfgDir, "db.sqlite")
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
	if got := registeredDBPath(t, f.dbPath, id); got != f.dbPath {
		t.Errorf("reconnect left db_path = %q, want %q", got, f.dbPath)
	}
}

func TestInitDryRun_RegistryLineNamesResolvedDatabase(t *testing.T) {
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
	if !strings.Contains(line, "reconnect") || strings.Contains(line, filepath.Join(f.proj, ".tlc", "db.sqlite")) {
		t.Errorf("Registry line must not name the unused local database:\n%s", out)
	}
	if !strings.Contains(line, "db_path "+f.dbPath+" -> "+f.dbPath) {
		t.Errorf("Registry line should show the row keeping the resolved database:\n%s", line)
	}
}

func TestResolvedInitDBPath(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	cwd := "/work/proj"

	t.Run("flag wins and is made absolute", func(t *testing.T) {
		viper.Reset()
		viper.Set("storage.db_path", "/global/db.sqlite")
		if got := resolvedInitDBPath(cwd, "rel/x.sqlite", cfg); got != "/work/proj/rel/x.sqlite" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("no flag: what storage.db_path resolves to", func(t *testing.T) {
		viper.Reset()
		viper.Set("storage.db_path", "/global/db.sqlite")
		if got := resolvedInitDBPath(cwd, "", cfg); got != "/global/db.sqlite" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("value from the config being replaced is not carried over", func(t *testing.T) {
		viper.Reset()
		if err := os.WriteFile(cfg, []byte("storage:\n  db_path: /old/db.sqlite\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		viper.Set("storage.db_path", "/old/db.sqlite")
		got := resolvedInitDBPath(cwd, "", cfg)
		if got == "/old/db.sqlite" {
			t.Errorf("registered the db_path of the config init is replacing: %q", got)
		}
		if !strings.HasSuffix(got, "db.sqlite") {
			t.Errorf("got %q, want the global default", got)
		}
	})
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
