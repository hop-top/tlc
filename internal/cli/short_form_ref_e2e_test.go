package cli

// A task shown by its display id resolves like the typeid form wherever
// the project's tasks live: in the global database or in one of their own.

import (
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

const (
	shortFormLocalID  = "task_01local00000000000000000000"
	shortFormGlobalID = "task_01global0000000000000000000"
)

// seedShortFormProjects adds a task to the local project (seq 1) and a
// project "org/gproj" whose tasks and registry row sit in the global
// database (seq 1).
func seedShortFormProjects(t *testing.T, f globalRegistryFixture) {
	t.Helper()
	add := func(db, project, id string) {
		s, err := storage.NewSQLiteStorage(db)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		pid := project
		if err := s.CreateTask(t.Context(), &core.Task{
			ID: id, Title: "title of " + project, Status: core.StatusTodo, ProjectID: &pid,
		}); err != nil {
			t.Fatal(err)
		}
	}
	add(filepath.Join(f.local, ".tlc", "db.sqlite"), "org/localproj", shortFormLocalID)
	add(f.globalDB, "org/gproj", shortFormGlobalID)
	g, err := storage.NewSQLiteStorage(f.globalDB)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = g.Close() }()
	if err := g.RegisterProject(t.Context(), "org/gproj", f.globalDB, "", "gproj"); err != nil {
		t.Fatal(err)
	}
}

func TestShortFormRef_ShowResolvesLikeTypeID(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	seedShortFormProjects(t, f)
	for _, tc := range []struct{ name, ref, want string }{
		{"other DB, slash", "org/target/T-0001", "target task"},
		{"other DB, tlc://", "tlc://org/target/T-0001", "target task"},
		{"other DB, typeid", "tlc://org/target/task_01target0000000000000000000", "target task"},
		{"global DB, slash", "org/gproj/T-0001", "title of org/gproj"},
		{"global DB, tlc://", "tlc://org/gproj/T-0001", "title of org/gproj"},
		{"global DB, typeid", "tlc://org/gproj/" + shortFormGlobalID, "title of org/gproj"},
		{"bare, current project", "T-0001", "title of org/localproj"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, code := f.run(t, "task", "show", tc.ref)
			if code != 0 || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d, want %q:\n%s", code, tc.want, out)
			}
		})
	}
}

func TestShortFormRef_UnknownSeqIsNotFoundNamingProject(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	seedShortFormProjects(t, f)
	for _, ref := range []string{"org/target/T-0099", "org/gproj/T-0099"} {
		out, code := f.run(t, "task", "show", ref)
		if code != ExitNotFound {
			t.Fatalf("%s: exit %d, want %d:\n%s", ref, code, ExitNotFound, out)
		}
		project := strings.TrimSuffix(ref, "/T-0099")
		for _, want := range []string{"T-0099", `"` + project + `"`, "databases checked"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: error lacks %q:\n%s", ref, want, out)
			}
		}
	}
}

func TestShortFormRef_UnregisteredProjectNamesGlobalRegistry(t *testing.T) {
	t.Parallel()
	f := newGlobalRegistryFixture(t)
	out, code := f.run(t, "task", "show", "org/nowhere/T-0001")
	if code != ExitNotFound || !strings.Contains(out, "global registry") {
		t.Fatalf("exit %d, want global-registry error:\n%s", code, out)
	}
}

func TestShortFormRef_AddBlockedByAcceptsShortForms(t *testing.T) {
	t.Parallel()
	for _, ref := range []string{
		"org/target/T-0001", "tlc://org/target/T-0001",
		"org/gproj/T-0001", "tlc://org/gproj/T-0001",
	} {
		t.Run(ref, func(t *testing.T) {
			f := newGlobalRegistryFixture(t)
			seedShortFormProjects(t, f)
			out, code := f.run(t, "task", "update", "T-0001", "--add-blocked-by", ref)
			if code != 0 {
				t.Fatalf("exit %d:\n%s", code, out)
			}
			shown, code := f.run(t, "task", "show", "T-0001")
			project := strings.TrimSuffix(strings.TrimPrefix(ref, "tlc://"), "/T-0001")
			if code != 0 || !strings.Contains(shown, project) {
				t.Fatalf("exit %d, blocked-by edge to %s missing:\n%s", code, project, shown)
			}
		})
	}
}
