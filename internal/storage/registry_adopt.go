package storage

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"hop.top/tlc/internal/core"
)

// ProjectRowsAt reads the projects rows of the database at path without
// creating, migrating or writing it. A file without a projects table
// holds none. A missing file returns an error satisfying
// errors.Is(err, os.ErrNotExist).
func ProjectRowsAt(ctx context.Context, path string) ([]core.RegisteredProject, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(ctx,
		"SELECT project_id, db_path, space_uri, label, registered_at, last_seen_at, status FROM projects")
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, fmt.Errorf("read projects in %s: %w", path, err)
	}
	defer func() { _ = rows.Close() }()
	return scanProjects(rows)
}

// RowAdoption is one stray row to fold into the registry: Row is the row
// as it will be stored there (db_path already resolved), Insert says the
// registry lacks it. Without Insert the row is only deleted from the
// task database, because the registry already holds an equal one.
type RowAdoption struct {
	Row    core.RegisteredProject
	Insert bool
}

// AdoptProjectRows writes the rows to reg and deletes them from local in
// one step: both transactions are open before either commits, and any
// failure rolls both back, so a failure leaves both databases as they
// were. They are two files, so the commits cannot be atomic with each
// other; reg commits first, which means an interruption between the
// commits leaves a row in both, never in neither, and the next run
// removes the duplicate. Only projects rows are touched.
//
// afterWrites, when non-nil, runs after the statements and before the
// commits; its error aborts the whole step.
func AdoptProjectRows(ctx context.Context, local, reg *SQLiteStorage, rows []RowAdoption, afterWrites func() error) error {
	if local == reg {
		return fmt.Errorf("adopt project rows: task database and registry are the same database")
	}
	ctx = ctxOrBackground(ctx)

	reg.writeLock.Lock()
	defer reg.writeLock.Unlock()
	local.writeLock.Lock()
	defer local.writeLock.Unlock()

	regTx, err := reg.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin registry transaction: %w", err)
	}
	localTx, err := local.db.BeginTx(ctx, nil)
	if err != nil {
		rollbackQuiet(regTx)
		return fmt.Errorf("begin task database transaction: %w", err)
	}
	abort := func(cause error) error {
		rollbackQuiet(regTx)
		rollbackQuiet(localTx)
		return cause
	}

	for _, a := range rows {
		p := a.Row
		if a.Insert {
			if _, err := regTx.ExecContext(ctx, `
				INSERT INTO projects (project_id, db_path, space_uri, label, registered_at, last_seen_at, status)
				VALUES (?, ?, ?, ?, ?, ?, ?)`,
				p.ProjectID, p.DBPath, nullIfEmpty(p.SpaceURI), nullIfEmpty(p.Label),
				p.RegisteredAt.UTC().Format(time.RFC3339), p.LastSeenAt.UTC().Format(time.RFC3339), p.Status,
			); err != nil {
				return abort(fmt.Errorf("adopt %s into the registry: %w", p.ProjectID, err))
			}
		}
		if _, err := localTx.ExecContext(ctx, "DELETE FROM projects WHERE project_id = ?", p.ProjectID); err != nil {
			return abort(fmt.Errorf("remove %s from the task database: %w", p.ProjectID, err))
		}
	}
	if afterWrites != nil {
		if err := afterWrites(); err != nil {
			return abort(err)
		}
	}
	if err := regTx.Commit(); err != nil {
		rollbackQuiet(localTx)
		return fmt.Errorf("commit registry: %w", err)
	}
	if err := localTx.Commit(); err != nil {
		return fmt.Errorf("commit task database (rows are now in both databases; re-run to remove the duplicates): %w", err)
	}
	return nil
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// rollbackQuiet rolls tx back on a path that already carries a more
// useful error.
func rollbackQuiet(tx *sql.Tx) {
	_ = tx.Rollback() //nolint:errcheck // the caller reports the original failure
}
