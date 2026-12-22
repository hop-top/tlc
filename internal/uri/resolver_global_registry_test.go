package uri

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"hop.top/tlc/internal/storage"
)

// A project that keeps its tasks in a database of its own resolves a link
// to a project registered only in the global registry: the projects table
// is read from the registry, never from the task database.
func TestResolveTask_UsesGlobalRegistryNotTaskDatabase(t *testing.T) {
	ctx := context.Background()
	global := newTestStorage(t)
	local := newTestStorage(t)
	local.SetRegistryOpener(func() (*storage.SQLiteStorage, error) { return global, nil })

	target := filepath.Join(t.TempDir(), "target.sqlite")
	seedTaskIn(t, target, "org/target", "task_t1")
	require.NoError(t, global.RegisterProject(ctx, "org/target", target, "", ""))

	res, err := NewResolver(local).ResolveTask(ctx, "tlc://org/target/task_t1")
	require.NoError(t, err)
	assert.Equal(t, "task_t1", res.Task.ID)
	_ = res.Storage.Close()
}

// Rows left in the task database are not consulted: only the registry
// decides what is registered.
func TestResolveTask_IgnoresProjectsRowsInTaskDatabase(t *testing.T) {
	ctx := context.Background()
	global := newTestStorage(t)
	local := newTestStorage(t)
	local.SetRegistryOpener(func() (*storage.SQLiteStorage, error) { return global, nil })

	target := filepath.Join(t.TempDir(), "target.sqlite")
	seedTaskIn(t, target, "org/target", "task_t1")
	require.NoError(t, local.RegisterProject(ctx, "org/target", target, "", ""))

	_, err := NewResolver(local).ResolveTask(ctx, "tlc://org/target/task_t1")
	var pnf *ErrProjectNotFound
	require.ErrorAs(t, err, &pnf)
}

func TestErrProjectNotFound_PointsAtRegistryCommands(t *testing.T) {
	msg := (&ErrProjectNotFound{ProjectID: "org/x"}).Error()
	assert.Contains(t, msg, `"org/x"`)
	assert.Contains(t, msg, "global registry")
	assert.Contains(t, msg, "tlc project list")
	assert.Contains(t, msg, "tlc project register")
	assert.NotContains(t, msg, "tlc init")
}
