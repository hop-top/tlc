package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ProjectUpdate lists the registry columns UpdateProject may change; a
// nil field is left as stored.
type ProjectUpdate struct {
	DBPath   *string
	SpaceURI *string
	Label    *string
	Status   *string
}

// ErrProjectNotRegistered is returned by UpdateProject when no registry
// row carries the project id.
var ErrProjectNotRegistered = errors.New("project not registered")

// UpdateProject rewrites the set fields of one registry row and bumps
// last_seen_at. It never inserts: a missing row is
// ErrProjectNotRegistered.
func (s *SQLiteStorage) UpdateProject(ctx context.Context, projectID string, u ProjectUpdate) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		// A nil field binds NULL, so COALESCE keeps the stored value.
		res, err := tx.ExecContext(ctx, `UPDATE projects SET
			last_seen_at = ?,
			db_path = COALESCE(?, db_path),
			space_uri = COALESCE(?, space_uri),
			label = COALESCE(?, label),
			status = COALESCE(?, status)
			WHERE project_id = ?`,
			time.Now().UTC().Format(time.RFC3339),
			u.DBPath, u.SpaceURI, u.Label, u.Status, projectID)
		if err != nil {
			return fmt.Errorf("failed to update project: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to update project: %w", err)
		}
		if n == 0 {
			return ErrProjectNotRegistered
		}
		return nil
	})
}
