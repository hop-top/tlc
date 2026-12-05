package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
	"hop.top/tlc/internal/uri"
)

var (
	taskMoveTo     string
	taskMoveResume bool
	taskMoveAbort  bool
)

// moveRecord is one task's move, planned or done.
type moveRecord struct {
	ID          string        `json:"id"`
	OldRef      string        `json:"old_ref"`
	NewRef      string        `json:"new_ref"`
	FromProject string        `json:"from_project"`
	ToProject   string        `json:"to_project"`
	Edges       []edgeRewrite `json:"edges"`
	Warnings    []string      `json:"warnings,omitempty"`
	DryRun      bool          `json:"dry_run,omitempty"`
}

// movePlan is everything a move writes, computed before anything is
// written.
type movePlan struct {
	mc       *moveCtx
	srcStore *storage.SQLiteStorage
	dstStore *storage.SQLiteStorage
	orig     *core.Task
	moved    *core.Task
	logs     []*core.LogEntry
	edits    []holderEdit
	record   moveRecord
}

var TaskMoveCmd = &cobra.Command{
	Use:   "move <task-id|pattern>... --to <project> | --resume|--abort [journal]...",
	Short: "Move tasks to another project",
	Long: `Move one or more tasks into another registered project.

The task gets the next T-NNNN of the target project and keeps its typeid.
Title, description, status, assignee, tags, meta, reminders and logs
carry over; the track link carries over only when the target holds that
track, otherwise it is dropped with a warning. The source row is removed.

Dependencies move with the task: every blocked-by entry to or from it, in
the source, the target and any other project, is rewritten to the new
location. A task is moved only if every such entry can be rewritten;
otherwise nothing is written. --dry-run lists each rewrite.

The target is a project id or any registry match (label, id prefix).

A move writes a journal first, retries failed steps, and reverts if they
keep failing. A move that was cut short (crash, kill) leaves its journal
behind; the next 'task move' settles it before doing anything else. To
settle journals without moving anything:

  --resume  resume each leftover journal, reverting it if resuming fails
  --abort   revert each leftover journal without trying to resume; a
            move whose source is already gone had finished and is
            reported as completed, not undone

Both take optional arguments naming journals, by moved task ref (as
printed, e.g. hop-top/tlc/T-0042) or journal file name; none means all.
--resume, --abort and --to exclude each other. Each journal is reported as
resumed, reverted, completed or failed (journal kept), and the exit status
is non-zero if any failed. --dry-run lists the journals and what each would
get.`,
	Example: `  tlc task move T-0042 --to hop-top/kit
  tlc task move T-0042 T-0043 --to kit --dry-run
  tlc task move T-0042 --to kit -f json
  tlc task move --resume
  tlc task move --abort hop-top/tlc/T-0042 -f json`,
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "no",
	},
	Args: func(cmd *cobra.Command, args []string) error {
		if taskMoveResume || taskMoveAbort {
			return nil
		}
		return cobra.MinimumNArgs(1)(cmd, args)
	},
	RunE: runTaskMove,
}

func init() {
	TaskMoveCmd.Flags().StringVar(&taskMoveTo, "to", "", "Target project (id, label or prefix)")
	TaskMoveCmd.Flags().BoolVar(&taskMoveResume, "resume", false,
		"Resume leftover move journals (revert those that cannot resume)")
	TaskMoveCmd.Flags().BoolVar(&taskMoveAbort, "abort", false,
		"Revert leftover move journals without resuming")
	TaskMoveCmd.MarkFlagsMutuallyExclusive("resume", "abort", "to")
	TaskMoveCmd.MarkFlagsOneRequired("resume", "abort", "to")
}

func runTaskMove(cmd *cobra.Command, args []string) error {
	switch {
	case taskMoveResume:
		return runMoveRecover(cmd, args, modeResume, dryRunSkipsWrite(cmd))
	case taskMoveAbort:
		return runMoveRecover(cmd, args, modeAbort, dryRunSkipsWrite(cmd))
	}
	s, err := getStorage()
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	ctx := cmdContext(cmd)

	resolved, needsConfirm, err := resolveTaskIDs(ctx, args, s, core.Query{})
	if err != nil {
		return err
	}
	if needsConfirm {
		if err := confirmBatch(cmd, resolved, args[0]); err != nil {
			return err
		}
	}

	dstProj, err := uri.ResolveProjectRef(ctx, s, taskMoveTo)
	if err != nil {
		return fmt.Errorf("--to %q: %w", taskMoveTo, err)
	}

	pool := newDBPool(s)
	defer pool.close()
	dryRun := dryRunSkipsWrite(cmd)
	if dryRun {
		warnPendingMoves(ctx, cmd)
	} else if err := recoverMoves(ctx, pool, func(m string) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), m)
	}); err != nil {
		return err
	}

	records := make([]moveRecord, 0, len(resolved))
	var failure error
	for _, res := range resolved {
		srcPath := res.Storage.Path()
		if res.Storage != s {
			_ = res.Storage.Close()
		}
		rec, err := moveOne(ctx, s, pool, srcPath, res.Task.ID, dstProj, dryRun)
		if err != nil {
			failure = fmt.Errorf("%s: %w", taskDisplayID(res.Task), err)
			break
		}
		records = append(records, *rec)
	}

	if werr := writeMoveRecords(cmd, records); werr != nil && failure == nil {
		failure = werr
	}
	if failure != nil {
		return failure
	}
	if dryRun || len(records) == 0 {
		return nil
	}
	return writeProjection()
}

// moveOne plans, then (unless dryRun) applies, the move of one task.
func moveOne(
	ctx context.Context, registry *storage.SQLiteStorage, pool *dbPool,
	srcPath, id string, dstProj *core.RegisteredProject, dryRun bool,
) (*moveRecord, error) {
	plan, err := planTaskMove(ctx, registry, pool, srcPath, id, dstProj)
	if err != nil {
		return nil, err
	}
	if dryRun {
		plan.record.DryRun = true
		return &plan.record, nil
	}
	seq, err := plan.execute(ctx, pool)
	if err != nil {
		return nil, err
	}
	landed := *plan.moved
	landed.Seq = seq
	plan.record.NewRef = moveRef(plan.mc.dst.Project, &landed)
	return &plan.record, nil
}

// moveRef renders project/T-NNNN, falling back to the bare id.
func moveRef(project string, t *core.Task) string {
	if project == "" {
		return taskDisplayID(t)
	}
	return project + "/" + taskDisplayID(t)
}

func planTaskMove(
	ctx context.Context, registry *storage.SQLiteStorage, pool *dbPool,
	srcPath, id string, dstProj *core.RegisteredProject,
) (*movePlan, error) {
	srcStore, err := pool.open(srcPath)
	if err != nil {
		return nil, err
	}
	dstStore, err := pool.open(dstProj.DBPath)
	if err != nil {
		return nil, err
	}
	task, err := srcStore.GetTaskByIDAnyProject(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read task: %w", err)
	}
	if task == nil {
		return nil, fmt.Errorf("task %s not found", id)
	}

	mc := &moveCtx{
		ctx: ctx, registry: registry, pool: pool, movedID: task.ID,
		src: moveLoc{DB: normDBPath(srcPath), Project: taskProject(task)},
		dst: moveLoc{DB: normDBPath(dstProj.DBPath), Project: dstProj.ProjectID},
	}
	if mc.src.Project == "" {
		return nil, errors.New("task belongs to no project; nothing can reference it by project, so it cannot be moved")
	}
	if mc.src == mc.dst {
		return nil, fmt.Errorf("already in project %q", mc.dst.Project)
	}
	sameDB := mc.src.DB == mc.dst.DB
	if !sameDB {
		exists, err := dstStore.TaskIDExists(ctx, task.ID)
		if err != nil {
			return nil, fmt.Errorf("check target id: %w", err)
		}
		if exists {
			return nil, fmt.Errorf("target database already holds a task with id %s", task.ID)
		}
	}

	var warnings []string
	moved := cloneTaskForMove(task)
	moved.ProjectID = &mc.dst.Project
	moved.Seq = 0
	if task.TrackID != nil && *task.TrackID != "" {
		keep := false
		if !sameDB {
			p, ok, err := dstStore.TrackProjectID(ctx, *task.TrackID)
			if err != nil {
				return nil, fmt.Errorf("look up track: %w", err)
			}
			keep = ok && p == mc.dst.Project
		}
		if !keep {
			warnings = append(warnings, fmt.Sprintf(
				"track %s is absent from project %q; track link dropped", *task.TrackID, mc.dst.Project))
			moved.TrackID = nil
		}
	}

	outRefs, outRewrites, err := mc.planOutbound(task)
	if err != nil {
		return nil, err
	}
	moved.SetBlockedBy(outRefs)

	dbs, err := reachableDBs(ctx, registry, srcPath, dstProj.DBPath)
	if err != nil {
		return nil, err
	}
	edits, err := mc.planInbound(dbs)
	if err != nil {
		return nil, err
	}

	logs, err := srcStore.TaskLogsRaw(ctx, mc.src.Project, task.ID)
	if err != nil {
		return nil, fmt.Errorf("list holders: %w", err)
	}
	next, err := dstStore.PeekNextTaskSeq(ctx, mc.dst.Project)
	if err != nil {
		return nil, fmt.Errorf("read logs: %w", err)
	}
	preview := *moved
	preview.Seq = next

	rec := moveRecord{
		ID:          task.ID,
		OldRef:      moveRef(mc.src.Project, task),
		NewRef:      moveRef(mc.dst.Project, &preview),
		FromProject: mc.src.Project,
		ToProject:   mc.dst.Project,
		Edges:       outRewrites,
		Warnings:    warnings,
	}
	for _, e := range edits {
		rec.Edges = append(rec.Edges, e.rewrites...)
	}
	return &movePlan{
		mc: mc, srcStore: srcStore, dstStore: dstStore, orig: task, moved: moved,
		logs: logs, edits: edits, record: rec,
	}, nil
}

func cloneTaskForMove(t *core.Task) *core.Task {
	c := *t
	if t.Meta != nil {
		c.Meta = make(map[string]interface{}, len(t.Meta))
		for k, v := range t.Meta {
			c.Meta[k] = v
		}
	}
	return &c
}

// warnPendingMoves tells a dry run that an interrupted move is waiting to
// be settled by the next real run.
func warnPendingMoves(ctx context.Context, cmd *cobra.Command) {
	st, err := openJournalStore()
	if err != nil {
		return
	}
	if objs, err := st.List(ctx, journalKeyPrefix); err == nil && len(objs) > 0 {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(),
			"Warning: %d interrupted move(s) pending; the next real run resumes or reverts them\n", len(objs))
	}
}

func writeMoveRecords(cmd *cobra.Command, recs []moveRecord) error {
	w := cmd.OutOrStdout()
	switch viper.GetString("output.format") {
	case formatJSON:
		if recs == nil {
			recs = []moveRecord{}
		}
		out, err := json.MarshalIndent(map[string]any{"moved": recs}, "", "  ")
		if err != nil {
			return fmt.Errorf("encode json: %w", err)
		}
		_, err = fmt.Fprintln(w, string(out))
		return fmt.Errorf("write output: %w", err)
	}
	for _, r := range recs {
		verb := "Moved"
		if r.DryRun {
			verb = "Dry run — would move"
		}
		_, _ = fmt.Fprintf(w, "%s %s -> %s\n", verb, r.OldRef, r.NewRef)
		for _, e := range r.Edges {
			_, _ = fmt.Fprintf(w, "  blocked_by %s: %s -> %s\n", e.Holder, e.Old, e.New)
		}
		for _, warn := range r.Warnings {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s\n", warn)
		}
	}
	return nil
}
