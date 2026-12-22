package storage

import (
	"path/filepath"
	"testing"
)

func TestRegistry_DefaultsToItself(t *testing.T) {
	s, err := NewSQLiteStorage(filepath.Join(t.TempDir(), "a.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.Registry()
	if err != nil || got != s {
		t.Fatalf("Registry() = %p, %v; want the storage itself", got, err)
	}
}

func TestRegistry_OpenerRunsOnceAndIsClosedWithOwner(t *testing.T) {
	dir := t.TempDir()
	local, err := NewSQLiteStorage(filepath.Join(dir, "local.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	var reg *SQLiteStorage
	local.SetRegistryOpener(func() (*SQLiteStorage, error) {
		calls++
		reg, err = NewSQLiteStorage(filepath.Join(dir, "global.sqlite"))
		return reg, err
	})
	a, err := local.Registry()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := local.Registry()
	if a != b || a == local || calls != 1 {
		t.Fatalf("want one distinct cached registry, got calls=%d same=%v self=%v", calls, a == b, a == local)
	}
	if err := local.Close(); err != nil {
		t.Fatal(err)
	}
	if err := reg.db.PingContext(t.Context()); err == nil {
		t.Error("registry handle still open after the owner closed")
	}
}
