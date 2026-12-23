package storage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

// seedSeqDB builds a file DB at schema version upTo using the
// original one-autocommit-per-migration strategy, as older tlc builds did.
func seedSeqDB(t *testing.T, path string, upTo int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	for _, p := range []string{"PRAGMA foreign_keys = ON;", "PRAGMA journal_mode = WAL;"} {
		if _, err := db.ExecContext(ctx, p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	for _, m := range migrations {
		if m.version > upTo {
			break
		}
		if _, err := db.ExecContext(ctx, m.query); err != nil {
			t.Fatalf("legacy v%d: %v", m.version, err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES (?)", m.version); err != nil {
			t.Fatalf("legacy record v%d: %v", m.version, err)
		}
	}
}

// schemaOf returns name -> normalized DDL for every schema object.
func schemaOf(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(),
		"SELECT type||':'||name, COALESCE(sql,'') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%'")
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			t.Fatal(err)
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrateTx_FreshDBReachesLatest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer s.Close()
	v, err := s.SchemaVersion()
	if err != nil || v != LatestMigrationVersion {
		t.Fatalf("version = %d, %v; want %d", v, err, LatestMigrationVersion)
	}
	var n int
	if err := s.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM schema_migrations").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != len(migrations) {
		t.Fatalf("schema_migrations rows = %d, want %d", n, len(migrations))
	}
	var fk int
	if err := s.db.QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v; want 1", fk, err)
	}
}

func TestMigrateTx_UpgradeFromEveryVersionMatchesSequential(t *testing.T) {
	ctx := context.Background()
	for from := 1; from < LatestMigrationVersion; from++ {
		t.Run(fmt.Sprintf("from_v%d", from), func(t *testing.T) {
			dir := t.TempDir()
			want := filepath.Join(dir, "want.sqlite")
			got := filepath.Join(dir, "got.sqlite")
			seedSeqDB(t, want, from) // oracle: sequential autocommit upgrade
			seedSeqDB(t, got, from)
			seedRest(t, want, from)

			s, err := NewSQLiteStorage(got)
			if err != nil {
				t.Fatalf("upgrade from v%d: %v", from, err)
			}
			defer s.Close()
			if v, _ := s.SchemaVersion(); v != LatestMigrationVersion {
				t.Fatalf("version = %d, want %d", v, LatestMigrationVersion)
			}
			odb, err := sql.Open("sqlite", want)
			if err != nil {
				t.Fatal(err)
			}
			defer odb.Close()
			if a, b := schemaOf(t, s.db), schemaOf(t, odb); !reflect.DeepEqual(a, b) {
				t.Fatalf("schema differs from sequential upgrade\ngot:  %v\nwant: %v", a, b)
			}
			var fk int
			if err := s.db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
				t.Fatalf("foreign_keys = %d, %v; want 1", fk, err)
			}
		})
	}
}

// seedRest applies the remaining migrations one autocommit at a time.
func seedRest(t *testing.T, path string, from int) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON;"); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version <= from {
			continue
		}
		if _, err := db.ExecContext(ctx, m.query); err != nil {
			t.Fatalf("sequential v%d: %v", m.version, err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES (?)", m.version); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMigrateTx_FailureRollsBackToPreviousVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	const from = 10
	seedSeqDB(t, path, from)

	orig := migrations
	t.Cleanup(func() { migrations = orig })
	migrations = append(append([]migration{}, orig...), migration{
		version: LatestMigrationVersion + 1,
		query:   `CREATE TABLE partial_table (id INTEGER); THIS IS NOT SQL;`,
	})

	if s, err := NewSQLiteStorage(path); err == nil {
		s.Close()
		t.Fatal("expected migration failure")
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRowContext(context.Background(), "SELECT MAX(version) FROM schema_migrations").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if v != from {
		t.Fatalf("version after failure = %d, want %d", v, from)
	}
	for _, tbl := range []string{"partial_table", "audit_runs", "recipe_runs"} {
		var n int
		if err := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM sqlite_master WHERE name = ?", tbl).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("table %s survived failed migration", tbl)
		}
	}
	// DB must still be migratable once the fault is gone.
	migrations = orig
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatalf("retry after fix: %v", err)
	}
	defer s.Close()
	if sv, _ := s.SchemaVersion(); sv != LatestMigrationVersion {
		t.Fatalf("retry version = %d", sv)
	}
}

func TestMigrateTx_BackupStillTaken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "db.sqlite")
	seedSeqDB(t, path, 12)
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	baks, _ := filepath.Glob(filepath.Join(dir, backupSubdir, "*.bak"))
	if len(baks) == 0 {
		t.Fatalf("no backup under %s", filepath.Join(dir, backupSubdir))
	}
}

func TestMigrateTx_ConcurrentFreshOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	const n = 4
	var wg sync.WaitGroup
	errs := make([]error, n)
	stores := make([]*SQLiteStorage, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			stores[i], errs[i] = NewSQLiteStorage(path)
		}(i)
	}
	close(start)
	wg.Wait()
	for i := range errs {
		if errs[i] != nil {
			t.Errorf("open %d: %v", i, errs[i])
			continue
		}
		defer stores[i].Close()
		if v, _ := stores[i].SchemaVersion(); v != LatestMigrationVersion {
			t.Errorf("open %d version = %d", i, v)
		}
	}
}

// A table rebuild (v8 drops a table task_logs references with ON DELETE
// CASCADE) must not cascade: enforcement is off for the whole batch.
func TestMigrateTx_RebuildDoesNotCascadeDeleteChildRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	seedSeqDB(t, path, 7)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO tasks (project_id, id, title, status, created_at, updated_at) VALUES ('p', 'T-1', 'x', 'pending', 't', 't')`,
		`INSERT INTO task_logs (project_id, task_id, timestamp, by, action, note) VALUES ('p', 'T-1', 't', 'b', 'a', 'n')`,
	} {
		if _, err := db.ExecContext(context.Background(), q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	db.Close()

	orig := migrations
	t.Cleanup(func() { migrations = orig })
	migrations = nil // through v8 only; later ones drop these tables
	for _, m := range orig {
		if m.version <= 8 {
			migrations = append(migrations, m)
		}
	}

	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err := s.db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM task_logs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("task_logs rows = %d, %v; want 1 (cascade must not fire)", n, err)
	}
	var fk int
	if err := s.db.QueryRowContext(context.Background(), "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v; want 1", fk, err)
	}
}

// BenchmarkFreshOpen measures a full open of a brand-new on-disk DB,
// migrations included.
func BenchmarkFreshOpen(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < b.N; i++ {
		s, err := NewSQLiteStorage(filepath.Join(dir, fmt.Sprintf("db%d.sqlite", i)))
		if err != nil {
			b.Fatal(err)
		}
		s.Close()
	}
}

// captureLog redirects the std logger for the test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

// seedDangling inserts an audit_run_steps row whose parent run is missing,
// with enforcement off so SQLite accepts it.
func seedDangling(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	for _, q := range []string{
		"PRAGMA foreign_keys = OFF",
		`INSERT INTO audit_run_steps (project_id, tool, run_id, seq, name, status, detail)
		 VALUES ('p', 't', 'missing-run', 1, 'n', 's', 'SENSITIVE-DETAIL')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed dangling: %v", err)
		}
	}
}

func TestMigrateTx_WarnsOnDanglingFKAfterMigrating(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	seedSeqDB(t, path, 20)
	seedDangling(t, path)
	buf := captureLog(t)

	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatalf("open must succeed despite violations: %v", err)
	}
	defer s.Close()
	out := buf.String()
	if n := strings.Count(out, "foreign_key_check"); n != 1 {
		t.Fatalf("want exactly one warning, got %d:\n%s", n, out)
	}
	if !strings.Contains(out, "audit_run_steps=1") {
		t.Fatalf("warning must name table and count:\n%s", out)
	}
	if strings.Contains(out, "SENSITIVE-DETAIL") || strings.Contains(out, "missing-run") {
		t.Fatalf("warning leaks row data:\n%s", out)
	}
}

func TestMigrateTx_NoWarnOnCleanDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	seedSeqDB(t, path, 20)
	buf := captureLog(t)
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if strings.Contains(buf.String(), "foreign_key_check") {
		t.Fatalf("unexpected warning:\n%s", buf.String())
	}
}

func TestMigrateTx_NoFKCheckWhenNothingPending(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	seedSeqDB(t, path, LatestMigrationVersion)
	seedDangling(t, path)
	buf := captureLog(t)
	s, err := NewSQLiteStorage(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if strings.Contains(buf.String(), "foreign_key_check") {
		t.Fatalf("check must not run when nothing migrated:\n%s", buf.String())
	}
}

// walProbe wraps a *sql.DB, counting WAL switches and optionally injecting
// errors into them.
type walProbe struct {
	*sql.DB
	switches int
	failWith func(call int) error
}

func (p *walProbe) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	if strings.Contains(q, "journal_mode = WAL") {
		p.switches++
		if p.failWith != nil {
			if err := p.failWith(p.switches); err != nil {
				return nil, err
			}
		}
	}
	return p.DB.ExecContext(ctx, q, args...)
}

// realBusyErr produces a genuine driver SQLITE_BUSY: one connection holds
// the write lock, another (busy_timeout 0) tries to take it.
func realBusyErr(t *testing.T) error {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "busy.sqlite")
	holder, err := openRaw(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Close()
	if _, err := holder.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	other, err := openRaw(t, path).Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	_, err = other.ExecContext(ctx, "BEGIN IMMEDIATE")
	if err == nil {
		t.Fatal("expected SQLITE_BUSY")
	}
	return err
}

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestEnableWAL_SkipsSwitchWhenAlreadyWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	if _, err := openRaw(t, path).ExecContext(context.Background(), "PRAGMA journal_mode = WAL"); err != nil {
		t.Fatal(err)
	}
	p := &walProbe{DB: openRaw(t, path)}
	if err := enableWAL(context.Background(), p, time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if p.switches != 0 {
		t.Fatalf("switch ran %d times on a WAL database, want 0", p.switches)
	}
}

func TestEnableWAL_SwitchesWhenNotWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.sqlite")
	p := &walProbe{DB: openRaw(t, path)}
	if err := enableWAL(context.Background(), p, time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if p.switches != 1 {
		t.Fatalf("switches = %d, want 1", p.switches)
	}
	var mode string
	if err := p.QueryRowContext(context.Background(), "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
}

func TestEnableWAL_RetriesBusyThenSucceeds(t *testing.T) {
	p := &walProbe{DB: openRaw(t, filepath.Join(t.TempDir(), "db.sqlite"))}
	p.failWith = func(call int) error {
		if call < 3 {
			return realBusyErr(t)
		}
		return nil
	}
	if err := enableWAL(context.Background(), p, time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if p.switches != 3 {
		t.Fatalf("switches = %d, want 3", p.switches)
	}
}

func TestEnableWAL_BusyBoundedThenWrapsOriginal(t *testing.T) {
	p := &walProbe{DB: openRaw(t, filepath.Join(t.TempDir(), "db.sqlite"))}
	busy := realBusyErr(t)
	p.failWith = func(int) error { return busy }
	err := enableWAL(context.Background(), p, 50*time.Millisecond, 10*time.Millisecond)
	if !errors.Is(err, busy) {
		t.Fatalf("err = %v, want it to wrap the original", err)
	}
	if p.switches < 2 {
		t.Fatalf("switches = %d, want at least one retry", p.switches)
	}
}

func TestEnableWAL_NonBusyErrorNotRetried(t *testing.T) {
	p := &walProbe{DB: openRaw(t, filepath.Join(t.TempDir(), "db.sqlite"))}
	boom := errors.New("disk I/O error")
	p.failWith = func(int) error { return boom }
	err := enableWAL(context.Background(), p, time.Second, time.Millisecond)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want wrapped %v", err, boom)
	}
	if p.switches != 1 {
		t.Fatalf("switches = %d, want 1 (no retry)", p.switches)
	}
}

func TestIsBusy_ClassifiesByDriverCode(t *testing.T) {
	if !isBusy(realBusyErr(t)) {
		t.Fatal("real SQLITE_BUSY not classified busy")
	}
	if !isBusy(fmt.Errorf("wrapped: %w", realBusyErr(t))) {
		t.Fatal("wrapped SQLITE_BUSY not classified busy")
	}
	_, err := openRaw(t, filepath.Join(t.TempDir(), "x.sqlite")).ExecContext(context.Background(), "NOT SQL")
	if err == nil || isBusy(err) {
		t.Fatalf("syntax error classified busy: %v", err)
	}
	if isBusy(errors.New("database is locked (5) (SQLITE_BUSY)")) {
		t.Fatal("untyped error with busy text must not be classified by string")
	}
}

func TestEnableWAL_CtxCancelStopsBackoff(t *testing.T) {
	p := &walProbe{DB: openRaw(t, filepath.Join(t.TempDir(), "db.sqlite"))}
	busy := realBusyErr(t)
	ctx, cancel := context.WithCancel(context.Background())
	p.failWith = func(int) error { cancel(); return busy }
	start := time.Now()
	err := enableWAL(ctx, p, time.Hour, 30*time.Second)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, busy) {
		t.Fatalf("err = %v, want cancel + busy", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("backoff ignored ctx")
	}
}
