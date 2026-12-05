package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

const (
	moveProjA = "acme/a"
	moveProjB = "acme/b"
	moveProjC = "acme/c"
)

// moveFixture is a registry (the local DB, holding project a) plus
// sibling databases for projects b and c.
type moveFixture struct {
	ctx        context.Context
	local      *storage.SQLiteStorage
	b, c       *storage.SQLiteStorage
	bPath      string
	cPath      string
	journalDir string
}

var (
	moveTemplateOnce  sync.Once
	moveTemplateBytes []byte
	moveTemplateErr   error
)

// moveTemplateDB returns a fully migrated, empty database file. Migrating
// a fresh database costs seconds under -race and every fixture needs
// three, so it is done once and the bytes copied.
func moveTemplateDB(t *testing.T) []byte {
	t.Helper()
	moveTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "tlc-move-template-*")
		if err != nil {
			moveTemplateErr = err
			return
		}
		defer func() { _ = os.RemoveAll(dir) }()
		p := filepath.Join(dir, "template.sqlite")
		s, err := storage.NewSQLiteStorage(p)
		if err != nil {
			moveTemplateErr = err
			return
		}
		if err := s.Close(); err != nil {
			moveTemplateErr = err
			return
		}
		if fi, err := os.Stat(p + "-wal"); err == nil && fi.Size() > 0 {
			moveTemplateErr = fmt.Errorf("template database left a non-empty WAL")
			return
		}
		moveTemplateBytes, moveTemplateErr = os.ReadFile(p)
	})
	if moveTemplateErr != nil {
		t.Fatalf("migrated template database: %v", moveTemplateErr)
	}
	return moveTemplateBytes
}

// seedMigratedDB writes an already-migrated empty database at path.
func seedMigratedDB(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, moveTemplateDB(t), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newMoveFixture(t *testing.T) *moveFixture {
	t.Helper()
	ctx, cleanup := setupTestDir(t)
	defer cleanup()
	seedMigratedDB(t, viper.GetString("storage.db_path"))
	local, err := getStorageRaw()
	if err != nil {
		t.Fatalf("getStorageRaw: %v", err)
	}
	t.Cleanup(func() { _ = local.Close() })

	jd := t.TempDir()
	prevDir := moveJournalDir
	moveJournalDir = func() string { return jd }
	prevHook := moveStepHook
	t.Cleanup(func() { moveJournalDir = prevDir; moveStepHook = prevHook })

	f := &moveFixture{ctx: ctx, local: local, journalDir: jd}
	open := func(name string) (*storage.SQLiteStorage, string) {
		p := filepath.Join(t.TempDir(), name+".sqlite")
		seedMigratedDB(t, p)
		s, err := storage.NewSQLiteStorage(p)
		if err != nil {
			t.Fatalf("open %s: %v", name, err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s, p
	}
	f.b, f.bPath = open("b")
	f.c, f.cPath = open("c")
	for _, r := range []struct{ id, path, label string }{
		{moveProjA, local.Path(), "a"},
		{moveProjB, f.bPath, "b"},
		{moveProjC, f.cPath, "c"},
	} {
		if err := local.RegisterProject(ctx, r.id, r.path, "", r.label); err != nil {
			t.Fatalf("RegisterProject %s: %v", r.id, err)
		}
	}
	return f
}

func (f *moveFixture) add(t *testing.T, s *storage.SQLiteStorage, project, id string, blockedBy ...string) {
	t.Helper()
	task := &core.Task{
		ID: id, Title: "title " + id, Status: core.StatusTodo, ProjectID: &project,
		Tags: []string{"x"}, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	task.SetBlockedBy(blockedBy)
	if err := s.CreateTask(f.ctx, task); err != nil {
		t.Fatalf("CreateTask %s: %v", id, err)
	}
}

func (f *moveFixture) blockedBy(t *testing.T, s *storage.SQLiteStorage, id string) []string {
	t.Helper()
	task, err := s.GetTaskByIDAnyProject(f.ctx, id)
	if err != nil || task == nil {
		t.Fatalf("get %s: %v %v", id, task, err)
	}
	return task.BlockedBy()
}

func runMoveCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	// Flag state lives on the package-level command; start each run clean.
	TaskMoveCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	cmd := newTestCmd()
	cmd.AddCommand(TaskCmd)
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(append([]string{"task", "move"}, args...))
	err := cmd.Execute()
	return buf.String(), err
}

func wantRefs(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s blocked_by = %v, want %v", what, got, want)
	}
}

// TestTaskMove_CrossDB_RewritesEveryEdge is the guard for edge rewriting:
// outbound, inbound from source, target and a third project.
func TestTaskMove_CrossDB_RewritesEveryEdge(t *testing.T) {
	f := newMoveFixture(t)
	f.add(t, f.local, moveProjA, "task_x") // a-side blocker of M
	f.add(t, f.b, moveProjB, "task_y")     // b-side blocker of M
	f.add(t, f.local, moveProjA, "task_m", "task_x", moveProjB+"/task_y")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")        // inbound, source
	f.add(t, f.b, moveProjB, "task_b1", moveProjA+"/task_m") // inbound, target
	f.add(t, f.c, moveProjC, "task_c1", moveProjA+"/task_m") // inbound, third

	out, err := runMoveCmd(t, "task_m", "--to", moveProjB)
	if err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}

	if got, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m"); got != nil {
		t.Fatal("source row still present")
	}
	moved, err := f.b.GetTaskByIDAnyProject(f.ctx, "task_m")
	if err != nil || moved == nil {
		t.Fatalf("moved task missing in target: %v", err)
	}
	if taskProject(moved) != moveProjB || moved.Seq != 3 {
		t.Fatalf("moved project/seq = %q/%d, want %q/3", taskProject(moved), moved.Seq, moveProjB)
	}
	if moved.Title != "title task_m" || !reflect.DeepEqual(moved.Tags, []string{"x"}) {
		t.Fatalf("fields not carried: %+v", moved)
	}
	wantRefs(t, "moved", moved.BlockedBy(), []string{moveProjA + "/task_x", "task_y"})
	wantRefs(t, "source holder", f.blockedBy(t, f.local, "task_a1"), []string{moveProjB + "/task_m"})
	wantRefs(t, "target holder", f.blockedBy(t, f.b, "task_b1"), []string{"task_m"})
	wantRefs(t, "third holder", f.blockedBy(t, f.c, "task_c1"), []string{moveProjB + "/task_m"})

	logs, err := f.b.TaskLogsRaw(f.ctx, moveProjB, "task_m")
	if err != nil || len(logs) == 0 {
		t.Fatalf("logs not carried: %v %v", logs, err)
	}
}

func TestTaskMove_SameDB_RewritesEveryEdge(t *testing.T) {
	f := newMoveFixture(t)
	// Project b shares the local database.
	if err := f.local.RegisterProject(f.ctx, moveProjB, f.local.Path(), "", "b"); err != nil {
		t.Fatal(err)
	}
	f.add(t, f.local, moveProjB, "task_y")
	f.add(t, f.local, moveProjA, "task_m", moveProjB+"/task_y")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")
	f.add(t, f.local, moveProjB, "task_b1", moveProjA+"/task_m")
	f.add(t, f.c, moveProjC, "task_c1", moveProjA+"/task_m")

	if out, err := runMoveCmd(t, "task_m", "--to", moveProjB); err != nil {
		t.Fatalf("move: %v\n%s", err, out)
	}
	moved, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m")
	if moved == nil || taskProject(moved) != moveProjB || moved.Seq != 3 {
		t.Fatalf("moved = %+v", moved)
	}
	wantRefs(t, "moved", moved.BlockedBy(), []string{"task_y"})
	wantRefs(t, "old-project holder", f.blockedBy(t, f.local, "task_a1"), []string{moveProjB + "/task_m"})
	wantRefs(t, "new-project holder", f.blockedBy(t, f.local, "task_b1"), []string{"task_m"})
	wantRefs(t, "third holder", f.blockedBy(t, f.c, "task_c1"), []string{moveProjB + "/task_m"})
}

func TestTaskMove_UnrewritableEdge_WritesNothing(t *testing.T) {
	f := newMoveFixture(t)
	f.add(t, f.local, moveProjA, "task_m", "task_ghost")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")

	out, err := runMoveCmd(t, "task_m", "--to", moveProjB)
	if err == nil || !strings.Contains(err.Error(), "task_ghost") {
		t.Fatalf("want error naming task_ghost, got %v\n%s", err, out)
	}
	if got, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m"); got == nil {
		t.Fatal("source row removed despite failure")
	}
	if got, _ := f.b.GetTaskByIDAnyProject(f.ctx, "task_m"); got != nil {
		t.Fatal("target row written despite failure")
	}
	wantRefs(t, "holder", f.blockedBy(t, f.local, "task_a1"), []string{"task_m"})
}

func TestTaskMove_DryRunPlan_ListsEdgesWritesNothing(t *testing.T) {
	f := newMoveFixture(t)
	f.add(t, f.local, moveProjA, "task_m")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")
	f.add(t, f.b, moveProjB, "task_b0")

	dst, _ := f.local.LookupProject(f.ctx, moveProjB)
	pool := newDBPool(f.local)
	defer pool.close()
	plan, err := planTaskMove(f.ctx, f.local, pool, f.local.Path(), "task_m", dst)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	rec := plan.record
	if rec.OldRef != moveProjA+"/T-0001" || rec.NewRef != moveProjB+"/T-0002" {
		t.Fatalf("refs = %q -> %q", rec.OldRef, rec.NewRef)
	}
	if len(rec.Edges) != 1 || rec.Edges[0].New != moveProjB+"/task_m" {
		t.Fatalf("edges = %+v", rec.Edges)
	}
	if got, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m"); got == nil {
		t.Fatal("plan removed source")
	}
	wantRefs(t, "holder", f.blockedBy(t, f.local, "task_a1"), []string{"task_m"})
}

func TestTaskMove_TrackAbsentInTarget_DropsWithWarning(t *testing.T) {
	f := newMoveFixture(t)
	f.add(t, f.local, moveProjA, "task_m")
	m, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m")
	track := "track_missing"
	m.TrackID = &track
	if err := f.local.UpdateTask(f.ctx, m); err != nil {
		t.Fatal(err)
	}
	dst, _ := f.local.LookupProject(f.ctx, moveProjB)
	pool := newDBPool(f.local)
	defer pool.close()
	plan, err := planTaskMove(f.ctx, f.local, pool, f.local.Path(), "task_m", dst)
	if err != nil {
		t.Fatal(err)
	}
	if plan.moved.TrackID != nil || len(plan.record.Warnings) != 1 {
		t.Fatalf("track %v warnings %v", plan.moved.TrackID, plan.record.Warnings)
	}
}
