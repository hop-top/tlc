package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"hop.top/kit/go/core/util"
	"hop.top/tlc/internal/core"
)

// Path returns the database file this handle was opened on.
func (s *SQLiteStorage) Path() string { return s.dbPath }

// GetTaskByIDAnyProject returns the row whose primary key is id,
// regardless of project and of the caller's working directory. The id
// column is a global primary key, so at most one row matches. Returns
// nil, nil when absent.
func (s *SQLiteStorage) GetTaskByIDAnyProject(ctx context.Context, id string) (*core.Task, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE id = ?", id)
	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

// ListTasksWithBlockedBy returns every task, archived included and every
// project, whose meta carries a blocked_by key. A coarse LIKE prefilter;
// callers inspect Task.BlockedBy for the real answer.
func (s *SQLiteStorage) ListTasksWithBlockedBy(ctx context.Context) ([]*core.Task, error) {
	rows, err := s.db.QueryContext(
		ctx, "SELECT "+taskColumns+" FROM tasks WHERE meta LIKE '%blocked_by%'",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query blocked tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []*core.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate blocked tasks: %w", err)
	}
	return out, nil
}

// TaskLogsRaw returns the log rows of one task in insertion order,
// ignoring the caller's working directory.
func (s *SQLiteStorage) TaskLogsRaw(ctx context.Context, projectID, taskID string) ([]*core.LogEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, task_id, timestamp, by, action, note, meta FROM task_logs
		 WHERE task_id = ? AND COALESCE(project_id, '') = ? ORDER BY id`,
		taskID, projectID)
	if err != nil {
		return nil, fmt.Errorf("failed to query logs: %w", err)
	}
	defer func() { _ = rows.Close() }()
	return scanLogEntries(rows)
}

// InsertTaskWithLogs inserts task and its log entries in one transaction.
// A zero task.Seq allocates the next sequence of the task's project.
func (s *SQLiteStorage) InsertTaskWithLogs(ctx context.Context, task *core.Task, logs []*core.LogEntry) error {
	ctx = ctxOrBackground(ctx)
	if err := validateStatusWrite(task.Status); err != nil {
		return err
	}
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		row := encodeTask(task)
		if task.Seq == 0 {
			seq, err := allocSeqInTx(ctx, tx, row.projectID)
			if err != nil {
				return fmt.Errorf("failed to allocate task sequence: %w", err)
			}
			task.Seq = int64(seq)
		}
		if _, err := tx.ExecContext(
			ctx, "INSERT INTO tasks ("+taskColumns+") VALUES ("+taskPlaceholders+")",
			row.insertArgs(task)...,
		); err != nil {
			return fmt.Errorf("failed to insert task: %w", err)
		}
		for _, l := range logs {
			if err := insertLogInTx(ctx, tx, row.projectID, task.ID, l); err != nil {
				return err
			}
		}
		return nil
	})
}

// RelocateOpts adjusts the log rows RelocateTask touches in the same
// transaction.
type RelocateOpts struct {
	// AddLog is inserted under the new project.
	AddLog *core.LogEntry
	// DropLogNote removes UPDATED log rows carrying exactly this note, so
	// a reverted move leaves no trace of its own entry.
	DropLogNote string
}

// RelocateTask moves the row task.ID from oldProjectID to task.ProjectID
// inside one database, writing the remaining fields of task (meta, track,
// ...) and re-homing its log rows. A zero task.Seq allocates the next
// sequence of the new project; a non-zero one is kept, which is how a
// failed move is undone.
func (s *SQLiteStorage) RelocateTask(
	ctx context.Context, task *core.Task, oldProjectID string, opts RelocateOpts,
) error {
	ctx = ctxOrBackground(ctx)
	newProject := encodeTask(task).projectID
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		if task.Seq == 0 {
			seq, err := allocSeqInTx(ctx, tx, newProject)
			if err != nil {
				return fmt.Errorf("failed to allocate task sequence: %w", err)
			}
			task.Seq = int64(seq)
		}
		res, err := tx.ExecContext(ctx,
			"UPDATE tasks SET project_id = ?, seq = ? WHERE id = ? AND project_id = ?",
			newProject, task.Seq, task.ID, oldProjectID)
		if err != nil {
			return fmt.Errorf("failed to relocate task: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to get rows affected: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("task %s not found (project_id=%q)", task.ID, oldProjectID)
		}
		if err := updateTaskInTx(ctx, tx, task); err != nil {
			return err
		}
		return rehomeLogsInTx(ctx, tx, task.ID, oldProjectID, newProject, opts)
	})
}

// rehomeLogsInTx moves a task's log rows to its new project and applies
// the optional log edits of RelocateOpts.
func rehomeLogsInTx(
	ctx context.Context, tx *sql.Tx, taskID, oldProject, newProject string, opts RelocateOpts,
) error {
	if _, err := tx.ExecContext(ctx,
		"UPDATE task_logs SET project_id = ? WHERE task_id = ? AND COALESCE(project_id, '') = ?",
		newProject, taskID, oldProject); err != nil {
		return fmt.Errorf("failed to relocate task logs: %w", err)
	}
	if opts.DropLogNote != "" {
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM task_logs WHERE task_id = ? AND COALESCE(project_id, '') = ? AND action = ? AND note = ?",
			taskID, newProject, core.ActionUpdated, opts.DropLogNote); err != nil {
			return fmt.Errorf("failed to drop move log: %w", err)
		}
	}
	if opts.AddLog != nil {
		if err := insertLogInTx(ctx, tx, newProject, taskID, opts.AddLog); err != nil {
			return err
		}
	}
	return nil
}

// DeleteTaskRows removes the task row and all its log rows, scoped to
// projectID and ignoring the caller's working directory.
func (s *SQLiteStorage) DeleteTaskRows(ctx context.Context, projectID, id string) error {
	ctx = ctxOrBackground(ctx)
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM task_logs WHERE task_id = ? AND COALESCE(project_id, '') = ?",
			id, projectID); err != nil {
			return fmt.Errorf("failed to delete task logs: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM tasks WHERE id = ? AND project_id = ?", id, projectID); err != nil {
			return fmt.Errorf("failed to delete task: %w", err)
		}
		return nil
	})
}

func insertLogInTx(ctx context.Context, tx *sql.Tx, projectID, taskID string, l *core.LogEntry) error {
	metaJSON, err := json.Marshal(l.Meta)
	if err != nil {
		return fmt.Errorf("failed to encode log meta: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO task_logs (project_id, task_id, timestamp, by, action, note, meta)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		projectID, taskID, util.FormatStorageTime(l.Timestamp), l.By, l.Action, l.Note, string(metaJSON),
	); err != nil {
		return fmt.Errorf("failed to insert log entry: %w", err)
	}
	return nil
}

// PeekNextTaskSeq reports the sequence the next task created in
// projectID would receive, without reserving it.
func (s *SQLiteStorage) PeekNextTaskSeq(ctx context.Context, projectID string) (int64, error) {
	if projectID == "" {
		projectID = "default"
	}
	var n int64
	err := s.db.QueryRowContext(ctx,
		"SELECT next_id FROM task_sequences WHERE project_id = ?", projectID).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 1, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to read task sequence: %w", err)
	}
	return n, nil
}

// TrackProjectID reports the project owning track id, ignoring the
// caller's working directory. ok is false when no such track exists.
func (s *SQLiteStorage) TrackProjectID(ctx context.Context, id string) (projectID string, ok bool, err error) {
	var p sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT project_id FROM tracks WHERE id = ?", id).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("failed to look up track: %w", err)
	}
	return p.String, true, nil
}
