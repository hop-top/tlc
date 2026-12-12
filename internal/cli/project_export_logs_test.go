package cli

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"hop.top/tlc/internal/core"
)

// logSeq is the comparable part of a log entry: what a reader sees, minus
// the database-assigned id.
type logSeq struct {
	Timestamp time.Time
	Action    string
	Note      string
}

// seedLogHistories gives each seeded task a multi-entry history, inserted
// oldest first so ascending id order is the true order, and returns the
// expected sequence per task id.
func seedLogHistories(t *testing.T, tasks []*core.Task) map[string][]logSeq {
	t.Helper()
	ctx := context.Background()
	s, err := getStorageRaw()
	if err != nil {
		t.Fatalf("getStorageRaw: %v", err)
	}
	defer func() { _ = s.Close() }()

	base := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	want := map[string][]logSeq{}
	for i, task := range tasks {
		for j, action := range []string{"CREATED", "CLAIMED", "NOTE", "DONE"} {
			e := &core.LogEntry{
				TaskID:    task.ID,
				Timestamp: base.Add(time.Duration(i*10+j) * time.Minute),
				By:        "kai",
				Action:    action,
				Note:      fmt.Sprintf("note-%d-%d", i, j),
			}
			if err := s.AddLog(ctx, e); err != nil {
				t.Fatalf("AddLog: %v", err)
			}
			want[task.ID] = append(want[task.ID], logSeq{e.Timestamp, e.Action, e.Note})
		}
	}
	return want
}

// logsByID returns each task's log sequence in ascending log id order,
// read straight from the database.
func logsByID(t *testing.T, dbPath string, tasks []*core.Task) map[string][]logSeq {
	t.Helper()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = db.Close() }()
	got := map[string][]logSeq{}
	for _, task := range tasks {
		got[task.ID] = queryLogSeqs(t, db, task.ID)
	}
	return got
}

func queryLogSeqs(t *testing.T, db *sql.DB, taskID string) []logSeq {
	t.Helper()
	rows, err := db.QueryContext(context.Background(),
		"SELECT timestamp, action, note FROM task_logs WHERE task_id = ? ORDER BY id ASC", taskID)
	if err != nil {
		t.Fatalf("query logs: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var seqs []logSeq
	for rows.Next() {
		var ts, action, note string
		if err := rows.Scan(&ts, &action, &note); err != nil {
			t.Fatal(err)
		}
		parsed, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			t.Fatalf("parse %q: %v", ts, err)
		}
		seqs = append(seqs, logSeq{parsed.UTC(), action, note})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return seqs
}

func actionsOf(seqs []logSeq) []string {
	out := make([]string, 0, len(seqs))
	for _, g := range seqs {
		out = append(out, g.Action)
	}
	return out
}

func assertLogSeqs(t *testing.T, got, want map[string][]logSeq) {
	t.Helper()
	for id, w := range want {
		g := got[id]
		if len(g) != len(w) {
			t.Errorf("task %s: %d logs, want %d", id, len(g), len(w))
			continue
		}
		for i := range w {
			if !g[i].Timestamp.Equal(w[i].Timestamp) || g[i].Action != w[i].Action || g[i].Note != w[i].Note {
				t.Errorf("task %s entry %d (by id): got %+v, want %+v", id, i, g[i], w[i])
			}
		}
	}
}

func TestProjectExportImportKeepsLogOrder(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			withTestLock(func() {
				resetTestDB(t)
				_, tasks := seedExportProject(t)
				want := seedLogHistories(t, tasks)

				file := filepath.Join(t.TempDir(), "export."+format)
				if out, err := runProjectCmd(t, "export", file, "--format", format); err != nil {
					t.Fatalf("export: %v\n%s", err, out)
				}

				dbPath := resetTestDB(t)
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}
				assertLogSeqs(t, logsByID(t, dbPath, tasks), want)
			})
		})
	}
}

// Export files written before the fix list each task's entries newest
// first with their original ids; they must import in true order.
func TestProjectImportOldLayoutLogOrder(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			withTestLock(func() {
				dbPath := resetTestDB(t)
				var file string
				if format == "json" {
					file = filepath.Join(t.TempDir(), "old.json")
					writeOldLayoutFile(t, file, true)
				} else {
					file = filepath.Join(t.TempDir(), "old.yaml")
					writeOldLayoutFile(t, file, false)
				}
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}
				actions := actionsOf(logsByID(t, dbPath, []*core.Task{{ID: "T-0001"}})["T-0001"])
				if strings.Join(actions, ",") != "CREATED,CLAIMED,DONE" {
					t.Errorf("actions by id = %v, want CREATED,CLAIMED,DONE", actions)
				}
			})
		})
	}
}

// Entries without ids are ordered by timestamp; file order breaks ties.
func TestProjectImportLogsWithoutIDsOrderByTimestamp(t *testing.T) {
	withTestLock(func() {
		dbPath := resetTestDB(t)
		file := filepath.Join(t.TempDir(), "noid.json")
		body := `{"version":"1","tasks":[{"id":"T-0001","title":"x","status":"todo","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}],
"logs":[
{"task_id":"T-0001","timestamp":"2026-01-01T00:00:03Z","by":"a","action":"C","note":""},
{"task_id":"T-0001","timestamp":"2026-01-01T00:00:01Z","by":"a","action":"A","note":""},
{"task_id":"T-0001","timestamp":"2026-01-01T00:00:02Z","by":"a","action":"B1","note":""},
{"task_id":"T-0001","timestamp":"2026-01-01T00:00:02Z","by":"a","action":"B2","note":""}]}`
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		actions := actionsOf(logsByID(t, dbPath, []*core.Task{{ID: "T-0001"}})["T-0001"])
		if strings.Join(actions, ",") != "A,B1,B2,C" {
			t.Errorf("actions by id = %v, want A,B1,B2,C", actions)
		}
	})
}

// Export writes each task's entries oldest first.
func TestProjectExportLogsAscending(t *testing.T) {
	withTestLock(func() {
		resetTestDB(t)
		_, tasks := seedExportProject(t)
		seedLogHistories(t, tasks)
		file := filepath.Join(t.TempDir(), "export.json")
		if out, err := runProjectCmd(t, "export", file, "--format", "json"); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		exp := readExportFile(t, file)
		last := map[string]int64{}
		for _, l := range exp.Logs {
			if l.ID <= last[l.TaskID] {
				t.Fatalf("task %s: log id %d after %d; want ascending", l.TaskID, l.ID, last[l.TaskID])
			}
			last[l.TaskID] = l.ID
		}
		if len(exp.Logs) == 0 {
			t.Fatal("no logs exported")
		}
	})
}

func writeOldLayoutFile(t *testing.T, path string, asJSON bool) {
	t.Helper()
	var body string
	if asJSON {
		body = `{"version":"1","tasks":[{"id":"T-0001","title":"Old","status":"done","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}],
"logs":[
{"id":9,"task_id":"T-0001","timestamp":"2026-01-01T00:00:03Z","by":"a","action":"DONE","note":"three"},
{"id":8,"task_id":"T-0001","timestamp":"2026-01-01T00:00:02Z","by":"a","action":"CLAIMED","note":"two"},
{"id":7,"task_id":"T-0001","timestamp":"2026-01-01T00:00:01Z","by":"a","action":"CREATED","note":"one"}]}`
	} else {
		body = `version: "1"
tasks:
  - id: T-0001
    title: Old
    status: done
    created_at: 2026-01-01T00:00:00Z
    updated_at: 2026-01-01T00:00:00Z
logs:
  - id: 9
    task_id: T-0001
    timestamp: 2026-01-01T00:00:03Z
    by: a
    action: DONE
    note: three
  - id: 8
    task_id: T-0001
    timestamp: 2026-01-01T00:00:02Z
    by: a
    action: CLAIMED
    note: two
  - id: 7
    task_id: T-0001
    timestamp: 2026-01-01T00:00:01Z
    by: a
    action: CREATED
    note: one
`
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readExportFile(t *testing.T, path string) core.ProjectExport {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var exp core.ProjectExport
	if err := json.Unmarshal(data, &exp); err != nil {
		t.Fatal(err)
	}
	return exp
}
