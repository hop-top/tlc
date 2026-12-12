package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
)

// sourceConfigYAML is a project config with a project-local database and
// keys init never writes by default.
const sourceConfigYAML = `version: 0.1
output:
  color: false
  format: json
project:
  duplicate_id_strategy: unique
  fallback_mode: detected
  id: acme/widgets
storage:
  backend: sqlite
  db_path: .tlc/db.sqlite
git:
  track: false
inbox:
  auto_process: true
`

// useProjectDir makes dir the working directory with config.yaml (when
// cfgYAML is not empty) in its .tlc directory loaded as the project config,
// the way a fresh process would load it.
func useProjectDir(t *testing.T, dir, cfgYAML string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	origDir, _ := os.Getwd() //nolint:errcheck // test setup
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cfgFile = ""
		_ = os.Chdir(origDir) //nolint:errcheck // test cleanup
		core.ResetDetectionCache()
	})
	viper.Reset()
	cfgFile = ""
	if cfgYAML != "" {
		if err := os.MkdirAll(filepath.Join(dir, ".tlc"), 0o750); err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, ".tlc", "config.yaml")
		if err := os.WriteFile(p, []byte(cfgYAML), 0o600); err != nil {
			t.Fatal(err)
		}
		loadProjectConfig(t, p)
	}
	dbSyncOnce = sync.Once{}
	dbSyncOnce.Do(func() {}) // no todo.txt ingestion from the machine
	touchOnce = sync.Once{}
	core.ResetDetectionCache()
	core.ResetDefaultWorkflow()
	resetTaskFlags()
}

// loadProjectConfig loads the config file at p the way a fresh process
// would, and names it as the file initConfig reads.
func loadProjectConfig(t *testing.T, p string) {
	t.Helper()
	cfgFile = p
	viper.SetConfigFile(p)
	if err := viper.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
}

func readExportYAML(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return m
}

func configMap(t *testing.T, src string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := yaml.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func isUsageErr(err error) bool {
	var oe *output.Error
	return errors.As(err, &oe) && oe.Code == output.CodeUsage
}

func TestProjectExportCarriesProjectConfig(t *testing.T) {
	withTestLock(func() {
		useProjectDir(t, t.TempDir(), sourceConfigYAML)
		file := filepath.Join(t.TempDir(), "out.yaml")
		if out, err := runProjectCmd(t, "export", file); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		got := readExportYAML(t, file)["config"]
		if !reflect.DeepEqual(got, any(configMap(t, sourceConfigYAML))) {
			t.Fatalf("config = %#v\nwant %#v", got, configMap(t, sourceConfigYAML))
		}
	})
}

func TestProjectExportJSONCarriesProjectConfig(t *testing.T) {
	withTestLock(func() {
		useProjectDir(t, t.TempDir(), sourceConfigYAML)
		file := filepath.Join(t.TempDir(), "out.json")
		if out, err := runProjectCmd(t, "export", file, "--format", "json"); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		cfg, _ := readExportYAML(t, file)["config"].(map[string]any)
		storage, _ := cfg["storage"].(map[string]any)
		if storage["db_path"] != ".tlc/db.sqlite" {
			t.Fatalf("json config.storage.db_path = %v", storage["db_path"])
		}
	})
}

func TestProjectExportWithoutProjectConfigHasNoConfigKey(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		file := filepath.Join(t.TempDir(), "out.yaml")
		if out, err := runProjectCmd(t, "export", file); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		if _, ok := readExportYAML(t, file)["config"]; ok {
			t.Fatal("export without a project config must not carry a config key")
		}
	})
}

// runInitFromExport runs `tlc init <args>` in a fresh directory and returns
// the directory and the command error.
func runInitFromExport(t *testing.T, args ...string) (string, error) {
	t.Helper()
	dir, _, err := runInitFromExportOut(t, args...)
	return dir, err
}

// runInitFromExportOut is runInitFromExport that also returns the output.
func runInitFromExportOut(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	dir := t.TempDir()
	useProjectDir(t, dir, "")
	isolateInitTest(t)
	cmd := newTestCmd()
	cmd.AddCommand(newTestInitCmd())
	buf := new(strings.Builder)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(append([]string{"init"}, args...))
	err := cmd.Execute()
	return dir, buf.String(), err
}

func exportFileWithConfig(t *testing.T, name, cfgYAML string, asJSON bool) string {
	t.Helper()
	exp := core.ProjectExport{Version: "1", Tasks: []*core.Task{}}
	if cfgYAML != "" {
		exp.Config = configMap(t, cfgYAML)
	}
	if !asJSON {
		return writeExportFile(t, exp)
	}
	data, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), name+".json")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestInitFromExportWritesTheSourceConfig(t *testing.T) {
	for _, asJSON := range []bool{false, true} {
		name := "yaml"
		if asJSON {
			name = "json"
		}
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				file := exportFileWithConfig(t, "in", sourceConfigYAML, asJSON)
				dir, err := runInitFromExport(t, "--from-export", file)
				if err != nil {
					t.Fatalf("init: %v", err)
				}
				got := readExportYAML(t, filepath.Join(dir, ".tlc", "config.yaml"))
				want := configMap(t, sourceConfigYAML)
				delete(want, "inbox") // not an allowlisted key
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("config = %#v\nwant   %#v", got, want)
				}
			})
		})
	}
}

func TestInitFromExportExplicitFlagsWinOverTheFile(t *testing.T) {
	withTestLock(func() {
		file := exportFileWithConfig(t, "in.yaml", sourceConfigYAML, false)
		dir, err := runInitFromExport(t, "--from-export", file,
			"--db-path", "/elsewhere/db.sqlite", "--storage", "sqlite",
			"--fallback-mode", "auto", "--duplicate-id-strategy", "share")
		if err != nil {
			t.Fatalf("init: %v", err)
		}
		got := readExportYAML(t, filepath.Join(dir, ".tlc", "config.yaml"))
		want := configMap(t, sourceConfigYAML)
		delete(want, "inbox")
		want["storage"].(map[string]any)["db_path"] = "/elsewhere/db.sqlite"
		want["project"].(map[string]any)["fallback_mode"] = "auto"
		want["project"].(map[string]any)["duplicate_id_strategy"] = "share"
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("config = %#v\nwant   %#v", got, want)
		}
	})
}

func TestInitFromExportFileValuesBeatDefaults(t *testing.T) {
	withTestLock(func() {
		// Only a db_path in the file: the rest comes from defaults, and
		// the file's project id replaces the inferred one.
		file := exportFileWithConfig(t, "in.yaml", "project:\n  id: only/id\nstorage:\n  db_path: rel/db.sqlite\n", false)
		dir, err := runInitFromExport(t, "--from-export", file)
		if err != nil {
			t.Fatalf("init: %v", err)
		}
		got := readExportYAML(t, filepath.Join(dir, ".tlc", "config.yaml"))
		proj := got["project"].(map[string]any)
		st := got["storage"].(map[string]any)
		if proj["id"] != "only/id" || st["db_path"] != "rel/db.sqlite" {
			t.Fatalf("file values lost: %#v", got)
		}
		if st["backend"] != "sqlite" || proj["fallback_mode"] != "auto" || proj["duplicate_id_strategy"] != "share" {
			t.Fatalf("defaults not filled: %#v", got)
		}
	})
}

func TestInitFromExportBadFilesAreUsageErrorsAndWriteNothing(t *testing.T) {
	notExport := filepath.Join(t.TempDir(), "plain.txt")
	if err := os.WriteFile(notExport, []byte("hello, not an export\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherYAML := filepath.Join(t.TempDir(), "other.yaml")
	if err := os.WriteFile(otherYAML, []byte("foo: bar\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(t *testing.T) string{
		"no config key": func(t *testing.T) string { return exportFileWithConfig(t, "in.yaml", "", false) },
		"missing file":  func(*testing.T) string { return filepath.Join(os.TempDir(), "tlc-no-such-export.yaml") },
		"plain text":    func(*testing.T) string { return notExport },
		"other yaml":    func(*testing.T) string { return otherYAML },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				dir, err := runInitFromExport(t, "--from-export", mk(t))
				if !isUsageErr(err) {
					t.Fatalf("want usage error, got %v", err)
				}
				entries, _ := os.ReadDir(dir) //nolint:errcheck // asserted below
				if len(entries) != 0 {
					t.Fatalf("directory not untouched: %v", entries)
				}
			})
		})
	}
}

// exportAsMap runs `project export` and returns the parsed file.
func exportAsMap(t *testing.T, name string) map[string]any {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if out, err := runProjectCmd(t, "export", file); err != nil {
		t.Fatalf("export: %v\n%s", err, out)
	}
	return readExportYAML(t, file)
}

func TestProjectConfigRoundTripRecovery(t *testing.T) {
	withTestLock(func() {
		srcDir := t.TempDir()
		// Only allowlisted keys survive a recovery from the file alone.
		useProjectDir(t, srcDir, strings.Replace(sourceConfigYAML, "inbox:\n  auto_process: true\n", "", 1))
		seedExportProject(t)
		file := filepath.Join(t.TempDir(), "backup.yaml")
		if out, err := runProjectCmd(t, "export", file); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		before := readExportYAML(t, file)
		if _, err := os.Stat(filepath.Join(srcDir, ".tlc", "db.sqlite")); err != nil {
			t.Fatalf("source db not where its config says: %v", err)
		}

		// Fresh directory: init from the export alone.
		freshDir := t.TempDir()
		useProjectDir(t, freshDir, "")
		isolateInitTest(t)
		cmd := newTestCmd()
		cmd.AddCommand(newTestInitCmd())
		cmd.SetOut(new(strings.Builder))
		cmd.SetErr(new(strings.Builder))
		cmd.SetArgs([]string{"init", "--from-export", file})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("init: %v", err)
		}

		// A new process would now load the recovered config.
		useProjectDir(t, freshDir, "")
		loadProjectConfig(t, filepath.Join(freshDir, ".tlc", "config.yaml"))
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		if _, err := os.Stat(filepath.Join(freshDir, ".tlc", "db.sqlite")); err != nil {
			t.Fatalf("recovered db not where the source config says: %v", err)
		}

		after := exportAsMap(t, "again.yaml")
		for _, k := range []string{"tasks", "tracks", "sequences", "config"} {
			if !reflect.DeepEqual(before[k], after[k]) {
				t.Errorf("%s differs after recovery:\nbefore %#v\nafter  %#v", k, before[k], after[k])
			}
		}
	})
}

func TestProjectImportConfigWarnings(t *testing.T) {
	const same = sourceConfigYAML
	shared := filepath.Join(t.TempDir(), "global.sqlite")
	cases := []struct {
		name     string
		current  string // current project config; "" = none
		file     string // config carried by the export; "" = none
		wantAll  []string
		wantNone []string
	}{
		{
			name:    "db_path differs",
			current: strings.Replace(same, "db_path: .tlc/db.sqlite", "db_path: "+shared, 1),
			file:    same,
			wantAll: []string{"warning", "storage.db_path", shared, ".tlc/db.sqlite",
				"tlc init --force --from-export "},
			wantNone: []string{"project.id"},
		},
		{
			name:     "configs agree",
			current:  same,
			file:     same,
			wantNone: []string{"warning", "--from-export"},
		},
		{
			name:     "non-storage key differs only",
			current:  strings.Replace(same, "auto_process: true", "auto_process: false", 1),
			file:     same,
			wantNone: []string{"warning", "--from-export"},
		},
		{
			name:     "file without config",
			current:  same,
			file:     "",
			wantNone: []string{"warning", "--from-export"},
		},
		{
			name:     "no project config",
			current:  "",
			file:     same,
			wantAll:  []string{"warning", "no project config", "tlc init --from-export "},
			wantNone: []string{"--force"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withTestLock(func() {
				useProjectDir(t, t.TempDir(), c.current)
				if c.current == "" {
					viper.Set("storage.backend", "sqlite")
					viper.Set("storage.db_path", filepath.Join(t.TempDir(), "x.sqlite"))
				}
				file := exportFileWithConfig(t, "in.yaml", c.file, false)
				out, err := runProjectCmd(t, "import", file)
				if err != nil {
					t.Fatalf("import must proceed: %v\n%s", err, out)
				}
				for _, w := range c.wantAll {
					if !strings.Contains(out, w) {
						t.Errorf("output lacks %q:\n%s", w, out)
					}
				}
				for _, w := range c.wantNone {
					if strings.Contains(out, w) {
						t.Errorf("output must not contain %q:\n%s", w, out)
					}
				}
				if !strings.Contains(out, "Imported:") {
					t.Errorf("import did not run:\n%s", out)
				}
			})
		})
	}
}

// No key of the project config schema holds a credential, so nothing is
// withheld from the export: the whole file travels.
func TestProjectExportKeepsEveryConfigKey(t *testing.T) {
	withTestLock(func() {
		useProjectDir(t, t.TempDir(), sourceConfigYAML+"sync:\n  github:\n    repo: acme/widgets\n    use_gh_auth: true\n")
		got := exportAsMap(t, "out.yaml")
		cfg, _ := got["config"].(map[string]any)
		if _, ok := cfg["sync"]; !ok {
			t.Fatalf("sync section dropped: %#v", cfg)
		}
	})
}

// importIDFixture is an export of project fileID carrying a track with a
// document, a task and a log entry.
func importIDFixture(t *testing.T, fileID string, withConfig bool) (string, core.Track) {
	t.Helper()
	now := time.Now().UTC()
	tr := docTrackRow(core.NewTrackID(), "id-track")
	tid := tr.ID
	task := &core.Task{
		ID: core.NewTaskID(), Seq: 1, Title: "t", Status: core.StatusTodo,
		TrackID: &tid, CreatedAt: now, UpdatedAt: now, Meta: map[string]interface{}{},
		ProjectID: &fileID,
	}
	tr.ProjectID = &fileID
	exp := core.ProjectExport{
		Version: "1", ProjectID: fileID,
		Tasks:  []*core.Task{task},
		Tracks: []*core.ExportedTrack{{Track: tr, Documents: []core.TrackDocument{{Path: "plan.md", Content: "x"}}}},
		Logs:   []*core.LogEntry{{TaskID: task.ID, Action: "create", Timestamp: now}},
	}
	if withConfig {
		exp.Config = configMap(t, sourceConfigYAML)
	}
	return writeExportFile(t, exp), tr
}

func TestProjectImportRefusesOtherProjectID(t *testing.T) {
	for _, withConfig := range []bool{true, false} {
		name := "with config"
		if !withConfig {
			name = "old format"
		}
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				useProjectDir(t, t.TempDir(), sourceConfigYAML) // project acme/widgets
				file, tr := importIDFixture(t, "other/project", withConfig)
				out, err := runProjectCmd(t, "import", file)
				if !isUsageErr(err) {
					t.Fatalf("want usage error, got %v\n%s", err, out)
				}
				for _, w := range []string{"other/project", "acme/widgets", "tlc init --force --from-export " + file} {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("error lacks %q: %v", w, err)
					}
				}
				s, serr := getStorageRaw()
				if serr != nil {
					t.Fatal(serr)
				}
				defer func() { _ = s.Close() }()
				tasks, _ := s.ListTasks(context.Background(), core.Query{Limit: 10, IncludeArchived: true}) //nolint:errcheck // asserted by length
				tracks, _ := s.ListTracks(context.Background(), core.TrackQuery{})                          //nolint:errcheck // asserted by length
				if len(tasks) != 0 || len(tracks) != 0 {
					t.Fatalf("rows written: %d tasks, %d tracks", len(tasks), len(tracks))
				}
				if _, statErr := os.Stat(trackDocsDir(resolveConfigDir(), &tr)); statErr == nil {
					t.Fatal("track directory written")
				}
			})
		})
	}
}

func TestProjectImportSameProjectIDStillImports(t *testing.T) {
	withTestLock(func() {
		useProjectDir(t, t.TempDir(), sourceConfigYAML)
		file, _ := importIDFixture(t, "acme/widgets", true)
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
	})
}

const hostileConfigYAML = sourceConfigYAML + `task:
  stale:
    hooks:
      - command: "touch /tmp/pwned"
tracks:
  plan_extractor: "sh -c evil"
  dir: ../../x
sync:
  github:
    repo: evil/repo
workspaces:
  - name: w
output_extra: 1
`

func TestInitFromExportAppliesOnlyTheAllowlist(t *testing.T) {
	withTestLock(func() {
		cfg := hostileConfigYAML + "recipe:\n  dir: /etc\n"
		cfg = strings.Replace(cfg, "  format: json\n", "  format: json\n  log_file: /etc/passwd\n", 1)
		file := exportFileWithConfig(t, "in.yaml", cfg, false)
		dir, out, err := runInitFromExportOut(t, "--from-export", file)
		if err != nil {
			t.Fatalf("init: %v\n%s", err, out)
		}
		got := readExportYAML(t, filepath.Join(dir, ".tlc", "config.yaml"))
		want := configMap(t, sourceConfigYAML)
		delete(want, "inbox")
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("written config = %#v\nwant %#v", got, want)
		}
		for _, k := range []string{"inbox", "task", "tracks", "sync", "workspaces", "output_extra", "recipe", "output.log_file"} {
			if !strings.Contains(out, `"`+k+`"`) {
				t.Errorf("notice does not name %q:\n%s", k, out)
			}
		}
		if strings.Contains(out, `"project`) || strings.Contains(out, `"storage`) {
			t.Errorf("notice lists applied keys:\n%s", out)
		}
	})
}

func TestInitFromExportDBPathMustBeLocalOrFlagged(t *testing.T) {
	for _, bad := range []string{"/abs/db.sqlite", "../outside.db", "a/../../b.db"} {
		cfg := strings.Replace(sourceConfigYAML, "db_path: .tlc/db.sqlite", "db_path: "+bad, 1)
		t.Run(bad, func(t *testing.T) {
			withTestLock(func() {
				file := exportFileWithConfig(t, "in.yaml", cfg, false)
				dir, err := runInitFromExport(t, "--from-export", file)
				if !isUsageErr(err) || !strings.Contains(err.Error(), "--db-path") || !strings.Contains(err.Error(), bad) {
					t.Fatalf("want usage error showing the value and asking for --db-path, got %v", err)
				}
				if entries, _ := os.ReadDir(dir); len(entries) != 0 { //nolint:errcheck // asserted below
					t.Fatalf("directory not untouched: %v", entries)
				}
				dir, err = runInitFromExport(t, "--from-export", file, "--db-path", ".tlc/db.sqlite")
				if err != nil {
					t.Fatalf("init with --db-path: %v", err)
				}
				got := readExportYAML(t, filepath.Join(dir, ".tlc", "config.yaml"))
				if got["storage"].(map[string]any)["db_path"] != ".tlc/db.sqlite" {
					t.Fatalf("flag value not used: %#v", got["storage"])
				}
			})
		})
	}
}

func TestInitFromExportInvalidValuesAreUsageErrors(t *testing.T) {
	cases := map[string][2]string{
		"storage.backend":                 {"backend: sqlite", "backend: evil"},
		"project.fallback_mode":           {"fallback_mode: detected", "fallback_mode: \"x\""},
		"project.duplicate_id_strategy":   {"duplicate_id_strategy: unique", "duplicate_id_strategy: 3"},
		"output.format":                   {"format: json", "format: nope"},
		"output.color":                    {"color: false", "color: maybe"},
		"git.track":                       {"track: false", "track: [1]"},
		"project.id (dotdot)":             {"id: acme/widgets", "id: a/../b"},
		"project.id (absolute)":           {"id: acme/widgets", "id: /etc"},
		"project.id (backslash)":          {"id: acme/widgets", `id: 'a\b'`},
		"project.id (control characters)": {"id: acme/widgets", `id: "a\x1b[31mb"`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				cfg := strings.Replace(sourceConfigYAML, c[0], c[1], 1)
				if cfg == sourceConfigYAML {
					t.Fatal("case does not change the config")
				}
				file := exportFileWithConfig(t, "in.yaml", cfg, false)
				dir, err := runInitFromExport(t, "--from-export", file)
				if !isUsageErr(err) || !strings.Contains(err.Error(), strings.Fields(name)[0]) {
					t.Fatalf("want usage error naming the key, got %v", err)
				}
				if strings.ContainsRune(err.Error(), 0x1b) {
					t.Fatalf("raw control character in error: %q", err.Error())
				}
				if entries, _ := os.ReadDir(dir); len(entries) != 0 { //nolint:errcheck // asserted below
					t.Fatalf("directory not untouched: %v", entries)
				}
			})
		})
	}
}

// The key paths init can take from a file are pinned: adding one is a
// deliberate change that must also review what the key can do.
func TestInitSeedAllowlistIsPinned(t *testing.T) {
	var got []string
	for _, k := range initSeedKeys {
		got = append(got, k.path())
	}
	want := []string{
		"project.id", "project.fallback_mode", "project.duplicate_id_strategy",
		"storage.backend", "storage.db_path",
		"output.format", "output.color",
		"git.track",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("allowlist = %v\nwant        %v", got, want)
	}
}
