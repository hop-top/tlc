package storage

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"

	"hop.top/kit/go/storage/sqlstore"
)

type migration struct {
	version int
	query   string
}

var migrations = []migration{
	{
		version: 1,
		query: `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY
		);

		CREATE TABLE IF NOT EXISTS tasks (
			project_id TEXT NOT NULL DEFAULT '',
			id TEXT NOT NULL,
			title TEXT NOT NULL,
			description TEXT,
			status TEXT NOT NULL,
			assigned_to TEXT,
			reference TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			meta TEXT,
			tags TEXT,
			origin_system TEXT,
			last_sync_at TEXT,
			archived INTEGER DEFAULT 0,
			PRIMARY KEY (project_id, id)
		);

		CREATE TABLE IF NOT EXISTS task_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			project_id TEXT,
			task_id TEXT NOT NULL,
			timestamp TEXT NOT NULL,
			by TEXT NOT NULL,
			action TEXT NOT NULL,
			note TEXT NOT NULL,
			meta TEXT,
			FOREIGN KEY (project_id, task_id) REFERENCES tasks(project_id, id) ON DELETE CASCADE
		);

		CREATE TABLE IF NOT EXISTS flow_runs (
			id TEXT PRIMARY KEY,
			flow_id TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at TEXT NOT NULL,
			ended_at TEXT,
			results TEXT
		);

		CREATE TABLE IF NOT EXISTS task_sequences (
			project_id TEXT PRIMARY KEY,
			next_id INTEGER DEFAULT 1
		);

		CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status);
		CREATE INDEX IF NOT EXISTS idx_tasks_assigned_to ON tasks(assigned_to);
		CREATE INDEX IF NOT EXISTS idx_tasks_created_at ON tasks(created_at);
		CREATE INDEX IF NOT EXISTS idx_tasks_origin_system ON tasks(origin_system);
		CREATE INDEX IF NOT EXISTS idx_tasks_archived ON tasks(archived);
		CREATE INDEX IF NOT EXISTS idx_tasks_project_id ON tasks(project_id);
		CREATE INDEX IF NOT EXISTS idx_task_logs_task_id ON task_logs(task_id);
		CREATE INDEX IF NOT EXISTS idx_task_logs_project_id ON task_logs(project_id);
		CREATE INDEX IF NOT EXISTS idx_flow_runs_flow_id ON flow_runs(flow_id);
		CREATE INDEX IF NOT EXISTS idx_flow_runs_status ON flow_runs(status);
		`,
	},
	{
		version: 2,
		query: `
		CREATE TABLE IF NOT EXISTS projects (
			project_id    TEXT PRIMARY KEY,
			db_path       TEXT NOT NULL,
			space_uri     TEXT,
			label         TEXT,
			registered_at TEXT NOT NULL,
			last_seen_at  TEXT NOT NULL,
			status        TEXT NOT NULL DEFAULT 'active'
		);

		CREATE INDEX IF NOT EXISTS idx_projects_space_uri ON projects(space_uri);
		CREATE INDEX IF NOT EXISTS idx_projects_status ON projects(status);
		`,
	},
	{
		version: 3,
		query:   `ALTER TABLE tasks ADD COLUMN effort TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 4,
		query:   `ALTER TABLE tasks ADD COLUMN priority TEXT NOT NULL DEFAULT '';`,
	},
	{
		version: 5,
		query: `
		ALTER TABLE tasks ADD COLUMN stale_timeout INTEGER;
		ALTER TABLE tasks ADD COLUMN blocked_reason TEXT;
		ALTER TABLE tasks ADD COLUMN stale_fired_at TEXT;
		`,
	},
	{
		version: 6,
		query: `
		CREATE TABLE IF NOT EXISTS tracks (
			id          TEXT NOT NULL,
			title       TEXT NOT NULL,
			type        TEXT NOT NULL,
			status      TEXT NOT NULL DEFAULT 'pending',
			assigned_to TEXT,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL,
			project_id  TEXT NOT NULL DEFAULT '',
			meta        TEXT,
			PRIMARY KEY (project_id, id)
		);

		ALTER TABLE tasks ADD COLUMN track_id TEXT;

		CREATE INDEX IF NOT EXISTS idx_tracks_status ON tracks(status);
		CREATE INDEX IF NOT EXISTS idx_tracks_project_id ON tracks(project_id);
		CREATE INDEX IF NOT EXISTS idx_tasks_track_id ON tasks(track_id);
		`,
	},
	{
		version: 7,
		query: `
		-- Rebuild tracks table with composite PK (project_id, id) so the
		-- same track ID can exist in different projects.  The original v6
		-- migration used CREATE TABLE IF NOT EXISTS which was a no-op for
		-- databases that already had a tracks table with id TEXT PRIMARY KEY.

		-- Disable FK checks — tasks.track_id references tracks(id) and
		-- would block the DROP.  Re-enabled after the swap.
		PRAGMA foreign_keys = OFF;

		-- Clean up leftover from a previously failed run.
		DROP TABLE IF EXISTS tracks_new;

		CREATE TABLE tracks_new (
			id          TEXT NOT NULL,
			title       TEXT NOT NULL,
			type        TEXT NOT NULL,
			status      TEXT NOT NULL DEFAULT 'pending',
			assigned_to TEXT,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL,
			project_id  TEXT NOT NULL DEFAULT '',
			meta        TEXT,
			PRIMARY KEY (project_id, id)
		);

		INSERT INTO tracks_new
			(id, title, type, status, assigned_to,
			 created_at, updated_at, project_id, meta)
		SELECT id, title, type, status, assigned_to,
			   created_at, updated_at,
			   COALESCE(project_id, ''),
			   meta
		FROM tracks;

		DROP TABLE tracks;
		ALTER TABLE tracks_new RENAME TO tracks;

		CREATE INDEX IF NOT EXISTS idx_tracks_status ON tracks(status);
		CREATE INDEX IF NOT EXISTS idx_tracks_project_id ON tracks(project_id);

		PRAGMA foreign_keys = ON;
		`,
	},
	{
		version: 8,
		query: `
		-- Rebuild tasks table to drop the FK on track_id that referenced
		-- tracks(id) — no longer valid after v7 changed the tracks PK to
		-- (project_id, id).  Track integrity is enforced at app level.
		PRAGMA foreign_keys = OFF;

		DROP TABLE IF EXISTS tasks_new;

		CREATE TABLE tasks_new (
			project_id    TEXT NOT NULL DEFAULT '',
			id            TEXT NOT NULL,
			title         TEXT NOT NULL,
			description   TEXT,
			status        TEXT NOT NULL,
			assigned_to   TEXT,
			reference     TEXT NOT NULL DEFAULT '',
			created_at    TEXT NOT NULL,
			updated_at    TEXT NOT NULL,
			meta          TEXT,
			tags          TEXT,
			origin_system TEXT,
			last_sync_at  TEXT,
			archived      INTEGER DEFAULT 0,
			effort        TEXT NOT NULL DEFAULT '',
			priority      TEXT NOT NULL DEFAULT '',
			stale_timeout INTEGER,
			blocked_reason TEXT,
			stale_fired_at TEXT,
			track_id      TEXT,
			PRIMARY KEY (project_id, id)
		);

		INSERT INTO tasks_new
			(project_id, id, title, description, status,
			 assigned_to, reference, created_at, updated_at,
			 meta, tags, origin_system, last_sync_at, archived,
			 effort, priority, stale_timeout, blocked_reason,
			 stale_fired_at, track_id)
		SELECT project_id, id, title, description, status,
			   assigned_to, reference, created_at, updated_at,
			   meta, tags, origin_system, last_sync_at, archived,
			   effort, priority, stale_timeout, blocked_reason,
			   stale_fired_at, track_id
		FROM tasks;

		DROP TABLE tasks;
		ALTER TABLE tasks_new RENAME TO tasks;

		CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status);
		CREATE INDEX IF NOT EXISTS idx_tasks_assigned_to ON tasks(assigned_to);
		CREATE INDEX IF NOT EXISTS idx_tasks_created_at ON tasks(created_at);
		CREATE INDEX IF NOT EXISTS idx_tasks_origin_system ON tasks(origin_system);
		CREATE INDEX IF NOT EXISTS idx_tasks_archived ON tasks(archived);
		CREATE INDEX IF NOT EXISTS idx_tasks_project_id ON tasks(project_id);
		CREATE INDEX IF NOT EXISTS idx_tasks_track_id ON tasks(track_id);

		PRAGMA foreign_keys = ON;
		`,
	},
	{
		version: 9,
		query: `
		CREATE TABLE IF NOT EXISTS jobs (
			id         TEXT PRIMARY KEY,
			queue      TEXT NOT NULL,
			type       TEXT NOT NULL,
			status     TEXT NOT NULL DEFAULT 'queued',
			payload    TEXT NOT NULL,
			result     TEXT,
			error      TEXT,
			created_at TEXT NOT NULL,
			started_at TEXT,
			ended_at   TEXT,
			created_by TEXT
		);

		CREATE INDEX IF NOT EXISTS idx_jobs_queue_status ON jobs(queue, status);
		CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);
		CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at);
		`,
	},
	{
		version: 10,
		query: `
		CREATE TABLE IF NOT EXISTS agent_runs (
			id           TEXT PRIMARY KEY,
			agent        TEXT NOT NULL,
			target_type  TEXT NOT NULL,
			target_id    TEXT NOT NULL,
			job_id       TEXT,
			container_id TEXT,
			status       TEXT NOT NULL,
			exit_code    INTEGER,
			error        TEXT,
			result_path  TEXT,
			started_at   TEXT NOT NULL,
			ended_at     TEXT,
			created_by   TEXT
		);

		CREATE INDEX IF NOT EXISTS idx_agent_runs_agent ON agent_runs(agent);
		CREATE INDEX IF NOT EXISTS idx_agent_runs_status ON agent_runs(status);
		CREATE INDEX IF NOT EXISTS idx_agent_runs_started_at ON agent_runs(started_at);
		CREATE INDEX IF NOT EXISTS idx_agent_runs_target ON agent_runs(target_type, target_id);
		`,
	},
	{
		version: 11,
		query:   `ALTER TABLE tracks ADD COLUMN plan_mapping TEXT;`,
	},
	{
		version: 12,
		query: `
		ALTER TABLE tasks ADD COLUMN due_at TEXT;
		ALTER TABLE tasks ADD COLUMN remind_at TEXT;
		ALTER TABLE tasks ADD COLUMN remind_every INTEGER;
		ALTER TABLE tasks ADD COLUMN no_auto_remind INTEGER DEFAULT 0;
		CREATE INDEX IF NOT EXISTS idx_tasks_due_at ON tasks(due_at);
		`,
	},
	{
		// Migrate task and track IDs to TypeID format (task_<26char>,
		// track_<26char>) and add per-project sequence/slug aliases for
		// human-facing display. Existing rows are dropped — typeid-ids
		// design explicitly disposes of pre-migration data (T-0812, T-0813).
		version: 13,
		query: `
		PRAGMA foreign_keys = OFF;

		DROP TABLE IF EXISTS task_logs;
		DROP TABLE IF EXISTS tasks;
		DROP TABLE IF EXISTS tracks;

		CREATE TABLE tasks (
			id              TEXT PRIMARY KEY,
			seq             INTEGER NOT NULL,
			project_id      TEXT NOT NULL DEFAULT '',
			title           TEXT NOT NULL,
			description     TEXT,
			status          TEXT NOT NULL,
			assigned_to     TEXT,
			reference       TEXT NOT NULL DEFAULT '',
			created_at      TEXT NOT NULL,
			updated_at      TEXT NOT NULL,
			meta            TEXT,
			tags            TEXT,
			origin_system   TEXT,
			last_sync_at    TEXT,
			archived        INTEGER DEFAULT 0,
			effort          TEXT NOT NULL DEFAULT '',
			priority        TEXT NOT NULL DEFAULT '',
			stale_timeout   INTEGER,
			blocked_reason  TEXT,
			stale_fired_at  TEXT,
			track_id        TEXT,
			due_at          TEXT,
			remind_at       TEXT,
			remind_every    INTEGER,
			no_auto_remind  INTEGER DEFAULT 0,
			UNIQUE (project_id, seq)
		);

		CREATE TABLE tracks (
			id          TEXT PRIMARY KEY,
			slug        TEXT NOT NULL,
			project_id  TEXT NOT NULL DEFAULT '',
			title       TEXT NOT NULL,
			type        TEXT NOT NULL,
			status      TEXT NOT NULL DEFAULT 'pending',
			assigned_to TEXT,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL,
			meta        TEXT,
			plan_mapping TEXT,
			UNIQUE (project_id, slug)
		);

		CREATE TABLE task_logs (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id    TEXT NOT NULL,
			project_id TEXT,
			timestamp  TEXT NOT NULL,
			by         TEXT NOT NULL,
			action     TEXT NOT NULL,
			note       TEXT NOT NULL,
			meta       TEXT,
			FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE
		);

		CREATE INDEX idx_tasks_status        ON tasks(status);
		CREATE INDEX idx_tasks_assigned_to   ON tasks(assigned_to);
		CREATE INDEX idx_tasks_created_at    ON tasks(created_at);
		CREATE INDEX idx_tasks_origin_system ON tasks(origin_system);
		CREATE INDEX idx_tasks_archived      ON tasks(archived);
		CREATE INDEX idx_tasks_project_id    ON tasks(project_id);
		CREATE INDEX idx_tasks_track_id      ON tasks(track_id);
		CREATE INDEX idx_tasks_due_at        ON tasks(due_at);
		CREATE INDEX idx_tasks_seq           ON tasks(project_id, seq);

		CREATE INDEX idx_tracks_status     ON tracks(status);
		CREATE INDEX idx_tracks_project_id ON tracks(project_id);
		CREATE INDEX idx_tracks_slug       ON tracks(project_id, slug);

		CREATE INDEX idx_task_logs_task_id    ON task_logs(task_id);
		CREATE INDEX idx_task_logs_project_id ON task_logs(project_id);

		PRAGMA foreign_keys = ON;
		`,
	},
	{
		// Replace remind_every (fixed Duration) with rrule (RFC 5545
		// recurrence string) so reminders can express richer schedules
		// like "every weekday until June" or "first Monday of month".
		// Existing remind_every data is dropped per typeid-ids design's
		// disposability rule.
		version: 14,
		query: `
		ALTER TABLE tasks DROP COLUMN remind_every;
		ALTER TABLE tasks ADD COLUMN rrule TEXT;
		`,
	},
	{
		// Drop ON DELETE CASCADE on task_logs.task_id so log entries
		// (including the --note recorded at delete time, T-1178) survive
		// task deletion. Required for kit/runtime/policy adoption
		// (T-1192, "delete-requires-note") to not be theater: capturing
		// a delete reason has no audit value if the cascade wipes it.
		//
		// SQLite cannot ALTER a foreign key in place; rebuild the table
		// without the cascade and copy rows over.  The FK is preserved
		// as a referential hint but with no action on parent delete —
		// task_id may legitimately reference a deleted task after this.
		version: 15,
		query: `
		PRAGMA foreign_keys = OFF;

		DROP TABLE IF EXISTS task_logs_new;

		CREATE TABLE task_logs_new (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id    TEXT NOT NULL,
			project_id TEXT,
			timestamp  TEXT NOT NULL,
			by         TEXT NOT NULL,
			action     TEXT NOT NULL,
			note       TEXT NOT NULL,
			meta       TEXT
		);

		INSERT INTO task_logs_new
			(id, task_id, project_id, timestamp, by, action, note, meta)
		SELECT id, task_id, project_id, timestamp, by, action, note, meta
		FROM task_logs;

		DROP TABLE task_logs;
		ALTER TABLE task_logs_new RENAME TO task_logs;

		CREATE INDEX IF NOT EXISTS idx_task_logs_task_id    ON task_logs(task_id);
		CREATE INDEX IF NOT EXISTS idx_task_logs_project_id ON task_logs(project_id);

		PRAGMA foreign_keys = ON;
		`,
	},
	{
		// Re-prefix JobType values with "tlc." so the persisted job.type
		// column matches the bus topic prefix landed in 576a671. The
		// LIKE 'agent.%' filter keeps the migration idempotent — once
		// rewritten, rows already start with "tlc." and won't match.
		version: 16,
		query: `
		UPDATE jobs SET type = 'tlc.' || type WHERE type LIKE 'agent.%';
		`,
	},
	{
		// Drop phantom mirror rows minted by importFromProjection (T-1148).
		// Every ingest of a serialized todo.txt line keyed each task by
		// its T-NNNN display alias instead of resolving to the canonical
		// typeid. The result: a parallel "T-NNNN" row with empty
		// description / tags / metadata, sharing title and project_id
		// with the populated typeid sibling.
		//
		// Idempotent: each subsequent run finds zero matching mirrors.
		version: 17,
		query: `
		DELETE FROM tasks AS a
		WHERE a.id LIKE 'T-%'
		  AND COALESCE(length(a.description), 0) = 0
		  AND EXISTS (
			SELECT 1 FROM tasks b
			WHERE b.id LIKE 'task\_%' ESCAPE '\'
			  AND b.title = a.title
			  AND b.project_id = a.project_id
			  AND COALESCE(length(b.description), 0) > 0
		  );

		DELETE FROM task_logs
		WHERE task_id LIKE 'T-%'
		  AND NOT EXISTS (SELECT 1 FROM tasks t WHERE t.id = task_logs.task_id);
		`,
	},
	{
		// Add due_at to tracks (mirrors tasks.due_at from v12). UTC RFC3339
		// strings per docs/temporal-spec-0.1.md §4. Optional, nullable.
		// Index supports future temporal filters on track list (T-0908).
		version: 18,
		query: `
		ALTER TABLE tracks ADD COLUMN due_at TEXT;
		CREATE INDEX IF NOT EXISTS idx_tracks_due_at ON tracks(due_at);
		`,
	},
	{
		// Audit ledger for runs executed by external tools that use tlc
		// as their audit home (third audit leg beside task logs and agent
		// runs). Keyed by (project_id, tool, run_id); steps replaced
		// wholesale on upsert. Timestamps UTC RFC3339 TEXT per repo
		// convention; metrics stored as a JSON object string.
		version: 19,
		query: `
		CREATE TABLE IF NOT EXISTS audit_runs (
			project_id  TEXT NOT NULL DEFAULT '',
			tool        TEXT NOT NULL,
			run_id      TEXT NOT NULL,
			subject     TEXT,
			started_at  TEXT NOT NULL,
			finished_at TEXT,
			outcome     TEXT,
			metrics     TEXT,
			created_at  TEXT NOT NULL,
			updated_at  TEXT NOT NULL,
			PRIMARY KEY (project_id, tool, run_id)
		);

		CREATE TABLE IF NOT EXISTS audit_run_steps (
			project_id TEXT NOT NULL DEFAULT '',
			tool       TEXT NOT NULL,
			run_id     TEXT NOT NULL,
			seq        INTEGER NOT NULL,
			name       TEXT NOT NULL,
			status     TEXT NOT NULL,
			detail     TEXT,
			PRIMARY KEY (project_id, tool, run_id, seq),
			FOREIGN KEY (project_id, tool, run_id)
				REFERENCES audit_runs(project_id, tool, run_id)
				ON DELETE CASCADE
		);

		CREATE INDEX IF NOT EXISTS idx_audit_runs_tool ON audit_runs(tool);
		CREATE INDEX IF NOT EXISTS idx_audit_runs_subject ON audit_runs(subject);
		CREATE INDEX IF NOT EXISTS idx_audit_runs_started_at ON audit_runs(started_at);
		`,
	},
	{
		// Per-project track sequence numbers, mirroring the task model
		// from v13 (tasks.seq + task_sequences). tracks.seq is nullable
		// rather than NOT NULL so the column can be added in place —
		// rebuilding the table would put every existing track row at
		// risk, and v13 already demonstrated what that costs.
		//
		// Backfill assigns seq per project in created_at order (id as
		// tie-breaker for identical timestamps), starting at 1, then
		// seeds each project's counter one past its highest backfilled
		// value so the first runtime allocation cannot collide. Rows are
		// only UPDATEd; none are deleted or recreated.
		//
		// project_id '' normalizes to 'default' in track_sequences,
		// matching task_sequences' storage key for the global bucket.
		//
		// Idempotent: the backfill is scoped to seq IS NULL, and the
		// counter seed uses INSERT OR IGNORE.
		version: 20,
		query: `
		CREATE TABLE IF NOT EXISTS track_sequences (
			project_id TEXT PRIMARY KEY,
			next_id    INTEGER DEFAULT 1
		);

		ALTER TABLE tracks ADD COLUMN seq INTEGER;

		UPDATE tracks SET seq = (
			SELECT COUNT(*)
			FROM tracks AS earlier
			WHERE earlier.project_id = tracks.project_id
			  AND (
				earlier.created_at < tracks.created_at
				OR (earlier.created_at = tracks.created_at AND earlier.id <= tracks.id)
			  )
		)
		WHERE seq IS NULL;

		INSERT OR IGNORE INTO track_sequences (project_id, next_id)
		SELECT
			CASE WHEN project_id = '' THEN 'default' ELSE project_id END,
			MAX(seq) + 1
		FROM tracks
		WHERE seq IS NOT NULL
		GROUP BY project_id;

		CREATE INDEX IF NOT EXISTS idx_tracks_seq ON tracks(project_id, seq);
		`,
	},
	{
		// Recipe-era task fields and the recipe run ledger.
		//
		// The task columns are ALTER-only additions with defaults, so no
		// row is rewritten: kind and attempts get their NOT NULL defaults,
		// everything else is NULL until a recipe or the executor sets it.
		// kind/attempts/claimed_at/run_id/step_id/step_ordinal are columns
		// because the executor's readiness and reclaim queries filter and
		// order on them; spec and result are JSON blobs read per task.
		//
		// recipe_runs records each materialization (which recipe, at what
		// version and content hash, with which vars, for which subject and
		// track). recipe_run_tasks maps a run's step ids to the task rows
		// it created; reconcile keys off this table rather than task
		// presence, so a deliberately deleted task is not recreated.
		//
		// flow_runs stays until v22 drops it.
		version: 21,
		query: `
		ALTER TABLE tasks ADD COLUMN kind TEXT NOT NULL DEFAULT 'agent';
		ALTER TABLE tasks ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
		ALTER TABLE tasks ADD COLUMN claimed_at TEXT;
		ALTER TABLE tasks ADD COLUMN run_id TEXT;
		ALTER TABLE tasks ADD COLUMN step_id TEXT;
		ALTER TABLE tasks ADD COLUMN step_ordinal INTEGER;
		ALTER TABLE tasks ADD COLUMN spec TEXT;
		ALTER TABLE tasks ADD COLUMN result TEXT;

		CREATE INDEX IF NOT EXISTS idx_tasks_run_id ON tasks(run_id);

		CREATE TABLE IF NOT EXISTS recipe_runs (
			id           TEXT PRIMARY KEY,
			project_id   TEXT NOT NULL DEFAULT '',
			recipe_id    TEXT NOT NULL,
			version      TEXT NOT NULL DEFAULT '',
			hash         TEXT NOT NULL DEFAULT '',
			vars         TEXT,
			subject_type TEXT,
			subject_id   TEXT,
			track_id     TEXT,
			selection    TEXT,
			dropped_deps TEXT,
			parent_run   TEXT,
			created_by   TEXT NOT NULL DEFAULT '',
			created_at   TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_recipe_runs_recipe_id ON recipe_runs(recipe_id);
		CREATE INDEX IF NOT EXISTS idx_recipe_runs_track_id ON recipe_runs(track_id);
		CREATE INDEX IF NOT EXISTS idx_recipe_runs_subject ON recipe_runs(subject_type, subject_id);
		CREATE INDEX IF NOT EXISTS idx_recipe_runs_project_id ON recipe_runs(project_id);

		CREATE TABLE IF NOT EXISTS recipe_run_tasks (
			run_id  TEXT NOT NULL,
			step_id TEXT NOT NULL,
			task_id TEXT NOT NULL,
			PRIMARY KEY (run_id, step_id),
			FOREIGN KEY (run_id) REFERENCES recipe_runs(id) ON DELETE CASCADE
		);

		CREATE INDEX IF NOT EXISTS idx_recipe_run_tasks_task_id ON recipe_run_tasks(task_id);
		`,
	},
	{
		// v22: drop flow_runs. Recipes replaced the flow subsystem and
		// nothing reads or writes the table any more.
		version: 22,
		query:   `DROP TABLE IF EXISTS flow_runs;`,
	},
}

// LatestMigrationVersion is the highest migration version in the schema.
const LatestMigrationVersion = 22

// SchemaVersion returns the current schema version from the database.
func (s *SQLiteStorage) SchemaVersion() (int, error) {
	var version int
	err := s.db.QueryRowContext(context.Background(), "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&version)
	if err != nil {
		return 0, fmt.Errorf("failed to query schema version: %w", err)
	}
	return version, nil
}

func (s *SQLiteStorage) migrate() error {
	var currentVersion int
	err := s.db.QueryRowContext(context.Background(), "SELECT MAX(version) FROM schema_migrations").Scan(&currentVersion)
	if err != nil {
		// Table might not exist yet
		currentVersion = 0
	}

	// Check if any migrations are pending.
	hasPending := false
	for _, m := range migrations {
		if m.version > currentVersion {
			hasPending = true
			break
		}
	}

	// Backup before applying any pending migrations. The kit primitive
	// drops the .bak beside the live DB; relocate it into <dbDir>/.dbs/
	// so the parent stays scannable.
	//
	// TODO(kit): file an upstream issue to add `sqlstore.WithBackupDir`
	// (or similar) so the kit primitive can write directly to the chosen
	// dir and skip this rename.
	if hasPending && s.dbPath != "" {
		nextVersion := currentVersion + 1
		bp, err := sqlstore.BackupBeforeMigrate(s.dbPath, nextVersion)
		if err != nil {
			return fmt.Errorf("pre-migration backup failed: %w", err)
		}
		final, err := stashBackup(filepath.Dir(s.dbPath), bp)
		if err != nil {
			return fmt.Errorf("pre-migration backup stash failed: %w", err)
		}
		if final != "" {
			log.Printf("backed up database before migration: %s", final)
		}
	}

	return s.applyMigrations(context.Background())
}

// applyMigrations runs every pending migration in ONE transaction:
// all-or-nothing, one commit (one fsync) instead of one per statement.
// A failure rolls back to the previous schema version.
//
// Kept outside the transaction, on one dedicated connection:
//
//   - PRAGMA foreign_keys. SQLite ignores it inside a transaction, so the
//     in-migration "PRAGMA foreign_keys = OFF/ON" lines (v7, v8, v13, v15,
//     table rebuilds that DROP a referenced table) are no-ops here.
//     Enforcement is switched OFF before BEGIN, for the whole batch, and
//     restored to its prior value after COMMIT/ROLLBACK. This is SQLite's
//     documented procedure for schema rebuilds.
//   - BEGIN IMMEDIATE takes the write lock up front. Two processes opening
//     a fresh DB serialize on it (busy_timeout applies); the loser re-reads
//     the version inside the lock and finds nothing pending.
//
// After a batch commits and enforcement is restored, PRAGMA foreign_key_check
// runs once and only warns (table=count, no row data); opening never fails
// on it.
//
// No migration uses VACUUM or journal_mode; WAL stays set at open.
func (s *SQLiteStorage) applyMigrations(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migration connection: %w", err)
	}
	defer conn.Close()

	var fkWas int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fkWas); err != nil {
		return fmt.Errorf("read foreign_keys: %w", err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("disable foreign_keys: %w", err)
	}
	applied, err := runPendingInTx(ctx, conn)

	restore := "PRAGMA foreign_keys = OFF"
	if fkWas == 1 {
		restore = "PRAGMA foreign_keys = ON"
	}
	if _, rerr := conn.ExecContext(ctx, restore); rerr != nil && err == nil {
		err = fmt.Errorf("restore foreign_keys: %w", rerr)
	}
	if err != nil {
		return err
	}
	if applied {
		warnForeignKeyViolations(ctx, conn)
	}
	return nil
}

// warnForeignKeyViolations runs PRAGMA foreign_key_check after a migration
// batch committed and logs one warning naming each table with violating
// rows and the count. Never fails the open, never logs row data.
func warnForeignKeyViolations(ctx context.Context, conn *sql.Conn) {
	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		log.Printf("warning: foreign_key_check failed: %v", err)
		return
	}
	defer rows.Close()
	counts := map[string]int{}
	note := ""
	for rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			note = fmt.Sprintf(" (incomplete: scan failed: %v)", err)
			break
		}
		counts[table]++
	}
	if note == "" {
		if err := rows.Err(); err != nil {
			note = fmt.Sprintf(" (incomplete: %v)", err)
		}
	}
	if len(counts) == 0 {
		if note != "" {
			log.Printf("warning: foreign_key_check failed%s", note)
		}
		return
	}
	tables := make([]string, 0, len(counts))
	for t := range counts {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	parts := make([]string, 0, len(tables))
	for _, t := range tables {
		parts = append(parts, fmt.Sprintf("%s=%d", t, counts[t]))
	}
	log.Printf("warning: foreign_key_check after migration found violating rows (table=count): %s%s", strings.Join(parts, ", "), note)
}

// runPendingInTx applies pending migrations inside BEGIN IMMEDIATE ..
// COMMIT on conn, rolling back on any error.
func runPendingInTx(ctx context.Context, conn *sql.Conn) (bool, error) {
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return false, fmt.Errorf("begin migration transaction: %w", err)
	}
	applied, err := execPending(ctx, conn)
	if err != nil {
		if _, rerr := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); rerr != nil {
			log.Printf("migration rollback failed: %v", rerr)
		}
		return false, err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		if _, rerr := conn.ExecContext(context.WithoutCancel(ctx), "ROLLBACK"); rerr != nil {
			log.Printf("migration rollback failed: %v", rerr)
		}
		return false, fmt.Errorf("commit migrations: %w", err)
	}
	return applied, nil
}

func execPending(ctx context.Context, conn *sql.Conn) (bool, error) {
	// Re-read under the write lock: a concurrent opener may have migrated.
	var current sql.NullInt64
	if qerr := conn.QueryRowContext(ctx, "SELECT MAX(version) FROM schema_migrations").Scan(&current); qerr != nil {
		if !strings.Contains(qerr.Error(), "no such table") {
			return false, fmt.Errorf("read schema version: %w", qerr)
		}
		current.Int64 = 0 // table not created yet
	}
	applied := false
	for _, m := range migrations {
		if m.version <= int(current.Int64) {
			continue
		}
		if _, err := conn.ExecContext(ctx, m.query); err != nil {
			return false, fmt.Errorf("migration to version %d failed: %w", m.version, err)
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES (?)", m.version); err != nil {
			return false, fmt.Errorf("failed to record migration version %d: %w", m.version, err)
		}
		applied = true
	}
	return applied, nil
}
