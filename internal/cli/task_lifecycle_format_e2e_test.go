package cli

// The task write verbs printed prose under --format json|yaml: each wrote
// its own line with fmt.Fprintf (some straight to os.Stdout) and never
// consulted the format. They now hand the changed tasks to taskResult,
// which renders one array of task records.
//
// These run the real binary against a throwaway project; --format and
// --dry-run are kit-owned globals registered by the production root.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
	"hop.top/tlc/internal/core"
)

// decodeRecords parses stdout as exactly one JSON or YAML document holding
// an array of objects. Trailing output after the document fails the test.
func decodeRecords(t *testing.T, format, out string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	switch format {
	case "json":
		dec := json.NewDecoder(strings.NewReader(out))
		if err := dec.Decode(&rows); err != nil {
			t.Fatalf("stdout is not a JSON array: %v\n%s", err, out)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			t.Fatalf("stdout holds more than one JSON document:\n%s", out)
		}
	case "yaml":
		dec := yaml.NewDecoder(strings.NewReader(out))
		if err := dec.Decode(&rows); err != nil {
			t.Fatalf("stdout is not a YAML sequence: %v\n%s", err, out)
		}
		var extra any
		if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
			t.Fatalf("stdout holds more than one YAML document:\n%s", out)
		}
	}
	if rows == nil {
		rows = []map[string]any{}
	}
	return rows
}

// decodeObject parses stdout as exactly one JSON or YAML object.
func decodeObject(t *testing.T, format, out string) map[string]any {
	t.Helper()
	var doc map[string]any
	switch format {
	case "json":
		dec := json.NewDecoder(strings.NewReader(out))
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("stdout is not a JSON object: %v\n%s", err, out)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			t.Fatalf("stdout holds more than one JSON document:\n%s", out)
		}
	case "yaml":
		dec := yaml.NewDecoder(strings.NewReader(out))
		if err := dec.Decode(&doc); err != nil {
			t.Fatalf("stdout is not a YAML mapping: %v\n%s", err, out)
		}
		var extra any
		if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
			t.Fatalf("stdout holds more than one YAML document:\n%s", out)
		}
	}
	return doc
}

type lifecycleCase struct {
	name  string
	setup [][]string // run before, human format, must succeed
	args  []string   // the verb under test, without --format
	ids   []string   // display ids expected in the array, in order
	want  map[string]any
}

func lifecycleCases() []lifecycleCase {
	claim := []string{"task", "claim", "T-0001"}
	claim2 := []string{"task", "claim", "T-0002"}
	submit := []string{"task", "submit", "T-0001"}
	return []lifecycleCase{
		{
			name: "assign", args: []string{"task", "assign", "alice", "T-0001", "T-0002"},
			ids: []string{"T-0001", "T-0002"}, want: map[string]any{"assigned_to": "alice"},
		},
		{
			name: "claim", args: claim, ids: []string{"T-0001"},
			want: map[string]any{"status": "in_progress"},
		},
		{
			name: "unclaim", setup: [][]string{claim}, args: []string{"task", "unclaim", "T-0001", "--confirm=yes"},
			ids: []string{"T-0001"}, want: map[string]any{"status": "todo", "assigned_to": nil},
		},
		{
			name: "unassign", setup: [][]string{{"task", "assign", "alice", "T-0001"}},
			args: []string{"task", "unassign", "T-0001", "--note", "handing back", "--confirm=yes"},
			ids:  []string{"T-0001"}, want: map[string]any{"assigned_to": nil},
		},
		{
			name: "block", args: []string{"task", "block", "T-0001", "--note", "waiting on vendor"},
			ids: []string{"T-0001"}, want: map[string]any{"blocked_reason": "waiting on vendor"},
		},
		{
			name: "unblock", setup: [][]string{{"task", "block", "T-0001", "--note", "waiting"}},
			args: []string{"task", "unblock", "T-0001"},
			ids:  []string{"T-0001"}, want: map[string]any{"blocked_reason": nil},
		},
		{
			name: "complete", setup: [][]string{claim, claim2},
			args: []string{"task", "complete", "T-0001", "T-0002"},
			ids:  []string{"T-0001", "T-0002"}, want: map[string]any{"status": "done"},
		},
		{
			name: "reopen", setup: [][]string{claim, {"task", "complete", "T-0001"}},
			args: []string{"task", "reopen", "T-0001", "--note", "not done"},
			ids:  []string{"T-0001"}, want: map[string]any{"status": "todo"},
		},
		{
			name: "cancel", args: []string{"task", "cancel", "T-0001", "--note", "superseded"},
			ids: []string{"T-0001"}, want: map[string]any{"status": "cancelled"},
		},
		{
			name: "submit", setup: [][]string{claim}, args: submit,
			ids: []string{"T-0001"}, want: map[string]any{"status": "in_review"},
		},
		{
			name: "approve", setup: [][]string{claim, submit}, args: []string{"task", "approve", "T-0001"},
			ids: []string{"T-0001"}, want: map[string]any{"status": "done"},
		},
		{
			name: "reject", setup: [][]string{claim, submit},
			args: []string{"task", "reject", "T-0001", "--reason", "tests missing"},
			ids:  []string{"T-0001"}, want: map[string]any{"status": "in_progress"},
		},
		{
			name: "delete", args: []string{"task", "delete", "T-0001", "T-0002", "--yes", "--note", "dup"},
			ids: []string{"T-0001", "T-0002"}, want: map[string]any{"archived": false},
		},
		{
			name: "update", args: []string{"task", "update", "T-0001", "T-0002", "--priority", "P0"},
			ids: []string{"T-0001", "T-0002"}, want: map[string]any{"priority": "P0"},
		},
	}
}

// withTestUser pins the caller identity: claim assigns the current user, and
// a host without a login name (a container, a CI root) has none to assign.
func withTestUser(env []string) []string {
	return append(env, "TLC_USER=tester")
}

// lifecycleFixture is a throwaway project with two seeded tasks and the
// built-in workflow.
func lifecycleFixture(t *testing.T) (bin, home string, env []string) {
	t.Helper()
	bin, home, env = statusVocabFixture(t, defaultStatusConfig)
	env = withTestUser(env)
	runTLCOK(t, bin, home, env, "task", "create", "seed one")
	runTLCOK(t, bin, home, env, "task", "create", "seed two")
	return bin, home, env
}

func TestTaskLifecycleStructuredFormats(t *testing.T) {
	t.Parallel()
	for _, c := range lifecycleCases() {
		for _, format := range []string{"json", "yaml"} {
			t.Run(c.name+"/"+format, func(t *testing.T) {
				bin, home, env := lifecycleFixture(t)
				for _, s := range c.setup {
					runTLCOK(t, bin, home, env, s...)
				}
				out := runTLCStdout(t, bin, home, env, append(append([]string{}, c.args...), "--format", format)...)
				rows := decodeRecords(t, format, out)

				if len(rows) != len(c.ids) {
					t.Fatalf("records = %d, want %d:\n%s", len(rows), len(c.ids), out)
				}
				for i, id := range c.ids {
					if rows[i]["display_id"] != id {
						t.Errorf("record %d display_id = %v, want %s", i, rows[i]["display_id"], id)
					}
					for _, k := range taskRecordFields {
						if _, ok := rows[i][k]; !ok {
							t.Errorf("record %d lacks field %q:\n%s", i, k, out)
						}
					}
					for k, v := range c.want {
						if rows[i][k] != v {
							t.Errorf("record %d %s = %v, want %v", i, k, rows[i][k], v)
						}
					}
				}
			})
		}
	}
}

// Human output is what it was: the structured path must not leak into it.
func TestTaskLifecycleHumanOutputUnchanged(t *testing.T) {
	t.Parallel()
	bin, home, env := lifecycleFixture(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"task", "claim", "T-0001"}, "Claimed task T-0001\n"},
		{[]string{"task", "assign", "bob", "T-0001", "T-0002"}, "Assigned task T-0001 to bob\nAssigned task T-0002 to bob\n"},
		{[]string{"task", "update", "T-0001", "--priority", "P1"}, "Updated task T-0001\n"},
		{[]string{"task", "complete", "T-0001"}, "Completed task T-0001\n"},
		{[]string{"task", "delete", "T-0001", "--yes", "--note", "x"}, "Deleted task T-0001\n"},
	} {
		if got := runTLCStdout(t, bin, home, env, c.args...); got != c.want {
			t.Errorf("tlc %v stdout = %q, want %q", c.args, got, c.want)
		}
	}
}

// A dry run under a structured format is kit's plan, one effect per task,
// and writes nothing.
func TestTaskLifecycleDryRunPlan(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := lifecycleFixture(t)
			out := runTLCStdout(t, bin, home, env,
				"task", "claim", "T-0001", "T-0002", "--dry-run", "--format", format)
			plan := decodePlan(t, format, out)
			if plan.Command != "tlc task claim" || len(plan.Effects) != 2 {
				t.Fatalf("plan = %+v, want two effects of tlc task claim:\n%s", plan, out)
			}
			for _, e := range plan.Effects {
				if e.Kind != "update" || !strings.HasPrefix(e.Target, "task:") {
					t.Errorf("effect = %+v, want an update of a task", e)
				}
			}
			if shown := runTLCStdout(t, bin, home, env, "task", "show", "T-0001", "--format", "json"); !strings.Contains(shown, `"status": "todo"`) {
				t.Errorf("dry run changed the task:\n%s", shown)
			}
		})
	}
}

// Write semantics: a failing id keeps its error envelope and exit code, and
// the ids that succeeded are still reported.
func TestTaskLifecyclePartialFailureKeepsExit(t *testing.T) {
	t.Parallel()
	bin, home, env := lifecycleFixture(t)
	runTLCOK(t, bin, home, env, "task", "claim", "T-0001")
	runTLCOK(t, bin, home, env, "task", "complete", "T-0001")

	cmd := exec.CommandContext(t.Context(), bin, "task", "reopen", "T-0001", "T-0002", "--note", "x", "--format", "json")
	cmd.Env, cmd.Dir = env, home
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() == 0 {
		t.Fatalf("want a non-zero exit, got %v", err)
	}
	rows := decodeRecords(t, "json", stdout.String())
	if len(rows) != 1 || rows[0]["display_id"] != "T-0001" {
		t.Errorf("want the one reopened record, got:\n%s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "T-0002") {
		t.Errorf("stderr lacks the failure for T-0002:\n%s", stderr.String())
	}
}

func TestTaskRemindStructured(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, defaultStatusConfig)
			env = withTestUser(env)
			empty := decodeObject(t, format, runTLCStdout(t, bin, home, env, "task", "remind", "--format", format))
			for _, k := range []string{"overdue", "due_today", "upcoming", "age_nudges"} {
				if v, ok := empty[k].([]any); !ok || len(v) != 0 {
					t.Errorf("empty %s = %v, want []", k, empty[k])
				}
			}
			runTLCOK(t, bin, home, env, "task", "create", "late", "--due", "2020-01-01")
			doc := decodeObject(t, format, runTLCStdout(t, bin, home, env, "task", "remind", "--format", format))
			overdue, _ := doc["overdue"].([]any)
			if len(overdue) != 1 {
				t.Fatalf("overdue = %v, want one task:\n%v", overdue, doc)
			}
			if rec, _ := overdue[0].(map[string]any); rec["title"] != "late" {
				t.Errorf("overdue record = %v, want the late task", overdue[0])
			}
		})
	}
}

func TestTaskSyncProjectionStructured(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := lifecycleFixture(t)
			// Disabled by default: no tasks projected, an empty array.
			if rows := decodeRecords(t, format, runTLCStdout(t, bin, home, env, "task", "sync-projection", "--format", format)); len(rows) != 0 {
				t.Errorf("disabled projection reported %d tasks", len(rows))
			}
		})
	}
}

func TestTaskSyncProjectionEnabledStructured(t *testing.T) {
	t.Parallel()
	const cfg = "storage:\n  db_path: %s\n  filesystem:\n    enabled: true\n"
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, cfg)
			env = withTestUser(env)
			runTLCOK(t, bin, home, env, "task", "create", "seed one")
			rows := decodeRecords(t, format, runTLCStdout(t, bin, home, env, "task", "sync-projection", "--format", format))
			if len(rows) != 1 || rows[0]["title"] != "seed one" {
				t.Errorf("projected records = %v, want the one seeded task", rows)
			}
		})
	}
}

func TestTaskStaleEmptyStructured(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := lifecycleFixture(t)
			if rows := decodeRecords(t, format, runTLCStdout(t, bin, home, env, "task", "stale", "--format", format)); len(rows) != 0 {
				t.Errorf("stale = %v, want an empty array", rows)
			}
			if got := runTLCStdout(t, bin, home, env, "task", "stale"); got != "No stale tasks.\n" {
				t.Errorf("human empty output = %q", got)
			}
		})
	}
}

func TestTaskReprioritiseStructured(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			bin, home, env := lifecycleFixture(t)
			doc := decodeObject(t, format, runTLCStdout(t, bin, home, env, "task", "reprioritise", "--format", format))
			for _, k := range []string{"dry_run", "results", "summary"} {
				if _, ok := doc[k]; !ok {
					t.Errorf("report lacks %q: %v", k, doc)
				}
			}
		})
	}
}

// task move reported json only (and its json path returned an error even on
// success); yaml fell through to text.
func TestWriteMoveRecordsStructured(t *testing.T) {
	recs := []moveRecord{{ID: "task_1", OldRef: "a/T-0001", NewRef: "b/T-0004", FromProject: "a", ToProject: "b"}}
	for _, format := range []string{"json", "yaml"} {
		t.Run(format, func(t *testing.T) {
			var buf bytes.Buffer
			cmd := &cobra.Command{Use: "move"}
			cmd.Flags().String("format", "", "")
			cmd.SetOut(&buf)
			viper.Set("output.format", format)
			t.Cleanup(func() { viper.Set("output.format", "") })

			if err := writeMoveRecords(cmd, recs); err != nil {
				t.Fatalf("writeMoveRecords: %v", err)
			}
			doc := decodeObject(t, format, buf.String())
			moved, _ := doc["moved"].([]any)
			if len(moved) != 1 {
				t.Fatalf("moved = %v, want one record", doc["moved"])
			}
			if m, _ := moved[0].(map[string]any); m["new_ref"] != "b/T-0004" {
				t.Errorf("moved[0] = %v", moved[0])
			}

			buf.Reset()
			if err := writeMoveRecords(cmd, nil); err != nil {
				t.Fatalf("writeMoveRecords(nil): %v", err)
			}
			if m, _ := decodeObject(t, format, buf.String())["moved"].([]any); len(m) != 0 {
				t.Errorf("empty move = %v, want []", m)
			}
		})
	}
}

// The result goes to the command's writer and never to os.Stdout, so a
// caller that redirects the writer (-o <path>) captures all of it.
func TestTaskResultWritesThroughCommandWriter(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	realStdout := os.Stdout
	os.Stdout = w
	t.Cleanup(func() { os.Stdout = realStdout })

	viper.Set("output.format", "json")
	t.Cleanup(func() { viper.Set("output.format", "") })

	var captured bytes.Buffer
	cmd := &cobra.Command{Use: "claim"}
	cmd.Flags().String("format", "", "")
	cmd.SetOut(&captured)

	res, err := newTaskResult(cmd)
	if err != nil {
		t.Fatal(err)
	}
	task := &core.Task{ID: "task_captured", Title: "captured"}
	res.donef(task, "Claimed task %s\n", task.ID)
	if err := res.flush(); err != nil {
		t.Fatal(err)
	}

	_ = w.Close()
	leaked, _ := io.ReadAll(r)
	if len(leaked) != 0 {
		t.Errorf("result leaked to os.Stdout: %q", leaked)
	}
	rows := decodeRecords(t, "json", captured.String())
	if len(rows) != 1 || rows[0]["title"] != "captured" {
		t.Errorf("captured = %s", captured.String())
	}
}

// A routed verb cannot print past its result: no direct fmt.Print* and no
// os.Stdout in the verbs' source.
func TestTaskLifecycleVerbsDoNotPrintDirectly(t *testing.T) {
	files := []string{
		"task_lifecycle.go", "task_lifecycle_block.go", "task_human.go", "task_verbs.go",
		"task_update.go", "task_remind.go", "tasks_sync.go", "task_exec.go",
		"task_move.go", "task_reprioritise.go", "task_stale.go",
	}
	for _, f := range files {
		src, err := os.ReadFile(filepath.Join(testRepoRoot(t), "internal", "cli", f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			l := strings.TrimSpace(line)
			if strings.HasPrefix(l, "//") {
				continue
			}
			if strings.Contains(l, "fmt.Printf(") || strings.Contains(l, "fmt.Println(") || strings.Contains(l, "fmt.Print(") ||
				(strings.Contains(l, "os.Stdout") && !strings.Contains(l, "os.Stdout.Sync()")) {
				t.Errorf("%s:%d prints past the result writer: %s", f, i+1, l)
			}
		}
	}
}

// execFixture plants a fake local agent that reports success, and one task.
func execFixture(t *testing.T) (bin, home string, env []string) {
	t.Helper()
	bin, home, env = statusVocabFixture(t, defaultStatusConfig)
	env = withTestUser(env)
	script := filepath.Join(home, "fake-agent.sh")
	body := "#!/bin/sh\nprintf '%s' '{\"version\":1,\"status\":\"succeeded\",\"exit_code\":0,\"summary\":\"ok\"}' > \"$TLC_RESULTS_PATH\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(home, ".config", "tlc")
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	agents := "agents:\n  fake:\n    binary: " + script + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "agents.yaml"), []byte(agents), 0o600); err != nil {
		t.Fatal(err)
	}
	runTLCOK(t, bin, home, env, "task", "create", "run me")
	return bin, home, env
}

func TestTaskExecuteStructured(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format+"/run", func(t *testing.T) {
			bin, home, env := execFixture(t)
			runTLCOK(t, bin, home, env, "task", "update", "T-0001", "--status", "in_progress", "--assigned-to", "fake")
			out := runTLCStdout(t, bin, home, env, "task", "execute", "T-0001", "--agent", "fake", "--with-pod=false", "--format", format)
			rows := decodeRecords(t, format, out)
			if len(rows) != 1 || rows[0]["display_id"] != "T-0001" {
				t.Fatalf("want one record for T-0001, got:\n%s", out)
			}
			if rows[0]["status"] != "done" {
				t.Errorf("record status = %v, want the post-run state (done)", rows[0]["status"])
			}
		})
		t.Run(format+"/dry-run", func(t *testing.T) {
			bin, home, env := execFixture(t)
			out := runTLCStdout(t, bin, home, env, "task", "execute", "T-0001", "--agent", "fake", "--plan", "--format", format)
			plan := decodePlan(t, format, out)
			if plan.Command != "tlc task execute" || len(plan.Effects) != 1 {
				t.Errorf("plan = %+v, want one effect of tlc task execute:\n%s", plan, out)
			}
		})
	}
}
