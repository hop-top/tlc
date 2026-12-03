package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"hop.top/kit/go/storage/blob"
	blobfs "hop.top/kit/go/storage/blob/local"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

// A move touches several SQLite files, which no single transaction can
// span. Before writing anything it persists a journal (one JSON file per
// move, written atomically through the kit blob store); each step is
// marked done as it lands. A failed step is retried from the journal; if
// resuming keeps failing, every step is reverted from the prior values the
// journal holds. The source task is removed last, so until then it is
// intact and a revert loses nothing.

const (
	journalVersion   = 1
	journalKeyPrefix = "move-"

	phaseApplying  = "applying"
	phaseReverting = "reverting"

	stepTarget = "target"
	stepHolder = "holder"
	stepSource = "source"
)

// errMoveReverted marks a move that failed and was cleanly undone.
var errMoveReverted = errors.New("move reverted")

// moveMaxAttempts bounds how often the remaining steps are retried before
// the move is reverted.
var moveMaxAttempts = 3

// moveJournalDir locates the journal directory; tests redirect it.
var moveJournalDir = func() string {
	return filepath.Join(config.UserDataDir(), "move-journal")
}

// moveStepHook, when set, runs before each step of the given phase
// ("apply" or "revert") and may fail it. Test seam for fault injection.
var moveStepHook func(phase string, idx int, kind string) error

type moveStep struct {
	Kind    string   `json:"kind"`
	DB      string   `json:"db"`
	Project string   `json:"project,omitempty"`
	TaskID  string   `json:"task_id,omitempty"`
	OldRefs []string `json:"old_refs,omitempty"`
	NewRefs []string `json:"new_refs,omitempty"`
	Done    bool     `json:"done"`
}

// moveJournal is the persisted plan of one move: where the task goes, the
// values the steps overwrite, and which steps are done.
type moveJournal struct {
	Version int     `json:"version"`
	ID      string  `json:"id"`
	Phase   string  `json:"phase"`
	TaskID  string  `json:"task_id"`
	OldRef  string  `json:"old_ref"`
	SameDB  bool    `json:"same_db"`
	Src     moveLoc `json:"src"`
	Dst     moveLoc `json:"dst"`

	// Prior values of the moved task, for revert.
	OrigSeq       int64    `json:"orig_seq"`
	OrigTrackID   *string  `json:"orig_track_id,omitempty"`
	OrigBlockedBy []string `json:"orig_blocked_by,omitempty"`

	// Values the moved task takes at the destination.
	NewTrackID   *string  `json:"new_track_id,omitempty"`
	NewBlockedBy []string `json:"new_blocked_by,omitempty"`
	NewSeq       int64    `json:"new_seq,omitempty"`

	Steps   []moveStep `json:"steps"`
	Created time.Time  `json:"created"`
}

func (j *moveJournal) key() string { return journalKeyPrefix + j.ID + ".json" }

func (j *moveJournal) moveNote() string { return "moved from " + j.OldRef }

func openJournalStore() (*blobfs.Store, error) {
	st, err := blobfs.New(moveJournalDir())
	if err != nil {
		return nil, fmt.Errorf("open move journal: %w", err)
	}
	return st, nil
}

func (j *moveJournal) save(ctx context.Context, st blob.Store) error {
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return fmt.Errorf("encode move journal: %w", err)
	}
	if err := st.Put(ctx, j.key(), bytes.NewReader(b), "application/json"); err != nil {
		return fmt.Errorf("write move journal: %w", err)
	}
	return nil
}

func loadJournal(ctx context.Context, st blob.Store, key string) (*moveJournal, error) {
	rc, err := st.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("read move journal %s: %w", key, err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("read move journal %s: %w", key, err)
	}
	var j moveJournal
	if err := json.Unmarshal(b, &j); err != nil {
		return nil, fmt.Errorf("parse move journal %s: %w", key, err)
	}
	if j.Version != journalVersion {
		return nil, fmt.Errorf("move journal %s has unsupported version %d", key, j.Version)
	}
	return &j, nil
}

// newJournal turns a plan into a journal; nothing is written yet.
func (p *movePlan) newJournal() *moveJournal {
	same := p.mc.src.DB == p.mc.dst.DB
	j := &moveJournal{
		Version: journalVersion,
		ID:      fmt.Sprintf("%d-%s", time.Now().UnixNano(), p.orig.ID),
		Phase:   phaseApplying,
		TaskID:  p.orig.ID,
		OldRef:  p.record.OldRef,
		SameDB:  same,
		Src:     p.mc.src,
		Dst:     p.mc.dst,

		OrigSeq:       p.orig.Seq,
		OrigTrackID:   p.orig.TrackID,
		OrigBlockedBy: p.orig.BlockedBy(),
		NewTrackID:    p.moved.TrackID,
		NewBlockedBy:  p.moved.BlockedBy(),
		Created:       time.Now().UTC(),
	}
	j.Steps = append(j.Steps, moveStep{Kind: stepTarget, DB: p.mc.dst.DB, Project: p.mc.dst.Project, TaskID: p.orig.ID})
	for _, e := range p.edits {
		j.Steps = append(j.Steps, moveStep{
			Kind: stepHolder, DB: normDBPath(e.store.Path()), Project: taskProject(e.task),
			TaskID: e.task.ID, OldRefs: e.oldRefs, NewRefs: e.newRefs,
		})
	}
	if !same {
		j.Steps = append(j.Steps, moveStep{Kind: stepSource, DB: p.mc.src.DB, Project: p.mc.src.Project, TaskID: p.orig.ID})
	}
	return j
}

// execute journals the plan, then runs it to completion or reverts it.
func (p *movePlan) execute(ctx context.Context, pool *dbPool) (seq int64, err error) {
	st, err := openJournalStore()
	if err != nil {
		return 0, err
	}
	j := p.newJournal()
	if err := j.save(ctx, st); err != nil {
		return 0, err
	}
	if err := j.finish(ctx, pool, st); err != nil {
		return 0, err
	}
	return j.NewSeq, nil
}

// finish drives a journal to a terminal state: resumed to completion, or
// reverted. It returns nil only when the move completed. A move that was
// reverted returns an error saying so; a revert that failed keeps the
// journal and says where it is.
func (j *moveJournal) finish(ctx context.Context, pool *dbPool, st blob.Store) error {
	var runErr error
	if j.Phase == phaseApplying {
		for attempt := 1; attempt <= moveMaxAttempts; attempt++ {
			if runErr = j.runSteps(ctx, pool, st, -1); runErr == nil {
				break
			}
		}
		if runErr == nil {
			return j.remove(ctx, st)
		}
		j.Phase = phaseReverting
		if err := j.save(ctx, st); err != nil {
			return fmt.Errorf("%w; %w", runErr, err)
		}
	}
	done, err := j.revert(ctx, pool)
	if err != nil {
		return fmt.Errorf("move of %s failed (%v) and could not be reverted: %w; "+
			"journal kept at %s", j.OldRef, runErr, err, filepath.Join(moveJournalDir(), j.key()))
	}
	if err := j.remove(ctx, st); err != nil {
		return err
	}
	if done {
		return nil
	}
	if runErr == nil {
		return fmt.Errorf("interrupted move of %s: %w", j.OldRef, errMoveReverted)
	}
	return fmt.Errorf("move of %s failed, nothing changed: %w: %w", j.OldRef, errMoveReverted, runErr)
}

func (j *moveJournal) remove(ctx context.Context, st blob.Store) error {
	if err := st.Delete(ctx, j.key()); err != nil {
		return fmt.Errorf("remove move journal: %w", err)
	}
	return nil
}

// runSteps executes the steps not yet done, marking each in the journal.
// limit < 0 runs them all; otherwise it stops after that many steps ran,
// which is how tests stand in for a process dying mid-move.
func (j *moveJournal) runSteps(ctx context.Context, pool *dbPool, st blob.Store, limit int) error {
	ran := 0
	for i := range j.Steps {
		step := &j.Steps[i]
		if step.Done {
			continue
		}
		if limit >= 0 && ran >= limit {
			return nil
		}
		if moveStepHook != nil {
			if err := moveStepHook("apply", i, step.Kind); err != nil {
				return fmt.Errorf("step %d (%s): %w", i, step.Kind, err)
			}
		}
		if err := j.applyStep(ctx, pool, step); err != nil {
			return fmt.Errorf("step %d (%s): %w", i, step.Kind, err)
		}
		step.Done = true
		if err := j.save(ctx, st); err != nil {
			step.Done = false
			return err
		}
		ran++
	}
	return nil
}

// applyStep performs one step. Every step is idempotent, so a step that
// landed but was not marked is safe to run again.
func (j *moveJournal) applyStep(ctx context.Context, pool *dbPool, st *moveStep) error {
	store, err := pool.open(st.DB)
	if err != nil {
		return err
	}
	switch st.Kind {
	case stepTarget:
		return j.applyTarget(ctx, pool, store)
	case stepHolder:
		t, err := store.GetTaskByIDAnyProject(ctx, st.TaskID)
		if err != nil {
			return fmt.Errorf("read holder: %w", err)
		}
		if t == nil {
			return nil // holder deleted since planning: its edge is gone
		}
		t.SetBlockedBy(st.NewRefs)
		if err := store.UpdateTask(ctx, t); err != nil {
			return fmt.Errorf("rewrite blocked_by of %s: %w", t.ID, err)
		}
		return nil
	case stepSource:
		if err := store.DeleteTaskRows(ctx, st.Project, st.TaskID); err != nil {
			return fmt.Errorf("remove source task: %w", err)
		}
		return nil
	}
	return fmt.Errorf("unknown step kind %q", st.Kind)
}

func (j *moveJournal) derive(orig *core.Task) *core.Task {
	m := cloneTaskForMove(orig)
	proj := j.Dst.Project
	m.ProjectID = &proj
	m.Seq = 0
	m.TrackID = j.NewTrackID
	m.SetBlockedBy(j.NewBlockedBy)
	return m
}

func (j *moveJournal) moveLogEntry() *core.LogEntry {
	return &core.LogEntry{
		TaskID: j.TaskID, Timestamp: time.Now().UTC(), By: core.GetCurrentUser(),
		Action: core.ActionUpdated, Note: j.moveNote(),
	}
}

func (j *moveJournal) applyTarget(ctx context.Context, pool *dbPool, dst *storage.SQLiteStorage) error {
	if cur, err := dst.GetTaskInProject(ctx, j.TaskID, j.Dst.Project); err != nil {
		return fmt.Errorf("check destination: %w", err)
	} else if cur != nil {
		j.NewSeq = cur.Seq
		return nil
	}
	src, err := pool.open(j.Src.DB)
	if err != nil {
		return err
	}
	orig, err := src.GetTaskInProject(ctx, j.TaskID, j.Src.Project)
	if err != nil {
		return fmt.Errorf("read source task: %w", err)
	}
	if orig == nil {
		return fmt.Errorf("source task %s is gone before it reached the destination", j.TaskID)
	}
	moved := j.derive(orig)
	if j.SameDB {
		if err := dst.RelocateTask(ctx, moved, j.Src.Project, storage.RelocateOpts{AddLog: j.moveLogEntry()}); err != nil {
			return fmt.Errorf("relocate task: %w", err)
		}
	} else {
		logs, err := src.TaskLogsRaw(ctx, j.Src.Project, j.TaskID)
		if err != nil {
			return fmt.Errorf("read task logs: %w", err)
		}
		logs = append(logs, j.moveLogEntry())
		if err := dst.InsertTaskWithLogs(ctx, moved, logs); err != nil {
			return fmt.Errorf("insert task: %w", err)
		}
	}
	j.NewSeq = moved.Seq
	return nil
}

// revert undoes every step, last first, from the journal's prior values.
// Reverting is idempotent step by step, so a revert that died is simply
// run again. If the source row is already gone the move had in fact
// completed, and the revert stops without touching anything (done=true).
func (j *moveJournal) revert(ctx context.Context, pool *dbPool) (done bool, err error) {
	if !j.SameDB {
		src, err := pool.open(j.Src.DB)
		if err != nil {
			return false, err
		}
		cur, err := src.GetTaskInProject(ctx, j.TaskID, j.Src.Project)
		if err != nil {
			return false, fmt.Errorf("check source task: %w", err)
		}
		if cur == nil {
			return true, nil
		}
	}
	for i := len(j.Steps) - 1; i >= 0; i-- {
		step := j.Steps[i]
		if moveStepHook != nil {
			if err := moveStepHook("revert", i, step.Kind); err != nil {
				return false, fmt.Errorf("revert step %d (%s): %w", i, step.Kind, err)
			}
		}
		if err := j.revertStep(ctx, pool, step); err != nil {
			return false, fmt.Errorf("revert step %d (%s): %w", i, step.Kind, err)
		}
	}
	return false, nil
}

func (j *moveJournal) revertStep(ctx context.Context, pool *dbPool, st moveStep) error {
	store, err := pool.open(st.DB)
	if err != nil {
		return err
	}
	switch st.Kind {
	case stepSource:
		return nil // never reached: the source is only removed by the last step
	case stepHolder:
		t, err := store.GetTaskByIDAnyProject(ctx, st.TaskID)
		if err != nil {
			return fmt.Errorf("read holder: %w", err)
		}
		if t == nil {
			return nil
		}
		t.SetBlockedBy(st.OldRefs)
		if err := store.UpdateTask(ctx, t); err != nil {
			return fmt.Errorf("restore blocked_by of %s: %w", t.ID, err)
		}
		return nil
	case stepTarget:
		cur, err := store.GetTaskInProject(ctx, j.TaskID, j.Dst.Project)
		if err != nil {
			return fmt.Errorf("check destination: %w", err)
		}
		if cur == nil {
			return nil
		}
		if !j.SameDB {
			if err := store.DeleteTaskRows(ctx, j.Dst.Project, j.TaskID); err != nil {
				return fmt.Errorf("remove destination task: %w", err)
			}
			return nil
		}
		cur.ProjectID = &j.Src.Project
		cur.Seq = j.OrigSeq
		cur.TrackID = j.OrigTrackID
		cur.SetBlockedBy(j.OrigBlockedBy)
		if err := store.RelocateTask(ctx, cur, j.Dst.Project, storage.RelocateOpts{DropLogNote: j.moveNote()}); err != nil {
			return fmt.Errorf("relocate task back: %w", err)
		}
		return nil
	}
	return fmt.Errorf("unknown step kind %q", st.Kind)
}

// recoverMoves settles every journal a previous run left behind: resume,
// and revert if resuming fails. It stops at the first journal it cannot
// settle, since that one's state is unknown.
func recoverMoves(ctx context.Context, pool *dbPool, report func(string)) error {
	st, err := openJournalStore()
	if err != nil {
		return err
	}
	objs, err := st.List(ctx, journalKeyPrefix)
	if err != nil {
		return fmt.Errorf("list move journals: %w", err)
	}
	for _, o := range objs {
		if !strings.HasSuffix(o.Key, ".json") {
			continue
		}
		j, err := loadJournal(ctx, st, o.Key)
		if err != nil {
			return err
		}
		verb := "resumed"
		if j.Phase == phaseReverting {
			verb = "reverted"
		}
		ferr := j.finish(ctx, pool, st)
		if ferr != nil && !errors.Is(ferr, errMoveReverted) {
			return ferr
		}
		if ferr != nil {
			verb = "reverted"
		}
		report(fmt.Sprintf("Recovered interrupted move of %s: %s", j.OldRef, verb))
	}
	return nil
}
