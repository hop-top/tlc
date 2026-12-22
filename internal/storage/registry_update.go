package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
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
		sets := []string{"last_seen_at = ?"}
		args := []any{time.Now().UTC().Format(time.RFC3339)}
		add := func(col string, v *string) {
			if v != nil {
				sets = append(sets, col+" = ?")
				args = append(args, *v)
			}
		}
		add("db_path", u.DBPath)
		add("space_uri", u.SpaceURI)
		add("label", u.Label)
		add("status", u.Status)
		args = append(args, projectID)
		res, err := tx.ExecContext(ctx,
			"UPDATE projects SET "+strings.Join(sets, ", ")+" WHERE project_id = ?", args...)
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
