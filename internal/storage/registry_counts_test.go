package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"hop.top/tlc/internal/core"
)

func seedProjectTasks(t *testing.T, path, project string, n int) {
	t.Helper()
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() { _ = s.Close() }()
	for i := range n {
		pid := project
		task := &core.Task{
			ID: project + "-" + string(rune('a'+i)), Title: "t", Status: core.StatusTodo,
			ProjectID: &pid,
		}
		if project == "" {
			task.ProjectID = nil
		}
		if err := s.CreateTask(t.Context(), task); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
}

func TestTaskCountsByProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	seedProjectTasks(t, path, "org/a", 2)
	seedProjectTasks(t, path, "org/b", 1)

	got, err := TaskCountsByProject(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if got["org/a"] != 2 || got["org/b"] != 1 || len(got) != 2 {
		t.Errorf("counts = %v, want org/a:2 org/b:1", got)
	}
}

func TestTaskCountsByProject_MissingFileIsNotCreated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gone.sqlite")
	_, err := TaskCountsByProject(t.Context(), path)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want os.ErrNotExist", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Errorf("auditing a missing path created it (stat err: %v)", statErr)
	}
}

func TestTaskCountsByProject_EmptyFileHoldsNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.sqlite")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := TaskCountsByProject(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("counts = %v, want none", got)
	}
}
