package cli

// End-to-end coverage for the two keys that decide where a project's
// tasks live: project.id and storage.db_path in the project config.
//
// A project config that sets them must be honored identically by
// `config get`, `config list` and the real storage/registry resolution,
// from the project root, from a subdirectory and with -C, whatever the
// layout around it. Every case drives the real binary on real files.
//
// No TLC_* variable is set unless a case is about one: the rest of the
// e2e suite pins TLC_STORAGE_DB_PATH, which shadows the very key under
// test.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// projEnv is an isolated environment with no TLC_* pins at all.
func projEnv(t *testing.T, home string, extra ...string) []string {
	t.Helper()
	env := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"GIT_HOP_DATA_HOME=" + filepath.Join(home, ".hopdata"),
	}
	for _, e := range os.Environ() {
		key := strings.SplitN(e, "=", 2)[0]
		switch {
		case strings.HasPrefix(key, "TLC_"), strings.HasPrefix(key, "GIT_"),
			strings.HasPrefix(key, "XDG_"), key == "HOME", key == "USERPROFILE",
			key == "APS_DATA_PATH":
			continue
		}
		env = append(env, e)
	}
	return append(env, extra...)
}

// projTree makes a private root (symlinks resolved, so paths compare
// equal to what the binary prints) plus a home beside it.
func projTree(t *testing.T) (root, home string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(base, "work")
	home = filepath.Join(base, "home")
	for _, d := range []string{root, home} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root, home
}

func projCfg(id, dbPath string) string {
	return "project:\n  id: " + id + "\nstorage:\n  backend: sqlite\n  db_path: " + dbPath + "\n"
}

func cfgGet(t *testing.T, bin, cwd string, env []string, key string, args ...string) string {
	t.Helper()
	out := runTLCOK(t, bin, cwd, env, append(args, "config", "get", key)...)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

func cfgListValue(t *testing.T, bin, cwd string, env []string, key string, args ...string) string {
	t.Helper()
	out := runTLCOK(t, bin, cwd, env, append(args, "config", "list")...)
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+": "); ok {
			return v
		}
	}
	return ""
}

func taskProjectID(t *testing.T, bin, cwd string, env []string, args ...string) string {
	t.Helper()
	out := runTLCOK(t, bin, cwd, env, append(args, "task", "show", "T-0001", "--format", "json")...)
	var p struct {
		Task struct {
			ProjectID string `json:"project_id"`
		} `json:"task"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return p.Task.ProjectID
}

// TestProjectKeysAbsoluteStandalone: the filed repro. Absolute db_path and
// a project.id in .tlc/config.yaml, from root, subdirectory and -C.
func TestProjectKeysAbsoluteStandalone(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	db := filepath.Join(root, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/abs", db))
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)

	for _, c := range []struct {
		name, cwd string
		args      []string
	}{
		{"root", root, nil},
		{"subdir", sub, nil},
		{"dash-C", home, []string{"-C", root}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := cfgGet(t, bin, c.cwd, env, "storage.db_path", c.args...); got != db {
				t.Errorf("config get storage.db_path = %q, want %q", got, db)
			}
			if got := cfgGet(t, bin, c.cwd, env, "project.id", c.args...); got != "acme/abs" {
				t.Errorf("config get project.id = %q, want acme/abs", got)
			}
			if got := cfgListValue(t, bin, c.cwd, env, "storage.db_path", c.args...); got != db {
				t.Errorf("config list storage.db_path = %q, want %q", got, db)
			}
			if got := cfgListValue(t, bin, c.cwd, env, "project.id", c.args...); got != "acme/abs" {
				t.Errorf("config list project.id = %q, want acme/abs", got)
			}
		})
	}

	// Storage resolution: a task created from a subdirectory lands in the
	// configured DB under the configured project, and is visible from -C.
	runTLCOK(t, bin, sub, env, "task", "create", "from subdir")
	if !fileExists(db) {
		t.Fatalf("task create did not use %s", db)
	}
	if got := taskProjectID(t, bin, home, env, "-C", root); got != "acme/abs" {
		t.Errorf("task project_id = %q, want acme/abs", got)
	}
	if fileExists(filepath.Join(home, ".local", "share", "tlc", "db.sqlite")) {
		t.Errorf("global DB was created; the project DB should have been used")
	}
}

// TestProjectKeysRelativeDBPathAnchoredAtProjectRoot: a relative db_path
// means the same file from every directory — the project root, the
// directory holding .tlc/ — never the caller's cwd.
func TestProjectKeysRelativeDBPathAnchoredAtProjectRoot(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/rel", ".tlc/db.sqlite"))
	sub := filepath.Join(root, "pkg", "deep")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)
	want := filepath.Join(root, ".tlc", "db.sqlite")

	for _, c := range []struct {
		name, cwd string
		args      []string
	}{
		{"root", root, nil},
		{"subdir", sub, nil},
		{"dash-C", home, []string{"-C", root}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := cfgGet(t, bin, c.cwd, env, "storage.db_path", c.args...); got != want {
				t.Errorf("config get storage.db_path = %q, want %q", got, want)
			}
			if got := cfgListValue(t, bin, c.cwd, env, "storage.db_path", c.args...); got != want {
				t.Errorf("config list storage.db_path = %q, want %q", got, want)
			}
		})
	}

	runTLCOK(t, bin, sub, env, "task", "create", "from deep subdir")
	if !fileExists(want) {
		t.Fatalf("task create did not use %s", want)
	}
	if fileExists(filepath.Join(sub, ".tlc", "db.sqlite")) || fileExists(filepath.Join(root, "pkg", ".tlc")) {
		t.Errorf("stray database created under the working directory")
	}
	// Same task visible from the root.
	if out := runTLCOK(t, bin, root, env, "task", "list"); !strings.Contains(out, "from deep subdir") {
		t.Errorf("root does not see the task:\n%s", out)
	}
}

// TestProjectKeysRelativeDBPathCustomName: a relative path that is not the
// default name resolves against the root too.
func TestProjectKeysRelativeDBPathCustomName(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/custom", "data/tasks.db"))
	sub := filepath.Join(root, "x")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)
	runTLCOK(t, bin, sub, env, "task", "create", "custom")
	if !fileExists(filepath.Join(root, "data", "tasks.db")) {
		t.Errorf("database not at <root>/data/tasks.db")
	}
}

// TestProjectKeysPrecedence: flags and -c, then env, then project config,
// then user config, then defaults.
func TestProjectKeysPrecedence(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	projDB := filepath.Join(root, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/proj", projDB))
	userDB := filepath.Join(home, "user.sqlite")
	writeLayerConfig(t, filepath.Join(home, ".config", "tlc", "config.yaml"),
		"project:\n  id: acme/user\nstorage:\n  db_path: "+userDB+"\n")
	envDB := filepath.Join(home, "env.sqlite")
	flagDB := filepath.Join(home, "flag.sqlite")

	t.Run("project beats user", func(t *testing.T) {
		env := projEnv(t, home)
		if got := cfgGet(t, bin, root, env, "storage.db_path"); got != projDB {
			t.Errorf("db_path = %q, want %q", got, projDB)
		}
		if got := cfgGet(t, bin, root, env, "project.id"); got != "acme/proj" {
			t.Errorf("project.id = %q", got)
		}
	})
	t.Run("env beats project", func(t *testing.T) {
		env := projEnv(t, home, "TLC_STORAGE_DB_PATH="+envDB, "TLC_PROJECT_ID=acme/env")
		if got := cfgGet(t, bin, root, env, "storage.db_path"); got != envDB {
			t.Errorf("db_path = %q, want %q", got, envDB)
		}
		if got := cfgGet(t, bin, root, env, "project.id"); got != "acme/env" {
			t.Errorf("project.id = %q, want acme/env", got)
		}
		runTLCOK(t, bin, root, env, "task", "create", "env")
		if !fileExists(envDB) {
			t.Errorf("env DB not used")
		}
	})
	t.Run("-c beats env", func(t *testing.T) {
		env := projEnv(t, home, "TLC_STORAGE_DB_PATH="+envDB)
		if got := cfgGet(t, bin, root, env, "storage.db_path", "-c", "storage.db_path="+flagDB); got != flagDB {
			t.Errorf("db_path = %q, want %q", got, flagDB)
		}
		if got := cfgGet(t, bin, root, env, "project.id", "-c", "project.id=acme/flag"); got != "acme/flag" {
			t.Errorf("project.id = %q, want acme/flag", got)
		}
	})
	t.Run("-c relative key=value stays cwd-relative", func(t *testing.T) {
		env := projEnv(t, home)
		sub := filepath.Join(root, "s")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := cfgGet(t, bin, sub, env, "storage.db_path", "-c", "storage.db_path=rel.sqlite"); got != "rel.sqlite" {
			t.Errorf("db_path = %q, want the override verbatim", got)
		}
	})
	t.Run("same relative string from env or -c is not anchored", func(t *testing.T) {
		relRoot, relHome := projTree(t)
		writeLayerConfig(t, filepath.Join(relRoot, ".tlc", "config.yaml"), projCfg("acme/same", ".tlc/db.sqlite"))
		sub := filepath.Join(relRoot, "s")
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		env := projEnv(t, relHome, "TLC_STORAGE_DB_PATH=.tlc/db.sqlite")
		if got := cfgGet(t, bin, sub, env, "storage.db_path"); got != ".tlc/db.sqlite" {
			t.Errorf("env: db_path = %q, want the value verbatim", got)
		}
		env = projEnv(t, relHome)
		if got := cfgGet(t, bin, sub, env, "storage.db_path", "-c", "storage.db_path=.tlc/db.sqlite"); got != ".tlc/db.sqlite" {
			t.Errorf("-c: db_path = %q, want the value verbatim", got)
		}
	})
	t.Run("user config when no project config", func(t *testing.T) {
		env := projEnv(t, home)
		other := filepath.Join(home, "elsewhere")
		if err := os.MkdirAll(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := cfgGet(t, bin, other, env, "storage.db_path"); got != userDB {
			t.Errorf("db_path = %q, want %q", got, userDB)
		}
	})
}

// TestProjectKeysDefaultWithoutConfig: nothing set anywhere resolves to the
// global default under the data dir.
func TestProjectKeysDefaultWithoutConfig(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	env := projEnv(t, home)
	got := cfgGet(t, bin, root, env, "storage.db_path")
	if !strings.HasPrefix(got, home) || !strings.HasSuffix(got, "db.sqlite") {
		t.Errorf("default db_path = %q, want a db.sqlite under %s", got, home)
	}
}

// TestProjectKeysFlatDotKeys: `project.id:` / `storage.db_path:` written as
// dotted top-level keys load like the nested form.
func TestProjectKeysFlatDotKeys(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	db := filepath.Join(root, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"),
		"project.id: acme/flat\nstorage.db_path: "+db+"\n")
	env := projEnv(t, home)
	if got := cfgGet(t, bin, root, env, "storage.db_path"); got != db {
		t.Errorf("db_path = %q, want %q", got, db)
	}
	if got := cfgGet(t, bin, root, env, "project.id"); got != "acme/flat" {
		t.Errorf("project.id = %q", got)
	}
}

// TestProjectKeysFlatDotFile: the .tlc.yaml flat file works as well.
func TestProjectKeysFlatDotFile(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	db := filepath.Join(root, "flat.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc.yaml"), projCfg("acme/flatfile", db))
	env := projEnv(t, home)
	if got := cfgGet(t, bin, root, env, "storage.db_path"); got != db {
		t.Errorf("db_path = %q, want %q", got, db)
	}
	if got := cfgGet(t, bin, root, env, "project.id"); got != "acme/flatfile" {
		t.Errorf("project.id = %q", got)
	}
}

// TestProjectKeysClosestWins: a nested project's keys beat an ancestor's.
func TestProjectKeysClosestWins(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	child := filepath.Join(root, "child")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/parent", filepath.Join(root, "p.sqlite")))
	writeLayerConfig(t, filepath.Join(child, ".tlc", "config.yaml"), projCfg("acme/child", filepath.Join(child, "c.sqlite")))
	env := projEnv(t, home)
	if got := cfgGet(t, bin, child, env, "project.id"); got != "acme/child" {
		t.Errorf("project.id = %q, want acme/child", got)
	}
	if got := cfgGet(t, bin, child, env, "storage.db_path"); got != filepath.Join(child, "c.sqlite") {
		t.Errorf("db_path = %q", got)
	}
}

// TestProjectKeysStandaloneBareHopDir: a bare .hop/ (repair scaffolding,
// no tlc config inside) does not hide .tlc/config.yaml.
func TestProjectKeysStandaloneBareHopDir(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	db := filepath.Join(root, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/bare", db))
	if err := os.MkdirAll(filepath.Join(root, ".hop", "backups"), 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)
	if got := cfgGet(t, bin, root, env, "storage.db_path"); got != db {
		t.Errorf("db_path = %q, want %q", got, db)
	}
	if got := cfgGet(t, bin, root, env, "project.id"); got != "acme/bare" {
		t.Errorf("project.id = %q", got)
	}
}

// TestProjectKeysStandaloneInsideHopHub: a standalone project nested under
// a hub that carries .hop/tlc/config.yaml. Mode detection says hop for the
// whole subtree, but the project's own .tlc/config.yaml is the closest
// config and must still load; the hub's keys are only the fallback.
func TestProjectKeysStandaloneInsideHopHub(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	hubDB := filepath.Join(root, ".hop", "tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".hop", "tlc", "config.yaml"), projCfg("hub/x", hubDB))
	child := filepath.Join(root, "child")
	childDB := filepath.Join(child, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(child, ".tlc", "config.yaml"), projCfg("acme/child", childDB))
	sub := filepath.Join(child, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)

	for _, c := range []struct {
		name, cwd string
		args      []string
	}{
		{"child root", child, nil},
		{"child subdir", sub, nil},
		{"dash-C", home, []string{"-C", child}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := cfgGet(t, bin, c.cwd, env, "project.id", c.args...); got != "acme/child" {
				t.Errorf("project.id = %q, want acme/child", got)
			}
			if got := cfgGet(t, bin, c.cwd, env, "storage.db_path", c.args...); got != childDB {
				t.Errorf("db_path = %q, want %q", got, childDB)
			}
		})
	}
	// The hub itself keeps its own keys.
	if got := cfgGet(t, bin, root, env, "project.id"); got != "hub/x" {
		t.Errorf("hub project.id = %q, want hub/x", got)
	}
	if got := cfgGet(t, bin, root, env, "storage.db_path"); got != hubDB {
		t.Errorf("hub db_path = %q, want %q", got, hubDB)
	}
}

// TestProjectKeysHopHubLayout: the hop layout loads both keys, with a
// relative path anchored at the hub root (the directory holding .hop/).
func TestProjectKeysHopHubLayout(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	writeLayerConfig(t, filepath.Join(root, ".hop", "tlc", "config.yaml"),
		projCfg("acme/hub", ".hop/tlc/db.sqlite"))
	sub := filepath.Join(root, "hops", "main")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	env := projEnv(t, home)
	want := filepath.Join(root, ".hop", "tlc", "db.sqlite")
	for _, cwd := range []string{root, sub} {
		if got := cfgGet(t, bin, cwd, env, "storage.db_path"); got != want {
			t.Errorf("from %s: db_path = %q, want %q", cwd, got, want)
		}
		if got := cfgGet(t, bin, cwd, env, "project.id"); got != "acme/hub" {
			t.Errorf("from %s: project.id = %q", cwd, got)
		}
	}
	runTLCOK(t, bin, sub, env, "task", "create", "hub task")
	if !fileExists(want) {
		t.Errorf("hub DB %s not used", want)
	}
}

// TestProjectKeysForcedHopModeStandaloneConfig: TLC_MODE=hop with only a
// standalone config keeps reading it.
func TestProjectKeysForcedHopModeStandaloneConfig(t *testing.T) {
	bin := buildTLCBinary(t)
	root, home := projTree(t)
	db := filepath.Join(root, ".tlc", "db.sqlite")
	writeLayerConfig(t, filepath.Join(root, ".tlc", "config.yaml"), projCfg("acme/forced", db))
	env := projEnv(t, home, "TLC_MODE=hop")
	if got := cfgGet(t, bin, root, env, "storage.db_path"); got != db {
		t.Errorf("db_path = %q, want %q", got, db)
	}
}
