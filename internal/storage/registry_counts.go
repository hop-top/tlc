package storage

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
)

// TaskCountsByProject reports how many tasks each project_id owns in
// the database at path, without creating, migrating or writing it. A
// task with no project_id is counted under "". A file that is not a
// tlc database yet (no tasks table) holds no tasks. A missing file
// returns an error satisfying errors.Is(err, os.ErrNotExist).
//
// Registry audits use this instead of NewSQLiteStorage, which creates a
// missing file and runs migrations: auditing a stale registry row must
// not turn the stale path into a real, empty database.
func TaskCountsByProject(ctx context.Context, path string) (map[string]int, error) {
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
		"SELECT COALESCE(project_id, ''), COUNT(*) FROM tasks GROUP BY 1")
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return map[string]int{}, nil
		}
		return nil, fmt.Errorf("count tasks in %s: %w", path, err)
	}
	defer func() { _ = rows.Close() }()

	counts := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("scan task counts in %s: %w", path, err)
		}
		counts[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read task counts in %s: %w", path, err)
	}
	return counts, nil
}
