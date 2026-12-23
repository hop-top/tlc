package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"hop.top/kit/go/core/util"
	"hop.top/tlc/internal/core"
	sqlite "modernc.org/sqlite"
)

// parseRFC3339 parses an RFC3339 timestamp string, returning an error
// instead of silently producing a zero time on invalid input. Delegates
// to util.ParseStorageTime so the returned time.Time is always
// UTC-normalised regardless of any offset in the stored string.
func parseRFC3339(s string) (time.Time, error) {
	return util.ParseStorageTime(s) //nolint:wrapcheck // thin alias; kit's parse error already names the offending timestamp
}

// project calls projector.ProjectTask if a projector is set, logging errors.
func (s *SQLiteStorage) project(task *core.Task) {
	if s.projector != nil {
		if err := s.projector.ProjectTask(task); err != nil {
			log.Printf("projector: failed to project task %s: %v", task.ID, err)
		}
	}
}

// unproject calls projector.RemoveTask if a projector is set, logging errors.
func (s *SQLiteStorage) unproject(taskID string) {
	if s.projector != nil {
		if err := s.projector.RemoveTask(taskID); err != nil {
			log.Printf("projector: failed to remove task %s: %v", taskID, err)
		}
	}
}

// Compile-time check: SQLiteStorage implements core.TaskReader.
var _ core.TaskReader = (*SQLiteStorage)(nil)

const (
	sqlOpLike    = "LIKE"
	sqlOrderASC  = "ASC"
	sqlOrderDESC = "DESC"
	sqlLimit     = " LIMIT ?"
)

type SQLiteStorage struct {
	db        *sql.DB
	dbPath    string
	writeLock sync.Mutex
	projector Projector
	registry  registryLink
}

// SetProjector attaches an optional Projector for filesystem projection.
// Nil projector = no-op (zero overhead when disabled).
func (s *SQLiteStorage) SetProjector(p Projector) {
	s.projector = p
}

func NewSQLiteStorage(path string) (*SQLiteStorage, error) {
	// One-time bootstrap: relocate any pre-existing db.*.bak files dropped
	// beside the live DB by older tlc versions into <dbDir>/.dbs/. Cheap
	// no-op when there are none.
	if path != "" {
		migrateOldBackups(filepath.Dir(path))
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite db: %w", err)
	}

	// Enable foreign keys
	if _, err := db.ExecContext(context.Background(), "PRAGMA foreign_keys = ON;"); err != nil {
		return nil, fmt.Errorf("failed to enable foreign keys: %w", err)
	}

	// Busy timeout first so every later statement waits on a lock; then WAL
	// mode for better concurrency.
	if _, err := db.ExecContext(context.Background(), "PRAGMA busy_timeout = 5000;"); err != nil {
		return nil, fmt.Errorf("failed to set busy timeout: %w", err)
	}
	if err := enableWAL(context.Background(), db, walSwitchTimeout, walSwitchInterval); err != nil {
		return nil, err
	}

	s := &SQLiteStorage{db: db, dbPath: path}
	if err := s.migrate(); err != nil {
		return nil, fmt.Errorf("failed to migrate db: %w", err)
	}

	return s, nil
}

// ctxOrBackground replaces a nil context with a usable one.
//
// A nil context reaching database/sql is not a clean error. sql.(*DB).conn
// takes db.mu and THEN evaluates `<-ctx.Done()`, so a nil ctx panics with
// the connection mutex still held; every later use of the pool — Close
// included — blocks on that mutex forever. The panic never surfaces and
// the process hangs, with a goroutine dump naming whoever was waiting
// rather than whoever passed nil.
//
// Callers should pass a real context and vet catches most that do not
// (SA1012), but the cost of the mistake is wildly out of proportion to
// it: two tests that passed nil were quarantined for months as an
// unexplained deadlock. Coercing here keeps a caller bug a caller bug.
func ctxOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

const (
	// walSwitchTimeout caps the time spent BETWEEN retries of the first-open
	// WAL switch. SQLite returns BUSY there without consulting busy_timeout
	// when racing opens would deadlock, so a short retry resolves it. When
	// it does wait, each attempt can block up to busy_timeout (5 s) on top,
	// so the true worst case is walSwitchTimeout plus one busy_timeout.
	walSwitchTimeout = 2 * time.Second
	// walSwitchInterval is the backoff between those retries.
	walSwitchInterval = 10 * time.Millisecond

	// SQLite primary result codes treated as retryable (extended codes
	// carry the primary code in the low byte).
	sqliteBusy   = 5
	sqliteLocked = 6
)

// walDB is the slice of *sql.DB enableWAL needs (a seam for tests).
type walDB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// enableWAL puts the database in WAL mode. WAL is persistent, so an
// already-WAL database skips the switch. The switch itself is retried on
// SQLITE_BUSY / SQLITE_LOCKED only (see walSwitchTimeout for the bound);
// any other error fails at once. The backoff honors ctx.
func enableWAL(ctx context.Context, db walDB, timeout, interval time.Duration) error {
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&mode); err != nil {
		return fmt.Errorf("failed to read journal mode: %w", err)
	}
	if strings.EqualFold(mode, "wal") {
		return nil
	}
	deadline := time.Now().Add(timeout)
	for {
		_, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL;")
		if err == nil {
			return nil
		}
		if !isBusy(err) || !time.Now().Add(interval).Before(deadline) {
			return fmt.Errorf("failed to enable WAL mode: %w", err)
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("failed to enable WAL mode: %w", errors.Join(err, ctx.Err()))
		case <-timer.C:
		}
	}
}

// isBusy reports whether err is the driver's SQLITE_BUSY or SQLITE_LOCKED,
// extended codes included.
func isBusy(err error) bool {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return false
	}
	switch se.Code() & 0xff {
	case sqliteBusy, sqliteLocked:
		return true
	}
	return false
}

func (s *SQLiteStorage) withWriteTransaction(ctx context.Context, fn func(*sql.Tx) error) error {
	ctx = ctxOrBackground(ctx)

	s.writeLock.Lock()
	defer s.writeLock.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}

	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("rollback failed after error %v: %w", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit transaction: %w", err)
	}
	return nil
}

func (s *SQLiteStorage) CreateTask(ctx context.Context, task *core.Task) error {
	// Normalised here, not only inside withWriteTransaction: the closure
	// below CAPTURES this ctx and hands it to allocSeqInTx, so coercing
	// the transaction helper's local copy alone still lets a nil reach
	// database/sql one frame deeper.
	ctx = ctxOrBackground(ctx)

	if err := validateStatusWrite(task.Status); err != nil {
		return err
	}

	if err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		// encodeTask coalesces a nil ProjectID to "" for consistent scoping.
		row := encodeTask(task)

		// Allocate a sequence number for the T-NNNN+ display alias if one
		// hasn't already been assigned. Allocation runs in the same write
		// transaction as the insert so concurrent creates can never collide
		// on (project_id, seq).
		if task.Seq == 0 {
			seq, err := allocSeqInTx(ctx, tx, row.projectID)
			if err != nil {
				return fmt.Errorf("failed to allocate task sequence: %w", err)
			}
			task.Seq = int64(seq)
		}

		_, err := tx.ExecContext(
			ctx, "INSERT INTO tasks ("+taskColumns+") VALUES ("+taskPlaceholders+")",
			row.insertArgs(task)...,
		)
		if err != nil {
			return fmt.Errorf("failed to insert task: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}

	s.project(task)
	return nil
}

func (s *SQLiteStorage) GetTask(ctx context.Context, id string) (*core.Task, error) {
	ctx = ctxOrBackground(ctx)

	proj := core.DetectProject()
	var row *sql.Row
	if proj != nil && proj.InProject && proj.ProjectID != "" {
		row = s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE id = ? AND project_id = ?", id, proj.ProjectID)
	} else {
		// Prefer the global bucket (project_id='') over project-scoped rows so that
		// tasks created outside any project context are consistently resolved even
		// when sync has duplicated them into project-specific rows.
		row = s.db.QueryRowContext(ctx, "SELECT "+taskColumns+" FROM tasks WHERE id = ? ORDER BY CASE WHEN project_id = '' THEN 0 ELSE 1 END LIMIT 1", id)
	}

	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

// TaskIDExists reports whether any row exists with the given task ID,
// regardless of project_id. Useful for sync-projection paths that need
// to detect "id already known" without caring about which project bucket
// it lives in (the tasks.id column is a global PRIMARY KEY).
func (s *SQLiteStorage) TaskIDExists(ctx context.Context, id string) (bool, error) {
	var n int
	err := s.db.QueryRowContext(
		ctx, "SELECT 1 FROM tasks WHERE id = ? LIMIT 1", id,
	).Scan(&n)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to probe task id %q: %w", id, err)
	}
	return true, nil
}

func (s *SQLiteStorage) GetTaskInProject(ctx context.Context, id, projectID string) (*core.Task, error) {
	row := s.db.QueryRowContext(
		ctx, "SELECT "+taskColumns+" FROM tasks WHERE id = ? AND project_id = ?", id, projectID,
	)

	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

// GetTaskInProjectBySeq retrieves the task whose display alias seq is seq
// in exactly projectID. Unlike GetTaskBySeq it does not consult the
// working directory's project, so it answers for any project in this
// database.
func (s *SQLiteStorage) GetTaskInProjectBySeq(ctx context.Context, projectID string, seq int64) (*core.Task, error) {
	row := s.db.QueryRowContext(
		ctx, "SELECT "+taskColumns+" FROM tasks WHERE project_id = ? AND seq = ?", projectID, seq,
	)

	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

// GetTaskBySeq retrieves a task by its (project_id, seq) display alias.
// Uses the same code path as GetTask once the typeid is resolved so
// query semantics, column scanning, and project scoping stay consistent.
//
// projectID is matched against tasks.project_id literally — empty string
// hits the global bucket; non-empty matches that exact project. Note that
// task_sequences uses "default" as the storage key for the empty-project
// bucket but tasks.project_id stores empty string, so seq lookup queries
// the latter directly.
func (s *SQLiteStorage) GetTaskBySeq(ctx context.Context, projectID string, seq int64) (*core.Task, error) {
	var id string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id FROM tasks WHERE project_id = ? AND seq = ?`,
		projectID, seq,
	).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup task by seq: %w", err)
	}
	return s.GetTask(ctx, id)
}

func (s *SQLiteStorage) UpdateTask(ctx context.Context, task *core.Task) error {
	if err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		return updateTaskInTx(ctx, tx, task)
	}); err != nil {
		return err
	}

	s.project(task)
	return nil
}

func (s *SQLiteStorage) UpdateTaskWithLog(ctx context.Context, task *core.Task, entry *core.LogEntry) error {
	if err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		if err := updateTaskInTx(ctx, tx, task); err != nil {
			return err
		}

		projectID := ""
		if task.ProjectID != nil {
			projectID = *task.ProjectID
		}

		// Add Log
		logMetaJSON, _ := json.Marshal(entry.Meta)

		_, err := tx.ExecContext(
			ctx, `
			INSERT INTO task_logs (project_id, task_id, timestamp, by, action, note, meta)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			projectID, entry.TaskID, util.FormatStorageTime(entry.Timestamp), entry.By, entry.Action, entry.Note, string(logMetaJSON),
		)
		if err != nil {
			return fmt.Errorf("failed to insert log entry: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}

	s.project(task)
	return nil
}

// buildFilterClauses converts FieldFilter groups into SQL WHERE clauses and args.
//
// Field names are identifiers, which cannot be bound as parameters, so each
// is resolved through the task field allowlist (see task_fields.go) before
// it is placed in a clause; a field outside it fails the whole query with
// core.ErrInvalidFilterField. Values always travel as bound args.
func buildFilterClauses(filters []core.FieldFilter) ([]string, []any, error) {
	fieldGroups, err := groupFiltersByField(filters)
	if err != nil {
		return nil, nil, err
	}

	var whereClauses []string
	var args []any
	for field, group := range fieldGroups {
		var groupClauses []string
		for _, f := range group {
			clause, cargs := filterClause(field, f)
			groupClauses = append(groupClauses, clause)
			args = append(args, cargs...)
		}
		if len(groupClauses) > 0 {
			whereClauses = append(whereClauses,
				"("+strings.Join(groupClauses, " OR ")+")")
		}
	}
	return whereClauses, args, nil
}

// groupFiltersByField buckets filters by their canonical field name,
// rejecting any field outside the allowlist. The keys of the result are
// allowlisted names, so they are safe to place in a clause; the caller's
// spelling never is.
func groupFiltersByField(filters []core.FieldFilter) (map[string][]core.FieldFilter, error) {
	groups := make(map[string][]core.FieldFilter)
	for _, f := range filters {
		canonical, ok := resolveTaskField(f.Field)
		if !ok {
			return nil, invalidFieldError(core.ErrInvalidFilterField, f.Field)
		}
		f.Field = canonical
		groups[canonical] = append(groups[canonical], f)
	}
	return groups, nil
}

// filterClause renders one filter on an allowlisted field as a clause and
// its bound args.
func filterClause(field string, f core.FieldFilter) (string, []any) {
	if field == fieldStatus {
		if clause, cargs, ok := statusFilterClause(f.Operator, f.Value); ok {
			return clause, cargs
		}
	}
	if field == "tags" && f.Operator == core.OpContains {
		return "EXISTS (SELECT 1 FROM json_each(tasks.tags) WHERE value = ?)", []any{f.Value}
	}
	if f.Operator == core.OpIn {
		vals := strings.Split(fmt.Sprintf("%v", f.Value), ",")
		placeholders := make([]string, len(vals))
		args := make([]any, len(vals))
		for i, v := range vals {
			placeholders[i] = "?"
			args[i] = strings.TrimSpace(v)
		}
		return fmt.Sprintf("%s IN (%s)", field, strings.Join(placeholders, ",")), args
	}

	op, value := filterComparison(f)
	if value == nil {
		if op == "=" {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", field, field), nil
		}
		return fmt.Sprintf("(%s IS NOT NULL AND %s != '')", field, field), nil
	}
	return fmt.Sprintf("%s %s ?", field, op), []any{value}
}

// filterComparison maps a filter's operator to its SQL comparison and
// returns the value to bind, with the LIKE wildcards the pattern
// operators need. Both results are constants or the caller's value; no
// caller text becomes SQL.
func filterComparison(f core.FieldFilter) (op string, value any) {
	value = f.Value
	switch f.Operator {
	case core.OpNotEq:
		return "!=", value
	case core.OpGt:
		return ">", value
	case core.OpGte:
		return ">=", value
	case core.OpLt:
		return "<", value
	case core.OpLte:
		return "<=", value
	case core.OpContains:
		return sqlOpLike, "%" + fmt.Sprintf("%v", value) + "%"
	case core.OpStart:
		return sqlOpLike, fmt.Sprintf("%v", value) + "%"
	case core.OpEnd:
		return sqlOpLike, "%" + fmt.Sprintf("%v", value)
	}
	return "=", value
}

// scanLogEntries iterates sql.Rows and returns parsed LogEntry slices.
func scanLogEntries(rows *sql.Rows) ([]*core.LogEntry, error) {
	var entries []*core.LogEntry
	for rows.Next() {
		var entry core.LogEntry
		var timestampStr string
		var metaStr sql.NullString
		if err := rows.Scan(
			&entry.ID, &entry.TaskID, &timestampStr,
			&entry.By, &entry.Action, &entry.Note, &metaStr,
		); err != nil {
			return nil, fmt.Errorf("failed to scan log row: %w", err)
		}
		entry.Timestamp, _ = util.ParseStorageTime(timestampStr)
		if metaStr.Valid {
			if err := json.Unmarshal([]byte(metaStr.String), &entry.Meta); err != nil {
				return nil, fmt.Errorf("failed to unmarshal meta: %w", err)
			}
		}
		entries = append(entries, &entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate log rows: %w", err)
	}
	return entries, nil
}

// rankedSortColumns maps a SortBy field to the vocabulary carried on the
// query for it. A table rather than a branch per field: the ORDER BY
// construction below is identical for both, and the version of this that
// existed for priority alone is why "sort by effort" stayed a text sort.
//
// Both columns hold a value from a user-declared vocabulary whose
// declaration order is its rank order; any future such column joins by
// adding a row here.
var rankedSortColumns = map[string]func(core.Query) []string{
	"priority": func(q core.Query) []string { return q.PriorityOrder },
	"effort":   func(q core.Query) []string { return q.EffortOrder },
}

// vocabRankOrder builds the ORDER BY fragment that sorts a vocabulary
// column by RANK rather than by its text, plus its bind args. Returns an
// empty expression when it does not apply, leaving the caller on the
// plain column sort.
//
// It applies only when col names a ranked column and the matching
// vocabulary is supplied. A priority vocabulary of URGENT/NORMAL/LATER
// sorts to LATER, NORMAL, URGENT as text — exactly backwards — while the
// built-in P0..P3 sorts correctly by accident, which is why the plain
// column sort survived this long. Effort had no such accident: the
// built-in XS, S, M, L, XL sorts to L, M, S, XL, XS as text.
//
// The unset value is pinned last in BOTH directions by a separate leading
// term, so reversing the direction reverses the ranked tasks without
// promoting the un-set ones to the top. Ranks are bound as parameters
// rather than interpolated: the values come from a user's config file.
// The COLUMN name is interpolated, but only ever from the keys of
// rankedSortColumns, never from the caller's string.
func vocabRankOrder(col string, query core.Query, order string) (string, []any) {
	vocabFor, ok := rankedSortColumns[col]
	if !ok {
		return "", nil
	}
	vocab := vocabFor(query)
	if len(vocab) == 0 {
		return "", nil
	}

	var b strings.Builder
	args := make([]any, 0, len(vocab)+1)

	// Unset last, regardless of direction.
	fmt.Fprintf(&b,
		"CASE WHEN %s IS NULL OR %s = '' THEN 1 ELSE 0 END ASC, CASE %s",
		col, col, col)
	for i, name := range vocab {
		b.WriteString(" WHEN ? THEN ?")
		args = append(args, name, i)
	}
	// Unranked but non-empty values (a value written before the
	// vocabulary was renamed) sort after every ranked one, ahead of
	// unset, and stay visible rather than silently collapsing into
	// rank 0 alongside the first declared value.
	b.WriteString(" ELSE ? END ")
	args = append(args, len(vocab))
	b.WriteString(order)
	return b.String(), args
}

func (s *SQLiteStorage) ListTasks(ctx context.Context, query core.Query) ([]*core.Task, error) {
	sqlQuery := "SELECT " + taskColumns + " FROM tasks"

	whereClauses, args, err := buildTaskWhereClauses(query)
	if err != nil {
		return nil, err
	}

	if len(whereClauses) > 0 {
		sqlQuery += " WHERE " + strings.Join(whereClauses, " AND ")
	}

	// Sorting
	var orderParts []string
	if query.StatusPriority != "" {
		prio := expandStatusNames([]string{query.StatusPriority})
		orderParts = append(orderParts,
			"CASE WHEN "+statusColumn()+" IN ("+placeholderList(len(prio))+") THEN 0 ELSE 1 END")
		for _, p := range prio {
			args = append(args, p)
		}
	}
	// Sort keys and direction are resolved through the allowlist in
	// task_fields.go; nothing from the caller's string reaches the
	// statement as text.
	terms, termArgs, err := taskOrderTerms(query)
	if err != nil {
		return nil, err
	}
	orderParts = append(orderParts, terms...)
	args = append(args, termArgs...)
	sqlQuery += " ORDER BY " + strings.Join(orderParts, ", ")

	// Pagination
	if query.Limit > 0 {
		sqlQuery += sqlLimit
		args = append(args, query.Limit)
	}
	if query.Offset > 0 {
		sqlQuery += " OFFSET ?"
		args = append(args, query.Offset)
	}

	rows, err := s.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tasks []*core.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate task rows: %w", err)
	}
	return tasks, nil
}

func (s *SQLiteStorage) AddLog(ctx context.Context, entry *core.LogEntry) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		metaJSON, _ := json.Marshal(entry.Meta)

		// Get project_id from task
		var projectID sql.NullString
		proj := core.DetectProject()
		if proj != nil && proj.InProject && proj.ProjectID != "" {
			err := tx.QueryRowContext(ctx, "SELECT project_id FROM tasks WHERE id = ? AND project_id = ?", entry.TaskID, proj.ProjectID).Scan(&projectID)
			if err != nil {
				return fmt.Errorf("failed to get project_id: %w", err)
			}
		} else {
			err := tx.QueryRowContext(ctx, "SELECT project_id FROM tasks WHERE id = ?", entry.TaskID).Scan(&projectID)
			if err != nil {
				return fmt.Errorf("failed to get project_id: %w", err)
			}
		}

		_, err := tx.ExecContext(
			ctx, `
			INSERT INTO task_logs (project_id, task_id, timestamp, by, action, note, meta)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			projectID, entry.TaskID, util.FormatStorageTime(entry.Timestamp), entry.By, entry.Action, entry.Note, string(metaJSON),
		)
		if err != nil {
			return fmt.Errorf("failed to insert log entry: %w", err)
		}
		return nil
	})
}

// UpdateLogNote rewrites the note and meta of an existing log entry.
// Used by `tlc task update --amend` to edit the most recent log in
// place. Returns an error if the log row does not exist.
func (s *SQLiteStorage) UpdateLogNote(ctx context.Context, logID int64, note string, meta map[string]any) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		metaJSON, err := json.Marshal(meta)
		if err != nil {
			return fmt.Errorf("failed to marshal log meta: %w", err)
		}
		res, err := tx.ExecContext(
			ctx, `
			UPDATE task_logs SET note = ?, meta = ? WHERE id = ?`,
			note, string(metaJSON), logID,
		)
		if err != nil {
			return fmt.Errorf("failed to update log entry: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to read rows affected: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("log entry %d not found", logID)
		}
		return nil
	})
}

// GetLogs returns a task's log entries. Ties on timestamp are broken by
// id: the column is RFC3339 TEXT at one-second resolution, so rows
// written inside the same second compare equal and ordering by timestamp
// alone leaves their order to SQLite. id is INTEGER PRIMARY KEY
// AUTOINCREMENT, hence a strictly monotonic stand-in for insertion order,
// which makes "newest" deterministic for callers that take the first row.
func (s *SQLiteStorage) GetLogs(ctx context.Context, taskID string, sortDirection string) ([]*core.LogEntry, error) {
	order := "DESC"
	if strings.ToUpper(sortDirection) == sqlOrderASC {
		order = sqlOrderASC
	}
	proj := core.DetectProject()
	var query string
	var rows *sql.Rows
	var err error
	if proj != nil && proj.InProject && proj.ProjectID != "" {
		query = fmt.Sprintf("SELECT id, task_id, timestamp, by, action, note, meta FROM task_logs WHERE task_id = ? AND project_id = ? ORDER BY timestamp %s, id %s", order, order)
		rows, err = s.db.QueryContext(ctx, query, taskID, proj.ProjectID)
	} else {
		query = fmt.Sprintf("SELECT id, task_id, timestamp, by, action, note, meta FROM task_logs WHERE task_id = ? ORDER BY timestamp %s, id %s", order, order)
		rows, err = s.db.QueryContext(ctx, query, taskID)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to query logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanLogEntries(rows)
}

func (s *SQLiteStorage) DeleteTask(ctx context.Context, id string) error {
	if err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		proj := core.DetectProject()
		if proj != nil && proj.InProject && proj.ProjectID != "" {
			_, err := tx.ExecContext(ctx, "DELETE FROM tasks WHERE id = ? AND project_id = ?", id, proj.ProjectID)
			if err != nil {
				return fmt.Errorf("failed to delete task: %w", err)
			}
			return nil
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM tasks WHERE id = ?", id)
		if err != nil {
			return fmt.Errorf("failed to delete task: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}

	s.unproject(id)
	return nil
}

func (s *SQLiteStorage) FindTaskByOrigin(ctx context.Context, system, originID string) (*core.Task, error) {
	sqlQuery := "SELECT " + taskColumns + ` FROM tasks
		WHERE origin_system = ? AND json_extract(meta, '$.origin_id') = ?
		LIMIT 1`
	row := s.db.QueryRowContext(ctx, sqlQuery, system, originID)

	task, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to scan task by origin: %w", err)
	}
	return task, nil
}

func (s *SQLiteStorage) ArchiveTasks(ctx context.Context, threshold time.Duration) (int64, error) {
	cutoff := time.Now().UTC().Add(-threshold).Format(time.RFC3339)

	// The statuses that archive: built-in terminals, spelled as stored
	// (legacy rows included under the default vocabulary).
	names := []string{"DONE", "SKIPPED"}
	if usesDefaultVocabulary() {
		names = expandStatusNames([]string{string(core.StatusDone), string(core.StatusCancelled)})
	}
	done := make([]any, len(names))
	for i, n := range names {
		done[i] = n
	}

	var count int64
	err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(
			ctx, `
			UPDATE tasks 
			SET archived = 1 
			WHERE archived = 0 
			AND `+statusColumn()+` IN (`+placeholderList(len(done))+`)
			AND updated_at < ?`,
			append(append([]any{}, done...), cutoff)...,
		)
		if err != nil {
			return fmt.Errorf("failed to archive tasks: %w", err)
		}
		count, _ = res.RowsAffected()
		return nil
	})

	return count, err
}

func (s *SQLiteStorage) GetTasksNeedingPush(ctx context.Context) ([]*core.Task, error) {
	// The SQL clause is the cheap superset: an origin system, not
	// archived, and never synced or saved since. Every content change
	// bumps updated_at, so nothing that needs a push is filtered out
	// here; Task.NeedsPush then decides by content hash, dropping the
	// saves that moved updated_at without moving anything a remote sees.
	sqlQuery := "SELECT " + taskColumns + ` FROM tasks
		WHERE origin_system IS NOT NULL AND origin_system != ''
		AND (last_sync_at IS NULL OR updated_at > last_sync_at)
		AND archived = 0`
	rows, err := s.db.QueryContext(ctx, sqlQuery)
	if err != nil {
		return nil, fmt.Errorf("failed to query tasks needing push: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tasks []*core.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if !task.NeedsPush() {
			continue
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate tasks needing push: %w", err)
	}
	return tasks, nil
}

func (s *SQLiteStorage) ListLogs(ctx context.Context, query core.LogQuery) ([]*core.LogEntry, error) {
	sqlQuery := "SELECT id, task_id, timestamp, by, action, note, meta FROM task_logs"
	var args []interface{}
	whereClauses := []string{}

	if query.TaskID != "" {
		whereClauses = append(whereClauses, "task_id = ?")
		args = append(args, query.TaskID)
	}
	if query.Action != "" {
		whereClauses = append(whereClauses, "action = ?")
		args = append(args, query.Action)
	}
	if query.By != "" {
		whereClauses = append(whereClauses, "by = ?")
		args = append(args, query.By)
	}

	// Temporal filters (T-1381). task_logs.timestamp is stored as
	// RFC3339 TEXT (see AddLog and UpdateTaskWithLog write paths).
	// util.FormatStorageTime emits UTC RFC3339, which — combined with
	// T-1383's sweep that routes every write through the same primitive
	// — yields a lexicographically comparable boundary value safe for
	// `>=` / `<=` against the column.
	if query.Since != nil {
		whereClauses = append(whereClauses, "timestamp >= ?")
		args = append(args, util.FormatStorageTime(*query.Since))
	}
	if query.Until != nil {
		whereClauses = append(whereClauses, "timestamp <= ?")
		args = append(args, util.FormatStorageTime(*query.Until))
	}

	if len(whereClauses) > 0 {
		sqlQuery += " WHERE " + strings.Join(whereClauses, " AND ") //nolint:gosec // G202: whereClauses built from validated field names
	}

	order := "DESC"
	if strings.ToLower(query.SortDirection) == "asc" {
		order = "ASC"
	}
	// id breaks timestamp ties deterministically — see GetLogs. This
	// matters most for Limit 1 reads (amendLatestLogNote), where an
	// arbitrary tie-winner means rewriting the wrong log row.
	sqlQuery += " ORDER BY timestamp " + order + ", id " + order

	if query.Limit > 0 {
		sqlQuery += " LIMIT ?"
		args = append(args, query.Limit)
	}
	if query.Offset > 0 {
		sqlQuery += " OFFSET ?"
		args = append(args, query.Offset)
	}

	rows, err := s.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query logs: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanLogEntries(rows)
}

func (s *SQLiteStorage) GetNextSequenceID(ctx context.Context, projectID string) (int, error) {
	var nextID int
	err := s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		var err error
		nextID, err = allocSeqInTx(ctx, tx, projectID)
		return err
	})
	return nextID, err
}

// allocSeqInTx reserves the next monotonically increasing sequence number
// for projectID inside the given transaction. The seq → display-alias mapping
// is "T-<seq>" with at-least-4-digit zero-padding (e.g. T-0042, T-12345).
//
// Empty projectID is normalized to "default" so the global bucket has its
// own counter row. The increment must happen in the same tx as the INSERT
// that consumes the value to avoid (project_id, seq) collisions under
// concurrent creates.
func allocSeqInTx(ctx context.Context, tx *sql.Tx, projectID string) (int, error) {
	return allocCounterSeqInTx(ctx, tx, "task_sequences", "sequence", projectID)
}

// allocTrackSeqInTx reserves the next monotonically increasing sequence
// number for projectID inside the given transaction. Mirrors
// allocSeqInTx, against the track_sequences counter table.
//
// Empty projectID is normalized to "default" so the global bucket has its
// own counter row — the same storage key task_sequences uses. Note that
// tracks.project_id itself stores the empty string, so seq lookups query
// that column directly rather than the normalized key.
//
// The increment must happen in the same tx as the INSERT that consumes
// the value to avoid (project_id, seq) collisions under concurrent
// creates.
func allocTrackSeqInTx(ctx context.Context, tx *sql.Tx, projectID string) (int, error) {
	return allocCounterSeqInTx(ctx, tx, "track_sequences", "track sequence", projectID)
}

// allocCounterSeqInTx implements the shared reserve-and-bump against a
// (project_id, next_id) counter table. table is an internal literal, never
// caller input, so interpolating it into the statements is safe. label
// names the counter in returned errors.
func allocCounterSeqInTx(
	ctx context.Context,
	tx *sql.Tx,
	table string,
	label string,
	projectID string,
) (int, error) {
	projectID = sequenceKey(projectID)

	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
		INSERT OR IGNORE INTO %s (project_id, next_id)
		VALUES (?, 1)
	`, table), projectID); err != nil {
		return 0, fmt.Errorf("ensure %s row: %w", label, err)
	}

	var nextID int
	if err := tx.QueryRowContext(
		ctx,
		fmt.Sprintf(`SELECT next_id FROM %s WHERE project_id = ?`, table), projectID,
	).Scan(&nextID); err != nil {
		return 0, fmt.Errorf("read %s: %w", label, err)
	}

	if _, err := tx.ExecContext(
		ctx,
		fmt.Sprintf(`UPDATE %s SET next_id = next_id + 1 WHERE project_id = ?`, table), projectID,
	); err != nil {
		return 0, fmt.Errorf("bump %s: %w", label, err)
	}

	return nextID, nil
}

func (s *SQLiteStorage) RegisterProject(ctx context.Context, projectID, dbPath, spaceURI, label string) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := tx.ExecContext(
			ctx, `
			INSERT OR REPLACE INTO projects (project_id, db_path, space_uri, label, registered_at, last_seen_at, status)
			VALUES (?, ?, ?, ?, ?, ?, 'active')`,
			projectID, dbPath, spaceURI, label, now, now,
		)
		if err != nil {
			return fmt.Errorf("failed to register project: %w", err)
		}
		return nil
	})
}

func (s *SQLiteStorage) LookupProject(ctx context.Context, projectID string) (*core.RegisteredProject, error) {
	row := s.db.QueryRowContext(
		ctx,
		"SELECT project_id, db_path, space_uri, label, registered_at, last_seen_at, status FROM projects WHERE project_id = ?",
		projectID,
	)

	var p core.RegisteredProject
	var registeredAtStr, lastSeenAtStr string
	var spaceURI, label sql.NullString

	err := row.Scan(&p.ProjectID, &p.DBPath, &spaceURI, &label, &registeredAtStr, &lastSeenAtStr, &p.Status)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to scan project row: %w", err)
	}

	p.RegisteredAt, _ = util.ParseStorageTime(registeredAtStr)
	p.LastSeenAt, _ = util.ParseStorageTime(lastSeenAtStr)
	if spaceURI.Valid {
		p.SpaceURI = spaceURI.String
	}
	if label.Valid {
		p.Label = label.String
	}

	return &p, nil
}

func (s *SQLiteStorage) ListProjectsBySpace(ctx context.Context, spaceURI string) ([]core.RegisteredProject, error) {
	rows, err := s.db.QueryContext(
		ctx,
		"SELECT project_id, db_path, space_uri, label, registered_at, last_seen_at, status FROM projects WHERE space_uri = ? AND status = 'active'",
		spaceURI,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects by space: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanProjects(rows)
}

func (s *SQLiteStorage) ListAllProjects(ctx context.Context) ([]core.RegisteredProject, error) {
	rows, err := s.db.QueryContext(
		ctx,
		"SELECT project_id, db_path, space_uri, label, registered_at, last_seen_at, status FROM projects",
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query all projects: %w", err)
	}
	defer func() { _ = rows.Close() }()

	return scanProjects(rows)
}

func (s *SQLiteStorage) UpdateProjectPath(ctx context.Context, projectID, newDBPath string) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := tx.ExecContext(
			ctx,
			"UPDATE projects SET db_path = ?, last_seen_at = ? WHERE project_id = ?",
			newDBPath, now, projectID,
		)
		if err != nil {
			return fmt.Errorf("failed to update project path: %w", err)
		}
		return nil
	})
}

func (s *SQLiteStorage) DeleteProject(ctx context.Context, projectID string) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM projects WHERE project_id = ?", projectID)
		if err != nil {
			return fmt.Errorf("failed to delete project: %w", err)
		}
		return nil
	})
}

// ResolveProjectByShortname finds a project by shortname. It first
// tries an exact match on project_id, then falls back to matching
// the last path segment (e.g. "tlc" matches "hop-top/tlc"). If
// multiple projects match the suffix, returns an ambiguity error.
func (s *SQLiteStorage) ResolveProjectByShortname(ctx context.Context, shortname string) (*core.RegisteredProject, error) {
	// 1. Exact match
	p, err := s.LookupProject(ctx, shortname)
	if err != nil {
		return nil, err
	}
	if p != nil {
		return p, nil
	}

	// 2. Suffix match: project_id ends with "/<shortname>"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT project_id, db_path, space_uri, label, registered_at, last_seen_at, status
		 FROM projects
		 WHERE project_id LIKE '%/' || ? AND status = 'active'`,
		shortname,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to query projects by shortname: %w", err)
	}
	defer func() { _ = rows.Close() }()

	matches, err := scanProjects(rows)
	if err != nil {
		return nil, err
	}

	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return &matches[0], nil
	default:
		ids := make([]string, len(matches))
		for i, m := range matches {
			ids[i] = m.ProjectID
		}
		return nil, fmt.Errorf(
			"ambiguous shortname %q matches %d projects: %s; use full project ID",
			shortname, len(matches), strings.Join(ids, ", "),
		)
	}
}

func (s *SQLiteStorage) TouchProject(ctx context.Context, projectID string) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339)
		_, err := tx.ExecContext(
			ctx,
			"UPDATE projects SET last_seen_at = ? WHERE project_id = ?",
			now, projectID,
		)
		if err != nil {
			return fmt.Errorf("failed to touch project: %w", err)
		}
		return nil
	})
}

func scanProjects(rows *sql.Rows) ([]core.RegisteredProject, error) {
	var projects []core.RegisteredProject
	for rows.Next() {
		var p core.RegisteredProject
		var registeredAtStr, lastSeenAtStr string
		var spaceURI, label sql.NullString

		if err := rows.Scan(&p.ProjectID, &p.DBPath, &spaceURI, &label, &registeredAtStr, &lastSeenAtStr, &p.Status); err != nil {
			return nil, fmt.Errorf("failed to scan project row: %w", err)
		}

		p.RegisteredAt, _ = util.ParseStorageTime(registeredAtStr)
		p.LastSeenAt, _ = util.ParseStorageTime(lastSeenAtStr)
		if spaceURI.Valid {
			p.SpaceURI = spaceURI.String
		}
		if label.Valid {
			p.Label = label.String
		}

		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate project rows: %w", err)
	}
	return projects, nil
}

func (s *SQLiteStorage) ListAllTags(ctx context.Context) ([]string, error) {
	// SQLite 3.38+ supports JSON_EACH.
	// If older, we'd need to fetch all and parse in Go.
	query := `
		SELECT DISTINCT value
		FROM tasks, json_each(tasks.tags)
		WHERE tasks.archived = 0
	`
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to query tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tags []string
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, fmt.Errorf("failed to scan tag: %w", err)
		}
		tags = append(tags, tag)
	}
	return tags, nil
}

func (s *SQLiteStorage) Close() error {
	s.closeRegistry()
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("failed to close database: %w", err)
	}
	return nil
}

// GetTaskLogs returns log entries for a task, sorted newest-first.
// Satisfies core.TaskReader.
func (s *SQLiteStorage) GetTaskLogs(ctx context.Context, taskID string) ([]*core.LogEntry, error) {
	return s.GetLogs(ctx, taskID, "desc")
}
