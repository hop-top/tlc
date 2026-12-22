package storage

import (
	"fmt"
	"sync"
)

// registryLink ties a task database to the database holding the global
// projects registry. The zero value means "this database is its own
// registry", which is what a database opened without an opener is.
type registryLink struct {
	mu     sync.Mutex
	open   func() (*SQLiteStorage, error)
	opened *SQLiteStorage
	err    error
	done   bool
}

// SetRegistryOpener installs the function that opens the global projects
// registry on first use. The opener may return s itself when the task
// database already is the registry.
func (s *SQLiteStorage) SetRegistryOpener(open func() (*SQLiteStorage, error)) {
	s.registry.mu.Lock()
	defer s.registry.mu.Unlock()
	s.registry.open = open
	s.registry.opened = nil
	s.registry.err = nil
	s.registry.done = false
}

// Registry returns the storage holding the projects table. Every read
// and write of that table goes through it: a project keeping its tasks
// in a database of its own still resolves, lists and registers projects
// in the one global registry. Without an opener it returns s.
//
// The returned handle is owned by s and closed with it; callers must not
// close it.
func (s *SQLiteStorage) Registry() (*SQLiteStorage, error) {
	r := &s.registry
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.open == nil {
		return s, nil
	}
	if !r.done {
		r.opened, r.err = r.open()
		r.done = true
		if r.err != nil {
			r.err = fmt.Errorf("open project registry: %w", r.err)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	return r.opened, nil
}

// closeRegistry releases the registry handle when it is a database other
// than s.
func (s *SQLiteStorage) closeRegistry() {
	r := &s.registry
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.opened != nil && r.opened != s {
		_ = r.opened.Close()
	}
	r.opened, r.done = nil, false
}
