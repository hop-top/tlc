package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
	"hop.top/tlc/internal/uri"
)

// The projects registry is global: one database per user, whatever
// storage.db_path the current project keeps its tasks in. A project's own
// database holds tasks only. Every reader and writer of the projects
// table reaches it through the handle below, so a project with an in-repo
// database resolves, lists and registers projects exactly as one that
// shares the global database does.

// registryWarnOut receives registry warnings.
var registryWarnOut io.Writer = os.Stderr

// openGlobalRegistry opens the global registry database on its own, for commands
// that never touch a task database (the caller closes it), and, creating it
// when absent. Its location follows registryDBPath: the
// TLC_STORAGE_DB_PATH override, the user-level config, then the per-user
// data directory.
func openGlobalRegistry() (*storage.SQLiteStorage, error) {
	dbPath := registryDBPath()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		return nil, fmt.Errorf("failed to create registry directory: %w", err)
	}
	s, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		return nil, fmt.Errorf("cannot open project registry at %s: %w", dbPath, err)
	}
	return s, nil
}

// sameDatabase reports whether two paths name one database file.
func sameDatabase(a, b string) bool {
	return dbKey(a) == dbKey(b)
}

// attachRegistry routes s's project-registry access to the global
// registry. When s is the global database it stays its own registry.
func attachRegistry(s *storage.SQLiteStorage) {
	s.SetRegistryOpener(func() (*storage.SQLiteStorage, error) {
		if sameDatabase(s.Path(), registryDBPath()) {
			return s, nil
		}
		reg, err := openGlobalRegistry()
		if err != nil {
			return nil, err
		}
		warnStrayProjectRows(context.Background(), s, reg)
		return reg, nil
	})
}

// strayProjectRows lists the projects rows a task database holds that the
// registry lacks (missing) or records with another database (conflicting).
// Rows the registry already agrees with are not stray.
func strayProjectRows(ctx context.Context, local, reg *storage.SQLiteStorage) (missing, conflicting []string) {
	rows, err := local.ListAllProjects(ctx)
	if err != nil || len(rows) == 0 {
		return nil, nil
	}
	global, err := reg.ListAllProjects(ctx)
	if err != nil {
		return nil, nil
	}
	byID := make(map[string]core.RegisteredProject, len(global))
	for _, g := range global {
		byID[g.ProjectID] = g
	}
	for _, r := range rows {
		g, ok := byID[r.ProjectID]
		switch {
		case !ok:
			missing = append(missing, r.ProjectID)
		case !sameDatabase(g.DBPath, r.DBPath):
			conflicting = append(conflicting, r.ProjectID)
		}
	}
	sort.Strings(missing)
	sort.Strings(conflicting)
	return missing, conflicting
}

// warnStrayProjectRows reports, without merging, projects rows left in a
// task database from before the registry became global. They are not
// read; the registry decides.
func warnStrayProjectRows(ctx context.Context, local, reg *storage.SQLiteStorage) {
	missing, conflicting := strayProjectRows(ctx, local, reg)
	if len(missing) == 0 && len(conflicting) == 0 {
		return
	}
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "not in the registry: "+strings.Join(missing, ", "))
	}
	if len(conflicting) > 0 {
		parts = append(parts, "disagreeing with the registry: "+strings.Join(conflicting, ", "))
	}
	// stderr, not the log: the default log sink is a file, and a user who
	// sees a link fail to resolve must see this next to the error.
	_, _ = fmt.Fprintf(registryWarnOut,
		"warning: %s holds projects rows that are ignored (%s); the registry is %s. "+
			"Compare with 'tlc project list' and add what is missing with 'tlc project register' or 'tlc project update'\n",
		local.Path(), strings.Join(parts, "; "), reg.Path())
}

// listRegisteredProjects lists the global registry's rows through s.
func listRegisteredProjects(ctx context.Context, s *storage.SQLiteStorage) ([]core.RegisteredProject, error) {
	reg, err := s.Registry()
	if err != nil {
		return nil, err //nolint:wrapcheck // Registry already names the registry
	}
	return reg.ListAllProjects(ctx) //nolint:wrapcheck // storage errors surface verbatim
}

// resolveRegisteredProject resolves a project reference (id, label or
// unique prefix) against the global registry through s.
func resolveRegisteredProject(ctx context.Context, s *storage.SQLiteStorage, ref string) (*core.RegisteredProject, error) {
	reg, err := s.Registry()
	if err != nil {
		return nil, err //nolint:wrapcheck // Registry already names the registry
	}
	return uri.ResolveProjectRef(ctx, reg, ref) //nolint:wrapcheck // typed not-found errors surface verbatim
}
