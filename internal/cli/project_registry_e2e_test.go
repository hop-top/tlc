package cli

// Registry row management: `project register`, `update`, `rm`. Each
// test runs the real binary against a private HOME and a pinned registry
// database, so no real registry is read or written.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

type registryFixture struct {
	bin, home, regDB string
	env              []string
}

func newRegistryFixture(t *testing.T) registryFixture {
	t.Helper()
	home := t.TempDir()
	regDB := filepath.Join(home, "registry", "db.sqlite")
	if err := os.MkdirAll(filepath.Dir(regDB), 0o750); err != nil {
		t.Fatal(err)
	}
	return registryFixture{bin: buildTLCBinary(t), home: home, regDB: regDB, env: e2eEnv(t, home, regDB)}
}

func (f registryFixture) run(t *testing.T, args ...string) (string, int) {
	t.Helper()
	return runTLC(t, f.bin, f.home, f.env, args...)
}

func (f registryFixture) row(t *testing.T, id string) *core.RegisteredProject {
	t.Helper()
	s, err := storage.NewSQLiteStorage(f.regDB)
	if err != nil {
		t.Fatalf("open registry: %v", err)
	}
	defer func() { _ = s.Close() }()
	p, err := s.LookupProject(t.Context(), id)
	if err != nil {
		t.Fatalf("lookup %s: %v", id, err)
	}
	return p
}

func (f registryFixture) seedRow(t *testing.T, id, dbPath string) {
	t.Helper()
	s, err := storage.NewSQLiteStorage(f.regDB)
	if err != nil {
		t.Fatalf("open registry: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.RegisterProject(t.Context(), id, dbPath, "", inferLabel(id)); err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
}

func TestProjectRegister(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	db := filepath.Join(f.home, "proj", ".tlc", "db.sqlite")

	out, code := f.run(t, "project", "register", "org/alpha", "--db-path", db, "--space-uri", "/w/org")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	row := f.row(t, "org/alpha")
	if row == nil || row.DBPath != db || row.SpaceURI != "/w/org" || row.Label != "alpha" || row.Status != "active" {
		t.Fatalf("unexpected row: %+v", row)
	}

	// Second register of the same id is a conflict and leaves the row alone.
	out, code = f.run(t, "project", "register", "org/alpha", "--db-path", "/elsewhere/db.sqlite")
	if code != ExitConflict {
		t.Fatalf("duplicate register exit %d, want %d:\n%s", code, ExitConflict, out)
	}
	if got := f.row(t, "org/alpha"); got.DBPath != db {
		t.Errorf("duplicate register changed the row: %+v", got)
	}

	// --db-path is required.
	if out, code = f.run(t, "project", "register", "org/beta"); code == 0 {
		t.Fatalf("register without --db-path succeeded:\n%s", out)
	}
	if f.row(t, "org/beta") != nil {
		t.Error("row written without --db-path")
	}
}

func TestProjectRegister_DryRunWritesNothing(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	f.seedRow(t, "org/seed", "/x/db.sqlite")

	out, code := f.run(t, "project", "register", "org/alpha", "--db-path", "/a/db.sqlite", "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "org/alpha") || !strings.Contains(out, "/a/db.sqlite") {
		t.Errorf("dry run output does not describe the row:\n%s", out)
	}
	if f.row(t, "org/alpha") != nil {
		t.Error("dry run wrote the row")
	}
}

func TestProjectUpdate(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	f.seedRow(t, "org/alpha", "/old/db.sqlite")

	out, code := f.run(t, "project", "update", "org/alpha", "--db-path", "/new/db.sqlite", "--label", "Alpha")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	row := f.row(t, "org/alpha")
	if row.DBPath != "/new/db.sqlite" || row.Label != "Alpha" {
		t.Errorf("row not updated: %+v", row)
	}

	// Unset flags keep their stored values.
	if out, code = f.run(t, "project", "update", "org/alpha", "--space-uri", "/w/org"); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	row = f.row(t, "org/alpha")
	if row.DBPath != "/new/db.sqlite" || row.Label != "Alpha" || row.SpaceURI != "/w/org" {
		t.Errorf("partial update clobbered fields: %+v", row)
	}
}

func TestProjectUpdate_Errors(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	f.seedRow(t, "org/alpha", "/old/db.sqlite")

	if out, code := f.run(t, "project", "update", "org/ghost", "--label", "x"); code != ExitNotFound {
		t.Errorf("unknown project exit %d, want %d:\n%s", code, ExitNotFound, out)
	}
	if out, code := f.run(t, "project", "update", "org/alpha"); code == 0 {
		t.Errorf("update with no flags succeeded:\n%s", out)
	}
	if got := f.row(t, "org/alpha"); got.DBPath != "/old/db.sqlite" {
		t.Errorf("failed update changed the row: %+v", got)
	}
}

func TestProjectUpdate_DryRunWritesNothing(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	f.seedRow(t, "org/alpha", "/old/db.sqlite")

	out, code := f.run(t, "project", "update", "org/alpha", "--db-path", "/new/db.sqlite", "--dry-run", "--format", "json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var doc struct {
		Action string `json:"action"`
		DryRun bool   `json:"dry_run"`
		Before struct {
			DBPath string `json:"db_path"`
		} `json:"before"`
		After struct {
			DBPath string `json:"db_path"`
		} `json:"after"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &doc); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if !doc.DryRun || doc.Before.DBPath != "/old/db.sqlite" || doc.After.DBPath != "/new/db.sqlite" {
		t.Errorf("unexpected plan: %+v", doc)
	}
	if got := f.row(t, "org/alpha"); got.DBPath != "/old/db.sqlite" {
		t.Errorf("dry run changed the row: %+v", got)
	}
}

func TestProjectRm(t *testing.T) {
	t.Parallel()
	f := newRegistryFixture(t)
	f.seedRow(t, "org/alpha", "/a/db.sqlite")
	f.seedRow(t, "org/beta", "/b/db.sqlite")

	// Without --yes and without a terminal the row stays.
	if out, code := f.run(t, "project", "rm", "org/alpha"); code == 0 {
		t.Fatalf("rm without --yes succeeded:\n%s", out)
	}
	if f.row(t, "org/alpha") == nil {
		t.Fatal("rm without --yes removed the row")
	}

	if out, code := f.run(t, "project", "rm", "org/alpha", "--dry-run"); code != 0 {
		t.Fatalf("dry run exit %d:\n%s", code, out)
	}
	if f.row(t, "org/alpha") == nil {
		t.Fatal("dry run removed the row")
	}

	if out, code := f.run(t, "project", "rm", "org/alpha", "--yes"); code != 0 {
		t.Fatalf("rm --yes exit %d:\n%s", code, out)
	}
	if f.row(t, "org/alpha") != nil {
		t.Error("row still present after rm --yes")
	}
	if f.row(t, "org/beta") == nil {
		t.Error("rm removed an unrelated row")
	}
	if out, code := f.run(t, "project", "rm", "org/alpha", "--yes"); code != ExitNotFound {
		t.Errorf("rm of a missing row exit %d, want %d:\n%s", code, ExitNotFound, out)
	}
}
