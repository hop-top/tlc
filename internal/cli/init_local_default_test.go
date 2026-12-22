package cli

// `tlc init` keeps a project's tasks in its own .tlc/db.sqlite unless it is
// told otherwise: --global|-g selects the global database, --db-path an
// explicit one. The config and the registry row agree on the choice.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/storage"
)

func initConfigPath(f initDryRunFixture) string {
	return filepath.Join(f.proj, ".tlc", "config.yaml")
}

func mustInit(t *testing.T, f initDryRunFixture, args ...string) string {
	t.Helper()
	out, code := f.run(t, append([]string{"init"}, args...)...)
	if code != 0 {
		t.Fatalf("init %v exit %d:\n%s", args, code, out)
	}
	return readConfigProjectID(t, initConfigPath(f))
}

func TestInit_DefaultIsLocalDatabase(t *testing.T) {
	f := newInitDryRunFixture(t)
	id := mustInit(t, f)
	want := localDB(t, f)

	if got := configStorageDBPath(t, initConfigPath(f)); got != want {
		t.Errorf("config storage.db_path = %q, want %q", got, want)
	}
	if got := registeredDBPath(t, f.dbPath, id); got != want {
		t.Errorf("registry db_path = %q, want %q", got, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Errorf("local database not created: %v", err)
	}
}

func TestInit_GlobalFlagSelectsGlobalDatabase(t *testing.T) {
	for _, flag := range []string{"--global", "-g"} {
		t.Run(flag, func(t *testing.T) {
			f := newInitDryRunFixture(t)
			id := mustInit(t, f, flag)

			if got := configStorageDBPath(t, initConfigPath(f)); got != f.dbPath {
				t.Errorf("config storage.db_path = %q, want global %q", got, f.dbPath)
			}
			if got := registeredDBPath(t, f.dbPath, id); got != f.dbPath {
				t.Errorf("registry db_path = %q, want global %q", got, f.dbPath)
			}
			if _, err := os.Stat(localDB(t, f)); !os.IsNotExist(err) {
				t.Errorf("--global created a local database (stat err: %v)", err)
			}
		})
	}
}

func TestInit_DBPathBeatsDefaultInConfigAndRegistry(t *testing.T) {
	f := newInitDryRunFixture(t)
	explicit := filepath.Join(f.home, "custom", "x.sqlite")
	id := mustInit(t, f, "--db-path", explicit)

	if got := configStorageDBPath(t, initConfigPath(f)); got != explicit {
		t.Errorf("config storage.db_path = %q, want %q", got, explicit)
	}
	if got := registeredDBPath(t, f.dbPath, id); got != explicit {
		t.Errorf("registry db_path = %q, want %q", got, explicit)
	}
	if _, err := os.Stat(explicit); err != nil {
		t.Errorf("explicit database not created: %v", err)
	}
}

func TestInit_GlobalWithDBPathIsUsageError(t *testing.T) {
	for _, flag := range []string{"--global", "-g"} {
		f := newInitDryRunFixture(t)
		before := treeSnapshot(t, f.home)
		out, code := f.run(t, "init", flag, "--db-path", "x.sqlite")
		if code != 2 {
			t.Errorf("%s with --db-path: exit %d, want 2:\n%s", flag, code, out)
		}
		if !strings.Contains(out, "--global") || !strings.Contains(out, "--db-path") {
			t.Errorf("message should name both flags:\n%s", out)
		}
		assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
	}
}

func TestInit_ReconnectKeepsResolvedPath(t *testing.T) {
	f := newInitDryRunFixture(t)
	id := mustInit(t, f, "-g")
	if err := os.RemoveAll(filepath.Join(f.proj, ".tlc")); err != nil {
		t.Fatal(err)
	}
	mustInit(t, f, "-g")
	if got := registeredDBPath(t, f.dbPath, id); got != f.dbPath {
		t.Errorf("reconnect db_path = %q, want %q", got, f.dbPath)
	}

	// Re-initializing the same project locally re-points the row there.
	if err := os.RemoveAll(filepath.Join(f.proj, ".tlc")); err != nil {
		t.Fatal(err)
	}
	mustInit(t, f)
	if got := registeredDBPath(t, f.dbPath, id); got != localDB(t, f) {
		t.Errorf("reconnect db_path = %q, want %q", got, localDB(t, f))
	}
}

func TestInit_RegistryTouchKeepsPath(t *testing.T) {
	f := newInitDryRunFixture(t)
	id := mustInit(t, f)
	want := localDB(t, f)

	// A later command refreshes last_seen_at in the registry.
	if out, code := f.run(t, "task", "list"); code != 0 {
		t.Fatalf("task list exit %d:\n%s", code, out)
	}
	if got := registeredDBPath(t, f.dbPath, id); got != want {
		t.Errorf("registry db_path after a touch = %q, want %q", got, want)
	}
}

func TestInitDryRun_ShowsChosenDatabaseAndRegistryRow(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want func(initDryRunFixture, *testing.T) string
	}{
		{"default", nil, func(f initDryRunFixture, t *testing.T) string { return localDB(t, f) }},
		{"global", []string{"-g"}, func(f initDryRunFixture, _ *testing.T) string { return f.dbPath }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newInitDryRunFixture(t)
			before := treeSnapshot(t, f.home)
			out, code := f.run(t, append([]string{"init", "--dry-run"}, c.args...)...)
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
			want := c.want(f, t)
			if line := storageLine(t, out); !strings.Contains(line, want) {
				t.Errorf("Storage line lacks %s:\n%s", want, line)
			}
			var reg string
			for _, l := range strings.Split(out, "\n") {
				if strings.Contains(l, "Registry") {
					reg = l
				}
			}
			if !strings.Contains(reg, "db_path "+want) {
				t.Errorf("Registry line lacks db_path %s:\n%s", want, reg)
			}
		})
	}
}

func TestInit_FromExportDefaultsLocalAndGlobalOverrides(t *testing.T) {
	t.Run("export path kept", func(t *testing.T) {
		f := newInitDryRunFixture(t)
		id := mustInit(t, f, "--no-track", "--from-export", writeDryRunExport(t))
		if got := configStorageDBPath(t, initConfigPath(f)); got != ".tlc/from-file.sqlite" {
			t.Errorf("config storage.db_path = %q", got)
		}
		proj, _ := filepath.EvalSymlinks(f.proj)
		if got := registeredDBPath(t, f.dbPath, id); got != filepath.Join(proj, ".tlc", "from-file.sqlite") {
			t.Errorf("registry db_path = %q", got)
		}
	})
	t.Run("-g beats the export", func(t *testing.T) {
		f := newInitDryRunFixture(t)
		id := mustInit(t, f, "-g", "--no-track", "--from-export", writeDryRunExport(t))
		if got := configStorageDBPath(t, initConfigPath(f)); got != f.dbPath {
			t.Errorf("config storage.db_path = %q, want %q", got, f.dbPath)
		}
		if got := registeredDBPath(t, f.dbPath, id); got != f.dbPath {
			t.Errorf("registry db_path = %q, want %q", got, f.dbPath)
		}
	})
}

func TestInit_FromExportUnsafePathNeedsFlag(t *testing.T) {
	f := newInitDryRunFixture(t)
	file := filepath.Join(f.home, "unsafe.yaml")
	body := "version: \"1\"\nconfig:\n  project:\n    id: acme/unsafe\n  storage:\n    backend: sqlite\n    db_path: /etc/elsewhere.sqlite\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := f.run(t, "init", "--from-export", file); code != 2 || !strings.Contains(out, "--global") {
		t.Fatalf("want usage error naming --global, exit %d:\n%s", code, out)
	}
	if out, code := f.run(t, "init", "-g", "--from-export", file); code != 0 {
		t.Fatalf("-g should decide: exit %d:\n%s", code, out)
	}
}

// A db_path from an export reaches the sqlite driver, which reads `?` as
// the start of connection parameters and `file:` as a URI. None of that
// may ride in on an untrusted file.
func TestValidDBPath_RejectsDSNSyntax(t *testing.T) {
	for _, bad := range []string{
		".tlc/x.sqlite?_pragma=journal_mode(OFF)",
		".tlc/x.sqlite#frag",
		".tlc/x%3Fy.sqlite",
		"file:.tlc/x.sqlite",
		"FILE:.tlc/x.sqlite",
		".tlc/x\n.sqlite",
		".tlc/x\x00.sqlite",
		"../x.sqlite",
		"/abs/x.sqlite",
	} {
		if err := validDBPath(bad); err == nil {
			t.Errorf("validDBPath(%q) accepted", bad)
		}
	}
	for _, ok := range []string{".tlc/db.sqlite", "data/my project/x.db"} {
		if err := validDBPath(ok); err != nil {
			t.Errorf("validDBPath(%q): %v", ok, err)
		}
	}
}

func TestInit_FromExportDSNPathIsUsageError(t *testing.T) {
	f := newInitDryRunFixture(t)
	file := filepath.Join(f.home, "dsn.yaml")
	body := "version: \"1\"\nconfig:\n  storage:\n    backend: sqlite\n    db_path: \".tlc/x.sqlite?_pragma=journal_mode(OFF)\"\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, f.home)
	if out, code := f.run(t, "init", "--from-export", file); code != 2 {
		t.Fatalf("exit %d, want 2:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}

func TestInit_InnerGitignoreCoversDatabaseFiles(t *testing.T) {
	f := newInitDryRunFixture(t)
	inner := filepath.Join(f.proj, ".tlc", ".gitignore")
	if err := os.MkdirAll(filepath.Dir(inner), 0o750); err != nil {
		t.Fatal(err)
	}
	// A pre-existing, partly matching file without a trailing newline.
	if err := os.WriteFile(inner, []byte("tasks/\n*.sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code := f.run(t, "init", "--force", "--dry-run"); code != 0 || !strings.Contains(out, "*.sqlite-wal") || strings.Contains(out, "append tasks/") {
		t.Fatalf("preview should list only the missing entries, exit %d:\n%s", code, out)
	}
	mustInit(t, f, "--force")
	raw, err := os.ReadFile(inner)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range innerGitignoreEntries {
		if n := strings.Count("\n"+string(raw), "\n"+want+"\n"); n != 1 {
			t.Errorf("%q appears %d times in:\n%s", want, n, raw)
		}
	}
}

func TestInit_FromExportSymlinkedDBPathIsRefused(t *testing.T) {
	outside := t.TempDir()
	cases := map[string]func(t *testing.T, proj string) string{
		"directory link": func(t *testing.T, proj string) string {
			if err := os.Symlink(outside, filepath.Join(proj, "link")); err != nil {
				t.Fatal(err)
			}
			return "link/new/x.sqlite"
		},
		"final component link": func(t *testing.T, proj string) string {
			if err := os.Symlink(filepath.Join(outside, "t.sqlite"), filepath.Join(proj, "x.sqlite")); err != nil {
				t.Fatal(err)
			}
			return "x.sqlite"
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			f := newInitDryRunFixture(t)
			rel := setup(t, f.proj)
			file := filepath.Join(f.home, "link.yaml")
			body := "version: \"1\"\nconfig:\n  storage:\n    backend: sqlite\n    db_path: " + rel + "\n"
			if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if out, code := f.run(t, "init", "--from-export", file); code != 2 || !strings.Contains(out, "symbolic link") {
				t.Fatalf("want usage error naming the symlink, exit %d:\n%s", code, out)
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("init wrote outside the project: %v", entries)
			}
			if _, err := os.Stat(initConfigPath(f)); !os.IsNotExist(err) {
				t.Errorf("config written despite the refusal (stat err: %v)", err)
			}
		})
	}
}

func TestInit_DatabaseCreateFailureLeavesNothingBehind(t *testing.T) {
	f := newInitDryRunFixture(t)
	blocker := filepath.Join(f.home, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code := f.run(t, "init", "--db-path", filepath.Join(blocker, "db.sqlite"))
	if code == 0 {
		t.Fatalf("init succeeded although the database cannot be created:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(f.proj, ".tlc")); !os.IsNotExist(err) {
		t.Errorf("config dir left behind (stat err: %v)", err)
	}
	if fileExists(f.dbPath) {
		s, err := storage.NewSQLiteStorage(f.dbPath)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.ListAllProjects(t.Context())
		_ = s.Close()
		if err != nil || len(rows) != 0 {
			t.Errorf("registry rows left behind: %v (err %v)", rows, err)
		}
	}
	// A retry without --force succeeds.
	mustInit(t, f)
}

// What a failed init must not remove: a config dir that was already there.
func TestInit_DatabaseCreateFailureKeepsExistingConfigDir(t *testing.T) {
	f := newInitDryRunFixture(t)
	marker := filepath.Join(f.proj, ".tlc", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(marker), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(f.home, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, code := f.run(t, "init", "--force", "--db-path", filepath.Join(blocker, "db.sqlite")); code == 0 {
		t.Fatal("init succeeded although the database cannot be created")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("pre-existing config dir content removed: %v", err)
	}
}
