package uri

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/tlc/internal/storage"
)

// seedTasksIn stores n tasks for projectID in dbPath; the task with seq i
// has typeid "<prefix>_<letter>" (a for seq 1, b for seq 2, ...).
func seedTasksIn(t *testing.T, dbPath, projectID, prefix string, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		seedTaskIn(t, dbPath, projectID, prefix+"_"+string(rune('a'+i-1)))
	}
}

// shortFormFixture registers two projects in a global registry: "org/a"
// whose tasks live in the global database itself and "org/b" whose tasks
// live in a database of its own.
type shortFormFixture struct {
	global  *storage.SQLiteStorage
	local   *storage.SQLiteStorage
	globalP string
	bDB     string
}

func newShortFormFixture(t *testing.T) shortFormFixture {
	t.Helper()
	ctx := context.Background()
	local := newTestStorage(t)

	globalPath := filepath.Join(t.TempDir(), "global.sqlite")
	gdb, err := storage.NewSQLiteStorage(globalPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = gdb.Close() })
	local.SetRegistryOpener(func() (*storage.SQLiteStorage, error) { return gdb, nil })

	// org/a and org/other both keep tasks in the global database, so the
	// same seq exists in two projects of one database.
	seedTasksIn(t, globalPath, "org/a", "task_a", 3)
	seedTasksIn(t, globalPath, "org/other", "task_o", 3)
	require.NoError(t, gdb.RegisterProject(ctx, "org/a", globalPath, "", ""))
	require.NoError(t, gdb.RegisterProject(ctx, "org/other", globalPath, "", ""))

	bDB := filepath.Join(t.TempDir(), "b.sqlite")
	seedTasksIn(t, bDB, "org/b", "task_b", 3)
	require.NoError(t, gdb.RegisterProject(ctx, "org/b", bDB, "", ""))

	return shortFormFixture{global: gdb, local: local, globalP: globalPath, bDB: bDB}
}

func TestResolveTask_ShortFormMatchesTypeID(t *testing.T) {
	f := newShortFormFixture(t)
	cases := []struct {
		name, ref, wantID, wantProject string
	}{
		{"slash, same global DB", "org/a/T-0002", "task_a_b", "org/a"},
		{"slash, sibling project same DB", "org/other/T-0002", "task_o_b", "org/other"},
		{"slash, other DB", "org/b/T-0003", "task_b_c", "org/b"},
		{"tlc://, same global DB", "tlc://org/a/T-0001", "task_a_a", "org/a"},
		{"tlc://, other DB", "tlc://org/b/T-0001", "task_b_a", "org/b"},
		{"lowercase alias", "org/a/t-0003", "task_a_c", "org/a"},
		{"typeid, same global DB", "tlc://org/a/task_a_b", "task_a_b", "org/a"},
		{"typeid, other DB", "org/b/task_b_b", "task_b_b", "org/b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := NewResolver(f.local).ResolveTask(context.Background(), tc.ref)
			require.NoError(t, err)
			t.Cleanup(func() { _ = res.Storage.Close() })
			assert.Equal(t, tc.wantID, res.Task.ID)
			require.NotNil(t, res.Task.ProjectID)
			assert.Equal(t, tc.wantProject, *res.Task.ProjectID)
		})
	}
}

func TestResolveTask_ShortFormUnknownSeqNamesProject(t *testing.T) {
	f := newShortFormFixture(t)
	for _, ref := range []string{"org/a/T-0099", "tlc://org/b/T-0099"} {
		_, err := NewResolver(f.local).ResolveTask(context.Background(), ref)
		var nf *ErrTaskNotFound
		require.ErrorAs(t, err, &nf, ref)
		assert.Equal(t, "T-0099", nf.ID)
		assert.NotEmpty(t, nf.ProjectID)
		assert.Contains(t, err.Error(), "T-0099")
		assert.Contains(t, err.Error(), "databases checked")
		assert.Contains(t, err.Error(), nf.ProjectID)
	}
}

func TestResolveTask_ShortFormUnregisteredProject(t *testing.T) {
	f := newShortFormFixture(t)
	_, err := NewResolver(f.local).ResolveTask(context.Background(), "org/nope/T-0001")
	var pnf *ErrProjectNotFound
	require.ErrorAs(t, err, &pnf)
	assert.Contains(t, err.Error(), "global registry")
}

// A short form resolves through the project's configured database when the
// registry row is stale, as the typeid form does.
func TestResolveTask_ShortFormFallsBackToConfiguredDB(t *testing.T) {
	f := newProjectFixture(t, true)
	seedTaskIn(t, f.rowDB, "org/other", "task_other")
	seedTaskIn(t, f.cfgDB, "org/proj", "task_a")

	r, warns := resolverWithWarnings(f)
	res, err := r.ResolveTask(context.Background(), "org/proj/T-0001")
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Storage.Close() })
	assert.Equal(t, "task_a", res.Task.ID)
	assert.Len(t, *warns, 1)
}

// A task stored under the literal display id (databases that never
// allocated a seq) still resolves.
func TestResolveTask_ShortFormLiteralStoredID(t *testing.T) {
	f := newProjectFixture(t, false)
	seedTaskIn(t, f.rowDB, fixtureProjectID, "T-0046")
	r, _ := resolverWithWarnings(f)
	res, err := r.ResolveTask(context.Background(), "org/proj/T-0046")
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Storage.Close() })
	assert.Equal(t, "T-0046", res.Task.ID)
}
