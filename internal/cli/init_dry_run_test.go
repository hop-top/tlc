package cli

// `tlc init --dry-run` advertises "this command honors --dry-run" but
// scaffolded the project anyway: config.yaml, the inner .gitignore, the
// registry row and the database all appeared, and a following plain
// `tlc init` refused with "already initialized".
//
// These run the real binary — --dry-run and --format are registered by
// the production root — against a private HOME/XDG tree and a pinned
// database path, and compare byte-level snapshots of everything the
// command could have touched.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"hop.top/tlc/internal/storage"
)

// initDryRunFixture lays out a private world: a project directory to run
// in, a pinned (and not yet existing) registry database, and an env that
// confines HOME and XDG to the same tree.
type initDryRunFixture struct {
	bin    string
	home   string
	proj   string
	dbPath string
	env    []string
}

func newInitDryRunFixture(t *testing.T) initDryRunFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix-only: snapshots and git fixtures")
	}
	home := t.TempDir()
	proj := filepath.Join(home, "work", "probe")
	if err := os.MkdirAll(proj, 0o750); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	dbPath := filepath.Join(home, "registry", "db.sqlite")
	return initDryRunFixture{
		bin:    buildTLCBinary(t),
		home:   home,
		proj:   proj,
		dbPath: dbPath,
		env:    e2eEnv(t, home, dbPath),
	}
}

func (f initDryRunFixture) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return runTLC(t, f.bin, f.proj, f.env, args...)
}

func (f initDryRunFixture) runStdout(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), f.bin, args...)
	cmd.Env = f.env
	cmd.Dir = f.proj
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("tlc %v: %v\nstdout:\n%s\nstderr:\n%s", args, err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

// treeSnapshot renders every path under root with its mode and content
// hash, so a created, edited or removed file or directory shows up.
func treeSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		// The process log and its directory are created by the root
		// command's logger setup for every invocation, whatever the
		// command; they are not init's writes.
		switch rel {
		case ".local", ".local/share", ".local/share/tlc", ".local/share/tlc/tlc.log":
			return nil
		}
		if d.IsDir() {
			snap[rel+"/"] = "dir"
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		snap[rel] = hex.EncodeToString(sum[:8])
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snap
}

func assertTreeUnchanged(t *testing.T, before, after map[string]string) {
	t.Helper()
	var diff []string
	for k, v := range after {
		if bv, ok := before[k]; !ok {
			diff = append(diff, "+ "+k)
		} else if bv != v {
			diff = append(diff, "~ "+k)
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			diff = append(diff, "- "+k)
		}
	}
	if len(diff) > 0 {
		sort.Strings(diff)
		t.Errorf("dry run changed the tree:\n  %s", strings.Join(diff, "\n  "))
	}
}

func readConfigProjectID(t *testing.T, cfgPath string) string {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read %s: %v", cfgPath, err)
	}
	var doc struct {
		Project struct {
			ID string `yaml:"id"`
		} `yaml:"project"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v", cfgPath, err)
	}
	return doc.Project.ID
}

func TestInitDryRun_FreshDirWritesNothing(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run")
	if code != 0 {
		t.Fatalf("init --dry-run exit %d:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))

	if _, err := os.Stat(filepath.Join(f.proj, ".tlc")); !os.IsNotExist(err) {
		t.Errorf(".tlc exists after a dry run (stat err: %v)", err)
	}
	if _, err := os.Stat(f.dbPath); !os.IsNotExist(err) {
		t.Errorf("registry database exists after a dry run (stat err: %v)", err)
	}

	cfgPath := filepath.Join(f.proj, ".tlc", "config.yaml")
	for _, want := range []string{"Dry run — would", cfgPath, f.dbPath} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}

	// A real init right after succeeds without --force, and records the
	// project id the preview named.
	if rout, rcode := f.run(t, "init"); rcode != 0 {
		t.Fatalf("real init after dry run exit %d:\n%s", rcode, rout)
	}
	id := readConfigProjectID(t, cfgPath)
	if id == "" || !strings.Contains(out, id) {
		t.Errorf("preview does not name project id %q:\n%s", id, out)
	}
}

func TestInitDryRun_FlagsReflectedNothingWritten(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run", "--storage", "sqlite", "--db-path", "custom/probe.sqlite")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
	for _, want := range []string{"sqlite", "custom/probe.sqlite"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
}

func TestInitDryRun_ExistingConfigSameFailure(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("setup init exit %d:\n%s", code, out)
	}
	before := treeSnapshot(t, f.home)

	realOut, realCode := f.run(t, "init")
	dryOut, dryCode := f.run(t, "init", "--dry-run")
	if realCode == 0 {
		t.Fatalf("a second init must fail, got exit 0:\n%s", realOut)
	}
	if dryCode != realCode {
		t.Errorf("dry run exit %d, real run exit %d", dryCode, realCode)
	}
	if dryOut != realOut {
		t.Errorf("dry run message differs from the real run\nreal:\n%s\ndry:\n%s", realOut, dryOut)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}

func TestInitDryRun_ForceOverwriteLeavesFileAlone(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("setup init exit %d:\n%s", code, out)
	}
	cfgPath := filepath.Join(f.proj, ".tlc", "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("version: 0.1\nproject:\n  id: hand-edited\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--force", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "overwrite") {
		t.Errorf("preview does not say it would overwrite:\n%s", out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}

func TestInitDryRun_GitIgnoreUntouched(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		existing *string
	}{
		{name: "no gitignore"},
		{name: "existing gitignore", existing: ptr("node_modules/\n")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newInitDryRunFixture(t)
			if err := os.Mkdir(filepath.Join(f.proj, ".git"), 0o750); err != nil {
				t.Fatal(err)
			}
			if tc.existing != nil {
				if err := os.WriteFile(filepath.Join(f.proj, ".gitignore"), []byte(*tc.existing), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := treeSnapshot(t, f.home)

			out, code := f.run(t, "init", "--dry-run", "--track")
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
			if !strings.Contains(out, ".gitignore") {
				t.Errorf("preview does not mention the .gitignore change:\n%s", out)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestInitDryRun_RegistryRowUntouched(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)

	// Fresh registry: the dry run must not create the row (or the file).
	if _, code := f.run(t, "init", "--dry-run"); code != 0 {
		t.Fatalf("dry run failed")
	}
	if _, err := os.Stat(f.dbPath); !os.IsNotExist(err) {
		t.Fatalf("registry database created by a dry run (stat err: %v)", err)
	}

	// Registered project: the dry run must not update the row.
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("real init exit %d:\n%s", code, out)
	}
	cfgDir := filepath.Join(f.proj, ".tlc")
	id := readConfigProjectID(t, filepath.Join(cfgDir, "config.yaml"))
	rowBefore := registryRow(t, f.dbPath, id)
	if rowBefore == "" {
		t.Fatalf("setup: real init did not register %q", id)
	}
	if err := os.RemoveAll(cfgDir); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if got := registryRow(t, f.dbPath, id); got != rowBefore {
		t.Errorf("registry row changed:\nbefore %s\nafter  %s", rowBefore, got)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
	if !strings.Contains(strings.ToLower(out), "reconnect") {
		t.Errorf("preview does not say it would reconnect the registered project:\n%s", out)
	}
}

func registryRow(t *testing.T, dbPath, id string) string {
	t.Helper()
	s, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		t.Fatalf("open registry: %v", err)
	}
	defer func() { _ = s.Close() }()
	p, err := s.LookupProject(context.Background(), id)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	if p == nil {
		return ""
	}
	b, _ := json.Marshal(p)
	return string(b)
}

func TestInitDryRun_DuplicateIDNoPrompt(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	if out, code := f.run(t, "init"); code != 0 {
		t.Fatalf("setup init exit %d:\n%s", code, out)
	}
	cfgDir := filepath.Join(f.proj, ".tlc")
	id := readConfigProjectID(t, filepath.Join(cfgDir, "config.yaml"))
	seedTasks(t, f.dbPath, e2eTaskSeed{Total: 1, Project: id})
	if err := os.RemoveAll(cfgDir); err != nil {
		t.Fatal(err)
	}
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run", "--duplicate-id-strategy", "unique")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, id+"-probe") {
		t.Errorf("unique strategy should name %q:\n%s", id+"-probe", out)
	}

	// The strategy recorded as "prompt" (here via the environment, as the
	// config key would supply it) makes a real run ask on a terminal; a
	// dry run takes the non-interactive answer and says so.
	f.env = append(f.env, "TLC_PROJECT_DUPLICATE_ID_STRATEGY=prompt")
	out, code = f.run(t, "init", "--dry-run")
	if code != 0 {
		t.Fatalf("prompt strategy exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "non-interactive") {
		t.Errorf("prompt strategy should say it took the non-interactive answer:\n%s", out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}

func TestInitDryRun_StructuredFormat(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	before := treeSnapshot(t, f.home)

	out := f.runStdout(t, "init", "--dry-run", "--format", "json")
	var doc struct {
		Effects []struct {
			Kind   string `json:"kind"`
			Target string `json:"target"`
		} `json:"effects"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s", err, out)
	}
	targets := make([]string, 0, len(doc.Effects))
	for _, e := range doc.Effects {
		targets = append(targets, e.Target)
	}
	if !strings.Contains(strings.Join(targets, "\n"), "config.yaml") {
		t.Errorf("plan effects do not name config.yaml: %v", targets)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}

// storageLine returns the "Storage:" row of a text preview.
func storageLine(t *testing.T, out string) string {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "Storage:") {
			return strings.TrimSpace(l)
		}
	}
	t.Fatalf("no Storage line in preview:\n%s", out)
	return ""
}

// A config that sets storage.db_path and is overwritten by `init --force`
// without --db-path leaves the project on the database a config with no
// storage.db_path resolves to. The Storage line must name that database,
// say the old setting is dropped, and label only the real global default
// as such. No database is pinned through the environment here: the pin
// would hide the very resolution under test.
func TestInitDryRun_ForceDroppedDBPath(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	env := make([]string, 0, len(f.env))
	for _, e := range f.env {
		if !strings.HasPrefix(e, "TLC_STORAGE_DB_PATH=") {
			env = append(env, e)
		}
	}
	f.env = env
	globalDB := filepath.Join(f.home, ".local", "share", "tlc", "db.sqlite")

	if out, code := f.run(t, "init", "--db-path", ".tlc/db.sqlite"); code != 0 {
		t.Fatalf("setup init exit %d:\n%s", code, out)
	}
	cfgPath := filepath.Join(f.proj, ".tlc", "config.yaml")
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--force", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	line := storageLine(t, out)
	if !strings.Contains(line, globalDB) || !strings.Contains(line, "(global default)") {
		t.Errorf("Storage line should name the global default %s:\n%s", globalDB, line)
	}
	if !strings.Contains(line, `storage.db_path ".tlc/db.sqlite"`) || !strings.Contains(line, "dropped") {
		t.Errorf("Storage line should say the old storage.db_path is dropped:\n%s", line)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))

	// Structured form carries the same information.
	jout := f.runStdout(t, "init", "--force", "--dry-run", "--format", "json")
	if !strings.Contains(jout, globalDB) || !strings.Contains(jout, "dropped") {
		t.Errorf("plan detail lacks the database or the dropped setting:\n%s", jout)
	}

	// The real run does what the preview said.
	if rout, rcode := f.run(t, "init", "--force"); rcode != 0 {
		t.Fatalf("real init --force exit %d:\n%s", rcode, rout)
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Storage map[string]any `yaml:"storage"`
	}
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if v, ok := cfg.Storage["db_path"]; ok {
		t.Errorf("real run kept storage.db_path = %v; the preview said it is dropped", v)
	}
	if tout, tcode := f.run(t, "task", "create", "probe"); tcode != 0 {
		t.Fatalf("task create exit %d:\n%s", tcode, tout)
	}
	db, err := sql.Open("sqlite", globalDB)
	if err != nil {
		t.Fatalf("open previewed database %s: %v", globalDB, err)
	}
	defer func() { _ = db.Close() }()
	var n int
	if err := db.QueryRowContext(context.Background(),
		"SELECT count(*) FROM tasks WHERE title = 'probe'").Scan(&n); err != nil || n != 1 {
		t.Errorf("following command did not store its task in the previewed database %s (count %d, err %v)",
			globalDB, n, err)
	}
}
