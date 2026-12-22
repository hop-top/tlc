package uri

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"charm.land/log/v2"
	"gopkg.in/yaml.v3"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

// resolveInProject finds taskID in the project the registry row names.
//
// The row's database is tried first. When it does not hold the task, the
// project's own config (storage.db_path at the project root the row's
// path implies) says where its tasks live, and that database is tried
// next: a row that was written before the config named another database,
// or never re-pointed after it did, must not make a task that exists
// unreachable. A hit there is returned with a warning that the row is
// stale. When neither holds the task the error names every database
// checked and, when the row's database has no tasks for the project at
// all, says so and points at `tlc project repair`.
//
// A correct row never reads the config. The registry database is never
// searched on the project's behalf: a task id is only ever matched
// against the target project's id.
func (r *Resolver) resolveInProject(ctx context.Context, row *core.RegisteredProject, taskID string) (*ResolvedTask, error) {
	checked := []string{row.DBPath}

	res, err := r.lookupTaskIn(ctx, row.DBPath, row.ProjectID, taskID, true)
	if err != nil || res != nil {
		return res, err
	}

	if alt := configuredDBPath(row.DBPath); alt != "" && !sameFile(alt, row.DBPath) {
		checked = append(checked, alt)
		res, err = r.lookupTaskIn(ctx, alt, row.ProjectID, taskID, false)
		if err != nil {
			return nil, err
		}
		if res != nil {
			r.warnf("registry row for %q names %s, which does not hold its tasks; "+
				"found %s in its configured database %s; run 'tlc project repair'",
				row.ProjectID, row.DBPath, taskID, alt)
			return res, nil
		}
	}

	nf := &ErrTaskNotFound{ID: taskID, ProjectID: row.ProjectID, Checked: checked}
	if counts, cerr := storage.TaskCountsByProject(ctx, row.DBPath); cerr == nil && counts[row.ProjectID] == 0 {
		nf.RowDBEmpty = true
		nf.RowDBPath = row.DBPath
	} else if errors.Is(cerr, os.ErrNotExist) {
		nf.RowDBMissing = true
		nf.RowDBPath = row.DBPath
	}
	return nil, nf
}

// lookupTaskIn looks taskID up in the database at dbPath, scoped to
// projectID. With unscopedFallback it also accepts a row with no
// project_id, which databases that pre-date project stamping hold. A
// database file that does not exist holds nothing and is not created.
// The returned ResolvedTask owns its storage handle unless the resolver
// has a DBCache.
func (r *Resolver) lookupTaskIn(
	ctx context.Context, dbPath, projectID, taskID string, unscopedFallback bool,
) (*ResolvedTask, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil //nolint:nilnil // a missing database holds no task
		}
		return nil, fmt.Errorf("failed to stat project database %q: %w", dbPath, err)
	}
	cached := r.DBCache != nil
	var (
		db  *storage.SQLiteStorage
		err error
	)
	if cached {
		db, err = r.DBCache.Open(dbPath)
	} else {
		db, err = storage.NewSQLiteStorage(dbPath)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to open project database %q: %w", dbPath, err)
	}
	release := func() {
		if !cached {
			_ = db.Close()
		}
	}

	task, err := findTaskIn(ctx, db, projectID, taskID)
	if err == nil && task == nil && unscopedFallback {
		// Rows from before project_id stamping carry ''; GetTask
		// without a project returns the global bucket entry.
		task, err = findTaskIn(ctx, db, "", taskID)
	}
	if err != nil {
		release()
		return nil, fmt.Errorf("failed to look up %s in %q: %w", taskID, dbPath, err)
	}
	if task == nil {
		release()
		return nil, nil //nolint:nilnil // not found here; the caller tries the next database
	}
	return &ResolvedTask{Task: task, Storage: db}, nil
}

// configuredDBPath returns the storage.db_path the project at the root
// implied by rowDBPath (<root>/.tlc/db.sqlite or <root>/.hop/tlc/...)
// sets in its own config, as an absolute path; "" when the root has no
// config or the config sets none.
func configuredDBPath(rowDBPath string) string {
	root := config.ProjectRootFromConfigDir(filepath.Dir(rowDBPath))
	if root == "" {
		return ""
	}
	cfgPath, _, ok := config.ExistingLocalConfig(root)
	if !ok {
		return ""
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	var doc struct {
		Storage struct {
			DBPath string `yaml:"db_path"`
		} `yaml:"storage"`
	}
	if yaml.Unmarshal(raw, &doc) != nil || doc.Storage.DBPath == "" {
		return ""
	}
	p := doc.Storage.DBPath
	if !filepath.IsAbs(p) {
		p = filepath.Join(root, p)
	}
	return filepath.Clean(p)
}

func sameFile(a, b string) bool {
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	if aerr == nil && berr == nil {
		return os.SameFile(ai, bi)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

func (r *Resolver) warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if r.Warn != nil {
		r.Warn(msg)
		return
	}
	log.Warn(msg)
}

// taskAliasRe matches the T-NNNN display alias, which is the task's
// per-project seq and not its stored id.
var taskAliasRe = regexp.MustCompile(`^T-(\d+)$`)

// findTaskIn looks taskID up in db within projectID. A T-NNNN display
// alias is matched against the project's seq; a row stored under that
// literal id (written before seqs were allocated) is accepted next; drop that
// fallback once no database holds rows with seq unset. Any
// other form is matched against the id.
func findTaskIn(ctx context.Context, db *storage.SQLiteStorage, projectID, taskID string) (*core.Task, error) {
	if seq, ok := aliasSeq(taskID); ok {
		task, err := db.GetTaskInProjectBySeq(ctx, projectID, seq)
		if err != nil {
			return nil, fmt.Errorf("lookup seq %d: %w", seq, err)
		}
		if task != nil {
			return task, nil
		}
	}
	task, err := db.GetTaskInProject(ctx, taskID, projectID)
	if err != nil {
		return nil, fmt.Errorf("lookup id %s: %w", taskID, err)
	}
	return task, nil
}

// aliasSeq returns the seq a T-NNNN display alias names.
func aliasSeq(taskID string) (int64, bool) {
	m := taskAliasRe.FindStringSubmatch(taskID)
	if m == nil {
		return 0, false
	}
	seq, err := strconv.ParseInt(m[1], 10, 64)
	return seq, err == nil
}
