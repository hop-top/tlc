package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"hop.top/tlc/internal/core"
)

// Compile-time check: SQLiteStorage implements core.TrackRepository.
var _ core.TrackRepository = (*SQLiteStorage)(nil)

func (s *SQLiteStorage) CreateTrack(ctx context.Context, track *core.Track) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		metaJSON, _ := json.Marshal(track.Meta) //nolint:errcheck // marshalling known-valid struct

		projectID := ""
		if track.ProjectID != nil {
			projectID = *track.ProjectID
		}

		var planMappingSQL sql.NullString
		if len(track.PlanMapping) > 0 {
			pmJSON, _ := json.Marshal(track.PlanMapping) //nolint:errcheck // marshaling known-valid map
			planMappingSQL = sql.NullString{String: string(pmJSON), Valid: true}
		}

		var dueAtSQL sql.NullString
		if track.DueAt != nil {
			dueAtSQL = sql.NullString{String: track.DueAt.UTC().Format(time.RFC3339), Valid: true}
		}

		// Allocate the per-project sequence number backing the L-NNNN
		// display alias if one hasn't already been assigned. Allocation
		// runs in the same write transaction as the insert so concurrent
		// creates can never collide on (project_id, seq). The allocated
		// value is echoed back onto the struct so callers can render the
		// alias without a re-read.
		if track.Seq == 0 {
			seq, err := allocTrackSeqInTx(ctx, tx, projectID)
			if err != nil {
				return fmt.Errorf("failed to allocate track sequence: %w", err)
			}
			track.Seq = int64(seq)
		}

		_, err := tx.ExecContext(
			ctx, `
			INSERT INTO tracks (id, seq, slug, title, type, status, assigned_to,
				created_at, updated_at, project_id, meta, plan_mapping, due_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			track.ID, track.Seq, track.Slug, track.Title, track.Type, track.Status,
			track.AssignedTo,
			track.CreatedAt.Format(time.RFC3339),
			track.UpdatedAt.Format(time.RFC3339),
			projectID,
			string(metaJSON),
			planMappingSQL,
			dueAtSQL,
		)
		if err != nil {
			return fmt.Errorf("failed to insert track: %w", err)
		}
		return nil
	})
}

// GetTrack retrieves a track by either its TypeID primary key or its
// (project_id, slug) display alias. Slug fallback keeps callers that
// pass user-typed values working without an explicit ParseTrackRef hop.
func (s *SQLiteStorage) GetTrack(ctx context.Context, id string) (*core.Track, error) {
	var row *sql.Row
	proj := core.DetectProject()
	scoped := proj != nil && proj.InProject && proj.ProjectID != ""

	if core.IsTrackID(id) {
		if scoped {
			row = s.db.QueryRowContext(ctx, `
				SELECT id, seq, slug, title, type, status, assigned_to,
					created_at, updated_at, project_id, meta, plan_mapping, due_at
				FROM tracks WHERE id = ? AND project_id = ?`, id, proj.ProjectID)
		} else {
			row = s.db.QueryRowContext(ctx, `
				SELECT id, seq, slug, title, type, status, assigned_to,
					created_at, updated_at, project_id, meta, plan_mapping, due_at
				FROM tracks WHERE id = ? ORDER BY CASE WHEN project_id = '' THEN 0 ELSE 1 END LIMIT 1`, id)
		}
	} else {
		// Slug fallback. Match the same project-scoping rules.
		if scoped {
			row = s.db.QueryRowContext(ctx, `
				SELECT id, seq, slug, title, type, status, assigned_to,
					created_at, updated_at, project_id, meta, plan_mapping, due_at
				FROM tracks WHERE slug = ? AND project_id = ?`, id, proj.ProjectID)
		} else {
			row = s.db.QueryRowContext(ctx, `
				SELECT id, seq, slug, title, type, status, assigned_to,
					created_at, updated_at, project_id, meta, plan_mapping, due_at
				FROM tracks WHERE slug = ? ORDER BY CASE WHEN project_id = '' THEN 0 ELSE 1 END LIMIT 1`, id)
		}
	}

	return scanTrackFromRow(row)
}

// getTrackInProject retrieves a track scoped to a specific project.
func (s *SQLiteStorage) getTrackInProject(ctx context.Context, id, projectID string) (*core.Track, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, seq, slug, title, type, status, assigned_to,
			created_at, updated_at, project_id, meta, plan_mapping, due_at
		FROM tracks WHERE id = ? AND project_id = ?`, id, projectID)
	return scanTrackFromRow(row)
}

// GetTrackBySlug retrieves a track by its (project_id, slug) display alias.
// Empty projectID matches the global bucket. Returns nil, nil if not found.
func (s *SQLiteStorage) GetTrackBySlug(ctx context.Context, projectID, slug string) (*core.Track, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, seq, slug, title, type, status, assigned_to,
			created_at, updated_at, project_id, meta, plan_mapping, due_at
		FROM tracks WHERE project_id = ? AND slug = ?`, projectID, slug)
	return scanTrackFromRow(row)
}

// GetTrackBySeq retrieves a track by its (project_id, seq) display alias,
// the "L-NNNN" form. Empty projectID matches the global bucket. Returns
// nil, nil if not found. Mirrors GetTaskBySeq.
func (s *SQLiteStorage) GetTrackBySeq(
	ctx context.Context,
	projectID string,
	seq int64,
) (*core.Track, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, seq, slug, title, type, status, assigned_to,
			created_at, updated_at, project_id, meta, plan_mapping, due_at
		FROM tracks WHERE project_id = ? AND seq = ?`, projectID, seq)
	return scanTrackFromRow(row)
}

func (s *SQLiteStorage) UpdateTrack(ctx context.Context, track *core.Track) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		metaJSON, _ := json.Marshal(track.Meta) //nolint:errcheck // marshalling known-valid struct

		projectID := ""
		if track.ProjectID != nil {
			projectID = *track.ProjectID
		}

		var planMappingSQL sql.NullString
		if len(track.PlanMapping) > 0 {
			pmJSON, _ := json.Marshal(track.PlanMapping) //nolint:errcheck // marshaling known-valid map
			planMappingSQL = sql.NullString{String: string(pmJSON), Valid: true}
		}

		var dueAtSQL sql.NullString
		if track.DueAt != nil {
			dueAtSQL = sql.NullString{String: track.DueAt.UTC().Format(time.RFC3339), Valid: true}
		}

		res, err := tx.ExecContext(
			ctx, `
			UPDATE tracks
			SET title = ?, type = ?, status = ?, assigned_to = ?,
				updated_at = ?, project_id = ?, meta = ?, plan_mapping = ?,
				due_at = ?
			WHERE id = ? AND project_id = ?`,
			track.Title, track.Type, track.Status, track.AssignedTo,
			track.UpdatedAt.Format(time.RFC3339),
			projectID,
			string(metaJSON),
			planMappingSQL,
			dueAtSQL,
			track.ID, projectID,
		)
		if err != nil {
			return fmt.Errorf("failed to update track: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to get rows affected: %w", err)
		}
		if n == 0 {
			return fmt.Errorf(
				"track %q not found; run 'tlc track list' to see available tracks",
				track.ID,
			)
		}
		return nil
	})
}

func (s *SQLiteStorage) DeleteTrack(ctx context.Context, id string) error {
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		// Check for linked tasks referencing this track.
		var count int
		err := tx.QueryRowContext(
			ctx,
			"SELECT COUNT(*) FROM tasks WHERE track_id = ?", id,
		).Scan(&count)
		if err != nil {
			return fmt.Errorf("failed to check linked tasks: %w", err)
		}
		if count > 0 {
			return fmt.Errorf(
				"track %q has %d linked task(s); unlink them first with "+
					"'tlc task update <id> --track -'",
				id, count,
			)
		}

		proj := core.DetectProject()
		if proj != nil && proj.InProject && proj.ProjectID != "" {
			res, err := tx.ExecContext(
				ctx,
				"DELETE FROM tracks WHERE id = ? AND project_id = ?", id, proj.ProjectID,
			)
			if err != nil {
				return fmt.Errorf("failed to delete track: %w", err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return fmt.Errorf("failed to get rows affected: %w", err)
			}
			if n == 0 {
				return fmt.Errorf(
					"track %q not found; run 'tlc track list' to see available tracks",
					id,
				)
			}
			return nil
		}

		res, err := tx.ExecContext(
			ctx,
			"DELETE FROM tracks WHERE id = ?", id,
		)
		if err != nil {
			return fmt.Errorf("failed to delete track: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to get rows affected: %w", err)
		}
		if n == 0 {
			return fmt.Errorf(
				"track %q not found; run 'tlc track list' to see available tracks",
				id,
			)
		}
		return nil
	})
}

func (s *SQLiteStorage) ListTracks(
	ctx context.Context,
	query core.TrackQuery,
) ([]*core.Track, error) {
	sqlQuery := `SELECT id, seq, slug, title, type, status, assigned_to,
		created_at, updated_at, project_id, meta, plan_mapping, due_at FROM tracks`
	var args []interface{}
	var whereClauses []string

	if len(query.Status) > 0 {
		placeholders := make([]string, len(query.Status))
		for i, st := range query.Status {
			placeholders[i] = "?"
			args = append(args, string(st))
		}
		whereClauses = append(whereClauses,
			fmt.Sprintf("status IN (%s)", strings.Join(placeholders, ",")))
	}

	if query.Type != "" {
		whereClauses = append(whereClauses, "type = ?")
		args = append(args, query.Type)
	}

	if query.ProjectID != nil {
		whereClauses = append(whereClauses, "project_id = ?")
		args = append(args, *query.ProjectID)
	}

	// Auto-filter by project if in a project context and not requesting all.
	if !query.AllProjects && query.ProjectID == nil {
		if proj := core.DetectProject(); proj != nil && proj.InProject && proj.ProjectID != "" {
			whereClauses = append(whereClauses, "project_id = ?")
			args = append(args, proj.ProjectID)
		}
	}

	metaClauses, metaArgs, err := MetaFilterClauses("tracks.meta", query.Meta)
	if err != nil {
		return nil, err
	}
	for _, c := range metaClauses {
		whereClauses = append(whereClauses, "("+c+")")
	}
	args = append(args, metaArgs...)

	if len(whereClauses) > 0 {
		sqlQuery += " WHERE " + strings.Join(whereClauses, " AND ")
	}

	sqlQuery += " ORDER BY created_at DESC"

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
		return nil, fmt.Errorf("failed to query tracks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var tracks []*core.Track
	for rows.Next() {
		track, err := scanTrackFromRows(rows)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, track)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate track rows: %w", err)
	}
	return tracks, nil
}

// scanTrackFromRow scans a single track from a *sql.Row.
func scanTrackFromRow(row *sql.Row) (*core.Track, error) {
	var track core.Track
	var createdAtStr, updatedAtStr string
	var assignedTo, projectID, metaStr, planMappingStr, dueAtStr sql.NullString
	var seqVal sql.NullInt64

	err := row.Scan(
		&track.ID, &seqVal, &track.Slug, &track.Title, &track.Type, &track.Status,
		&assignedTo, &createdAtStr, &updatedAtStr, &projectID, &metaStr,
		&planMappingStr, &dueAtStr,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to scan track row: %w", err)
	}

	if seqVal.Valid {
		track.Seq = seqVal.Int64
	}

	if track.CreatedAt, err = parseRFC3339(createdAtStr); err != nil {
		return nil, err
	}
	if track.UpdatedAt, err = parseRFC3339(updatedAtStr); err != nil {
		return nil, err
	}

	if assignedTo.Valid {
		track.AssignedTo = &assignedTo.String
	}
	if projectID.Valid {
		track.ProjectID = &projectID.String
	}
	if metaStr.Valid && metaStr.String != "null" {
		if err := json.Unmarshal([]byte(metaStr.String), &track.Meta); err != nil {
			return nil, fmt.Errorf("failed to unmarshal track meta: %w", err)
		}
	}
	if planMappingStr.Valid && planMappingStr.String != "" {
		if err := json.Unmarshal([]byte(planMappingStr.String), &track.PlanMapping); err != nil {
			return nil, fmt.Errorf("failed to unmarshal plan_mapping: %w", err)
		}
	}
	if dueAtStr.Valid && dueAtStr.String != "" {
		parsed, err := parseRFC3339(dueAtStr.String)
		if err != nil {
			return nil, fmt.Errorf("failed to parse track due_at: %w", err)
		}
		t := parsed.UTC()
		track.DueAt = &t
	}

	return &track, nil
}

// scanTrackFromRows scans a single track from *sql.Rows (for use inside Next loop).
func scanTrackFromRows(rows *sql.Rows) (*core.Track, error) {
	var track core.Track
	var createdAtStr, updatedAtStr string
	var assignedTo, projectID, metaStr, planMappingStr, dueAtStr sql.NullString
	var seqVal sql.NullInt64

	err := rows.Scan(
		&track.ID, &seqVal, &track.Slug, &track.Title, &track.Type, &track.Status,
		&assignedTo, &createdAtStr, &updatedAtStr, &projectID, &metaStr,
		&planMappingStr, &dueAtStr,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to scan track row: %w", err)
	}

	if seqVal.Valid {
		track.Seq = seqVal.Int64
	}

	if track.CreatedAt, err = parseRFC3339(createdAtStr); err != nil {
		return nil, err
	}
	if track.UpdatedAt, err = parseRFC3339(updatedAtStr); err != nil {
		return nil, err
	}

	if assignedTo.Valid {
		track.AssignedTo = &assignedTo.String
	}
	if projectID.Valid {
		track.ProjectID = &projectID.String
	}
	if metaStr.Valid && metaStr.String != "null" {
		if err := json.Unmarshal([]byte(metaStr.String), &track.Meta); err != nil {
			return nil, fmt.Errorf("failed to unmarshal track meta: %w", err)
		}
	}
	if planMappingStr.Valid && planMappingStr.String != "" {
		if err := json.Unmarshal([]byte(planMappingStr.String), &track.PlanMapping); err != nil {
			return nil, fmt.Errorf("failed to unmarshal plan_mapping: %w", err)
		}
	}
	if dueAtStr.Valid && dueAtStr.String != "" {
		parsed, err := parseRFC3339(dueAtStr.String)
		if err != nil {
			return nil, fmt.Errorf("failed to parse track due_at: %w", err)
		}
		t := parsed.UTC()
		track.DueAt = &t
	}

	return &track, nil
}

// RaiseSequences lifts the per-project task and track counters to at
// least the given next-allocation values. A counter already at or above
// the requested value is left alone, so the call can never lower one
// and is safe to repeat. A value of zero or less leaves that counter
// untouched.
func (s *SQLiteStorage) RaiseSequences(ctx context.Context, projectID string, nextTask, nextTrack int64) error {
	projectID = sequenceKey(projectID)
	return s.withWriteTransaction(ctx, func(tx *sql.Tx) error {
		for _, c := range []struct {
			table string
			next  int64
		}{
			{"task_sequences", nextTask},
			{"track_sequences", nextTrack},
		} {
			if c.next <= 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(
				`INSERT OR IGNORE INTO %s (project_id, next_id) VALUES (?, 1)`, c.table),
				projectID); err != nil {
				return fmt.Errorf("ensure %s row: %w", c.table, err)
			}
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(
				`UPDATE %s SET next_id = ? WHERE project_id = ? AND next_id < ?`, c.table),
				c.next, projectID, c.next); err != nil {
				return fmt.Errorf("raise %s: %w", c.table, err)
			}
		}
		return nil
	})
}

// SequenceCounters reports the next-allocation values for projectID's
// task and track counters. A missing counter row reads as 1, the value
// the first allocation would receive.
func (s *SQLiteStorage) SequenceCounters(ctx context.Context, projectID string) (nextTask, nextTrack int64, err error) {
	projectID = sequenceKey(projectID)
	read := func(table string) (int64, error) {
		var n int64
		err := s.db.QueryRowContext(ctx, fmt.Sprintf(
			`SELECT next_id FROM %s WHERE project_id = ?`, table), projectID).Scan(&n)
		if errors.Is(err, sql.ErrNoRows) {
			return 1, nil
		}
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", table, err)
		}
		return n, nil
	}
	if nextTask, err = read("task_sequences"); err != nil {
		return 0, 0, err
	}
	if nextTrack, err = read("track_sequences"); err != nil {
		return 0, 0, err
	}
	return nextTask, nextTrack, nil
}

// sequenceKey is the counter-table key for projectID: the global bucket's
// empty ID is stored as "default".
func sequenceKey(projectID string) string {
	if projectID == "" {
		return "default"
	}
	return projectID
}
