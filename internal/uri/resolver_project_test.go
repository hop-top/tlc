package uri

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

// projectFixture lays out a project root whose registry row names
// <root>/.tlc/db.sqlite (rowDB) while its config says storage.db_path is
// cfgDB, the shape of a project whose tasks
// live in another database.
// fixtureProjectID is the project every fixture registers.
const fixtureProjectID = "org/proj"

type projectFixture struct {
	registry *storage.SQLiteStorage
	root     string
	rowDB    string
	cfgDB    string
}

func newProjectFixture(t *testing.T, cfgDBInConfig bool) projectFixture {
	t.Helper()
	const projectID = fixtureProjectID
	root := t.TempDir()
	rowDB := filepath.Join(root, ".tlc", "db.sqlite")
	cfgDB := filepath.Join(root, "elsewhere", "tasks.sqlite")
	for _, p := range []string{rowDB, cfgDB} {
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	}
	if cfgDBInConfig {
		cfg := "version: 0.1\nproject:\n  id: " + projectID + "\nstorage:\n  backend: sqlite\n  db_path: " + cfgDB + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(root, ".tlc", "config.yaml"), []byte(cfg), 0o600))
	}
	reg := newTestStorage(t)
	require.NoError(t, reg.RegisterProject(context.Background(), projectID, rowDB, "", ""))
	return projectFixture{registry: reg, root: root, rowDB: rowDB, cfgDB: cfgDB}
}

func seedTaskIn(t *testing.T, dbPath, projectID, id string) {
	t.Helper()
	db, err := storage.NewSQLiteStorage(dbPath)
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	pid := projectID
	require.NoError(t, db.CreateTask(context.Background(), &core.Task{
		ID: id, Title: "in " + filepath.Base(dbPath), Status: core.StatusTodo, ProjectID: &pid,
	}))
}

func resolverWithWarnings(f projectFixture) (*Resolver, *[]string) {
	var warns []string
	r := NewResolver(f.registry)
	r.Warn = func(m string) { warns = append(warns, m) }
	return r, &warns
}

// Config names DB-A (holds the task); the row names empty DB-B.
func TestResolveTask_StaleRowFallsBackToConfiguredDB(t *testing.T) {
	f := newProjectFixture(t, true)
	seedTaskIn(t, f.rowDB, "org/other", "task_other") // row DB exists, no tasks for org/proj
	seedTaskIn(t, f.cfgDB, "org/proj", "task_a")

	r, warns := resolverWithWarnings(f)
	res, err := r.ResolveTask(context.Background(), "tlc://org/proj/task_a")
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Storage.Close() })
	assert.Equal(t, "task_a", res.Task.ID)
	require.Len(t, *warns, 1)
	assert.Contains(t, (*warns)[0], f.rowDB, "warning must name the stale row's database")
	assert.Contains(t, (*warns)[0], "tlc project repair")
}

func TestResolveTask_NeitherDBHoldsTaskListsBoth(t *testing.T) {
	f := newProjectFixture(t, true)
	seedTaskIn(t, f.rowDB, "org/other", "task_other")
	seedTaskIn(t, f.cfgDB, "org/third", "task_third")

	r, _ := resolverWithWarnings(f)
	_, err := r.ResolveTask(context.Background(), "tlc://org/proj/task_missing")
	require.Error(t, err)
	var nf *ErrTaskNotFound
	require.ErrorAs(t, err, &nf)
	assert.Equal(t, []string{f.rowDB, f.cfgDB}, nf.Checked)
	assert.Contains(t, err.Error(), f.rowDB)
	assert.Contains(t, err.Error(), f.cfgDB)
	assert.Contains(t, err.Error(), "holds no tasks for that project")
	assert.Contains(t, err.Error(), "tlc project repair")
}

func TestResolveTask_CorrectRowIgnoresConfig(t *testing.T) {
	f := newProjectFixture(t, true)
	seedTaskIn(t, f.rowDB, "org/proj", "task_row")
	seedTaskIn(t, f.cfgDB, "org/proj", "task_cfg")

	r, warns := resolverWithWarnings(f)
	res, err := r.ResolveTask(context.Background(), "tlc://org/proj/task_row")
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Storage.Close() })
	assert.Equal(t, "in db.sqlite", res.Task.Title, "must resolve against the row's database")
	assert.Empty(t, *warns)
}

func TestResolveTask_MissingRowDBIsNotCreated(t *testing.T) {
	f := newProjectFixture(t, false)
	r, _ := resolverWithWarnings(f)
	_, err := r.ResolveTask(context.Background(), "tlc://org/proj/task_x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not exist")
	assert.Contains(t, err.Error(), "tlc project repair")
	_, statErr := os.Stat(f.rowDB)
	assert.True(t, os.IsNotExist(statErr), "resolving through a stale row created %s", f.rowDB)
}

func TestResolveTask_NoFallbackToRegistryForOtherProject(t *testing.T) {
	f := newProjectFixture(t, false)
	seedTaskIn(t, f.rowDB, "org/other", "task_other")
	// The registry (global) database holds a same-named project's task.
	pid := "org/proj"
	require.NoError(t, f.registry.CreateTask(context.Background(), &core.Task{
		ID: "task_global", Title: "g", Status: core.StatusTodo, ProjectID: &pid,
	}))

	r, _ := resolverWithWarnings(f)
	_, err := r.ResolveTask(context.Background(), "tlc://org/proj/task_global")
	require.Error(t, err, "the registry database is not searched on the project's behalf")
	assert.True(t, strings.Contains(err.Error(), "not found"))
}
