package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
	"hop.top/tlc/internal/uri"
)

// moveLoc names where a task lives: the database file (normalised) and
// the project inside it.
type moveLoc struct {
	DB      string
	Project string
}

// edgeRewrite is one blocked_by entry that changes because a task moved.
type edgeRewrite struct {
	Holder string `json:"holder"`
	Old    string `json:"old"`
	New    string `json:"new"`
}

// holderEdit is a task, other than the moved one, whose blocked_by list
// must change.
type holderEdit struct {
	store    *storage.SQLiteStorage
	task     *core.Task
	oldRefs  []string
	newRefs  []string
	rewrites []edgeRewrite
}

// dbPool hands out one handle per database file, so a move that touches
// the same file twice (source and holder, say) never contends with itself.
type dbPool struct {
	handles map[string]*storage.SQLiteStorage
	owned   map[string]bool
}

func normDBPath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// newDBPool seeds the pool with an already-open handle the pool does not
// own, so closing the pool leaves it open.
func newDBPool(local *storage.SQLiteStorage) *dbPool {
	p := &dbPool{handles: map[string]*storage.SQLiteStorage{}, owned: map[string]bool{}}
	if local != nil {
		p.handles[normDBPath(local.Path())] = local
	}
	return p
}

func (p *dbPool) open(path string) (*storage.SQLiteStorage, error) {
	key := normDBPath(path)
	if h, ok := p.handles[key]; ok {
		return h, nil
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("project database %q: %w", path, err)
	}
	h, err := storage.NewSQLiteStorage(path)
	if err != nil {
		return nil, fmt.Errorf("failed to open project database %q: %w", path, err)
	}
	p.handles[key] = h
	p.owned[key] = true
	return h, nil
}

func (p *dbPool) close() {
	for k, h := range p.handles {
		if p.owned[k] {
			_ = h.Close()
		}
	}
}

// moveCtx carries what edge planning needs.
type moveCtx struct {
	ctx      context.Context
	registry *storage.SQLiteStorage
	pool     *dbPool
	movedID  string
	src, dst moveLoc
}

// splitBlockedByRef splits a stored blocked_by entry into its project part
// (empty for a bare id) and task id.
func splitBlockedByRef(ref string) (project, id string) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "tlc://")
	if i := strings.LastIndex(ref, "/"); i >= 0 {
		return ref[:i], ref[i+1:]
	}
	return "", ref
}

func taskProject(t *core.Task) string {
	if t.ProjectID == nil {
		return ""
	}
	return *t.ProjectID
}

// refersToMoved reports whether ref, as written in a task living at
// holder, names the task being moved at its source location.
func (mc *moveCtx) refersToMoved(ref string, holder moveLoc) bool {
	project, id := splitBlockedByRef(ref)
	if id != mc.movedID {
		return false
	}
	if project == "" {
		return holder.DB == mc.src.DB
	}
	if project == mc.src.Project {
		return true
	}
	rp, err := uri.ResolveProjectRef(mc.ctx, mc.registry, project)
	if err != nil {
		return false
	}
	return rp.ProjectID == mc.src.Project && normDBPath(rp.DBPath) == mc.src.DB
}

// refFor renders the blocked_by entry that names (target, id) from a task
// living at holder: the bare id inside the same project, project/id
// elsewhere.
func refFor(target moveLoc, id string, holder moveLoc) (string, error) {
	if target == holder {
		return id, nil
	}
	if target.Project == "" {
		return "", fmt.Errorf("task %s lives in no project, so no other project can reference it", id)
	}
	return target.Project + "/" + id, nil
}

// locate resolves an outbound blocked_by entry of a task living at holder
// to the task it names. An entry that resolves to nothing cannot be
// rewritten, so it is an error.
func (mc *moveCtx) locate(ref string, holder moveLoc) (moveLoc, string, error) {
	project, id := splitBlockedByRef(ref)
	db := holder.DB
	if project != "" {
		rp, err := uri.ResolveProjectRef(mc.ctx, mc.registry, project)
		if err != nil {
			return moveLoc{}, "", fmt.Errorf("blocked_by %q: %w", ref, err)
		}
		db = normDBPath(rp.DBPath)
	}
	store, err := mc.pool.open(db)
	if err != nil {
		return moveLoc{}, "", fmt.Errorf("blocked_by %q: %w", ref, err)
	}
	t, err := store.GetTaskByIDAnyProject(mc.ctx, id)
	if err != nil {
		return moveLoc{}, "", fmt.Errorf("read blocked_by target: %w", err)
	}
	if t == nil {
		return moveLoc{}, "", fmt.Errorf(
			"blocked_by %q resolves to no task; remove the stale edge before moving", ref)
	}
	return moveLoc{DB: db, Project: taskProject(t)}, id, nil
}

// planOutbound rewrites the moved task's own blocked_by entries so they
// still resolve from the destination.
func (mc *moveCtx) planOutbound(task *core.Task) (newRefs []string, rewrites []edgeRewrite, err error) {
	for _, ref := range task.BlockedBy() {
		loc, id, err := mc.locate(ref, mc.src)
		if err != nil {
			return nil, nil, err
		}
		nr, err := refFor(loc, id, mc.dst)
		if err != nil {
			return nil, nil, err
		}
		newRefs = append(newRefs, nr)
		if nr != ref {
			rewrites = append(rewrites, edgeRewrite{Holder: "(moved task)", Old: ref, New: nr})
		}
	}
	return newRefs, rewrites, nil
}

// planInbound finds every task, in every reachable database, that is
// blocked by the moved task and computes its rewritten blocked_by list.
func (mc *moveCtx) planInbound(dbs []string) ([]holderEdit, error) {
	var edits []holderEdit
	for _, db := range dbs {
		store, err := mc.pool.open(db)
		if err != nil {
			return nil, err
		}
		cands, err := store.ListTasksWithBlockedBy(mc.ctx)
		if err != nil {
			return nil, fmt.Errorf("scan holders: %w", err)
		}
		dbKey := normDBPath(db)
		for _, t := range cands {
			if t.ID == mc.movedID && taskProject(t) == mc.src.Project && dbKey == mc.src.DB {
				continue
			}
			hl := moveLoc{DB: dbKey, Project: taskProject(t)}
			old := t.BlockedBy()
			next := make([]string, 0, len(old))
			var rw []edgeRewrite
			for _, ref := range old {
				if !mc.refersToMoved(ref, hl) {
					next = append(next, ref)
					continue
				}
				nr, err := refFor(mc.dst, mc.movedID, hl)
				if err != nil {
					return nil, err
				}
				next = append(next, nr)
				if nr != ref {
					rw = append(rw, edgeRewrite{Holder: holderLabel(t), Old: ref, New: nr})
				}
			}
			if len(rw) > 0 {
				edits = append(edits, holderEdit{
					store: store, task: t, oldRefs: old, newRefs: next, rewrites: rw,
				})
			}
		}
	}
	return edits, nil
}

func holderLabel(t *core.Task) string {
	if p := taskProject(t); p != "" {
		return p + "/" + taskDisplayID(t)
	}
	return taskDisplayID(t)
}

// reachableDBs lists every database a blocked_by entry could live in: the
// local one, each registered project's (when the file exists), and the
// source and destination.
func reachableDBs(ctx context.Context, registry *storage.SQLiteStorage, extra ...string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		k := normDBPath(p)
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	add(registry.Path())
	projects, err := registry.ListAllProjects(ctx)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	for _, p := range projects {
		if _, err := os.Stat(p.DBPath); err != nil {
			continue
		}
		add(p.DBPath)
	}
	for _, e := range extra {
		add(e)
	}
	return out, nil
}
