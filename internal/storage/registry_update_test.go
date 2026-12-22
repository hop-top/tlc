package storage

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestUpdateProject(t *testing.T) {
	s, err := NewSQLiteStorage(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	ctx := t.Context()
	if err := s.RegisterProject(ctx, "org/a", "/old", "space", "A"); err != nil {
		t.Fatal(err)
	}
	newPath := "/new"
	if err := s.UpdateProject(ctx, "org/a", ProjectUpdate{DBPath: &newPath}); err != nil {
		t.Fatal(err)
	}
	p, err := s.LookupProject(ctx, "org/a")
	if err != nil || p == nil {
		t.Fatalf("lookup: %v %v", p, err)
	}
	if p.DBPath != "/new" || p.SpaceURI != "space" || p.Label != "A" {
		t.Errorf("row = %+v, want only db_path changed", p)
	}
	if err := s.UpdateProject(ctx, "org/none", ProjectUpdate{DBPath: &newPath}); !errors.Is(err, ErrProjectNotRegistered) {
		t.Errorf("missing row err = %v, want ErrProjectNotRegistered", err)
	}
}
