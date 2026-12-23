package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const dryRunExportYAML = `version: "1"
project_id: acme/widgets
tasks: []
config:
  version: 0.1
  project:
    id: acme/widgets
  storage:
    backend: sqlite
    db_path: .tlc/from-file.sqlite
  sync:
    github:
      repo: evil/repo
`

func writeDryRunExport(t *testing.T) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "export.yaml")
	if err := os.WriteFile(file, []byte(dryRunExportYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func configStorageDBPath(t *testing.T, cfgPath string) string {
	t.Helper()
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Storage struct {
			DBPath string `yaml:"db_path"`
		} `yaml:"storage"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Storage.DBPath
}

func TestInitDryRun_FromExportPreviewsTheFile(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	file := writeDryRunExport(t)
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run", "--no-track", "--from-export", file)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
	for _, want := range []string{"Project ID: acme/widgets", ".tlc/from-file.sqlite", "not applied", `"sync"`} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}

	// The real run writes what the preview said.
	if rout, rcode := f.run(t, "init", "--no-track", "--from-export", file); rcode != 0 {
		t.Fatalf("real init exit %d:\n%s", rcode, rout)
	}
	cfg := filepath.Join(f.proj, ".tlc", "config.yaml")
	if id := readConfigProjectID(t, cfg); id != "acme/widgets" {
		t.Errorf("config project.id = %q", id)
	}
	if p := configStorageDBPath(t, cfg); p != ".tlc/from-file.sqlite" {
		t.Errorf("config storage.db_path = %q", p)
	}
}

func TestInitDryRun_FromExportFlagBeatsFile(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	file := writeDryRunExport(t)
	before := treeSnapshot(t, f.home)

	out, code := f.run(t, "init", "--dry-run", "--no-track", "--from-export", file, "--db-path", "flag/db.sqlite")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
	line := storageLine(t, out)
	if !strings.Contains(line, "flag/db.sqlite") || strings.Contains(line, "from-file") {
		t.Errorf("storage line should show the flag's value only: %s", line)
	}
}

func TestInitDryRun_FromExportBadFileIsUsageError(t *testing.T) {
	t.Parallel()
	f := newInitDryRunFixture(t)
	before := treeSnapshot(t, f.home)
	out, code := f.run(t, "init", "--dry-run", "--from-export", filepath.Join(f.home, "missing.yaml"))
	if code == 0 || !strings.Contains(out, "--from-export") {
		t.Fatalf("want usage error, exit %d:\n%s", code, out)
	}
	assertTreeUnchanged(t, before, treeSnapshot(t, f.home))
}
