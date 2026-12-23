package cli

// `task create` printed prose under --format json|yaml: the human lines
// were written with fmt.Fprintf and the format flag was never consulted,
// so a script could not read the new task's id without parsing text or
// issuing a second `task show`.
//
// These run the real binary: --format and --dry-run are kit-owned global
// flags registered by the production root.

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// runTLCStdout runs the binary and returns stdout alone, so a stray hint
// or notice on stderr cannot hide a corrupted document.
func runTLCStdout(t *testing.T, bin, cwd string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, args...)
	cmd.Env = env
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("tlc %v: %v\nstdout:\n%s\nstderr:\n%s", args, err, stdout.String(), stderr.String())
	}
	return stdout.String()
}

func decodeCreateDoc(t *testing.T, format, out string) map[string]any {
	t.Helper()
	var doc map[string]any
	switch format {
	case "json":
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("stdout is not one JSON object: %v\n%s", err, out)
		}
	case "yaml":
		if err := yaml.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("stdout is not one YAML mapping: %v\n%s", err, out)
		}
	}
	return doc
}

func TestTaskCreateStructuredFormats(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format+"/real", func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, customStatusConfig)
			out := runTLCStdout(t, bin, home, env,
				"task", "create", "probe real", "--format", format, "-p", "P1", "--tag", "alpha")
			doc := decodeCreateDoc(t, format, out)

			if doc["title"] != "probe real" {
				t.Errorf("title = %v, want probe real\n%s", doc["title"], out)
			}
			if doc["display_id"] != "T-0001" {
				t.Errorf("display_id = %v, want T-0001", doc["display_id"])
			}
			if id, _ := doc["id"].(string); !strings.HasPrefix(id, "task_") {
				t.Errorf("id = %v, want a durable task id", doc["id"])
			}
			for _, k := range []string{"seq", "status", "project_id", "reference", "tags", "priority", "effort", "assigned_to"} {
				if _, ok := doc[k]; !ok {
					t.Errorf("record lacks %q:\n%s", k, out)
				}
			}
			if doc["priority"] != "P1" {
				t.Errorf("priority = %v, want P1", doc["priority"])
			}
			if _, ok := doc["dry_run"]; ok {
				t.Errorf("a real create carries no dry_run marker:\n%s", out)
			}

			// Same field set as one element of `task list`.
			var rows []map[string]any
			listed := runTLCStdout(t, bin, home, env, "task", "list", "--format", "json")
			if err := json.Unmarshal([]byte(listed), &rows); err != nil || len(rows) != 1 {
				t.Fatalf("list: %v rows=%d\n%s", err, len(rows), listed)
			}
			for k := range rows[0] {
				if _, ok := doc[k]; !ok {
					t.Errorf("create record lacks list field %q", k)
				}
			}
		})

		t.Run(format+"/dry-run", func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, customStatusConfig)
			runTLCOK(t, bin, home, env, "task", "create", "seed one")
			out := runTLCStdout(t, bin, home, env,
				"task", "create", "probe dry", "--dry-run", "--format", format, "-p", "P1", "--tag", "alpha")
			plan := decodePlan(t, format, out)

			if plan.Command != "tlc task create" {
				t.Errorf("command = %q, want tlc task create\n%s", plan.Command, out)
			}
			if plan.GeneratedAt == "" {
				t.Errorf("plan lacks generated_at:\n%s", out)
			}
			if len(plan.Effects) != 1 {
				t.Fatalf("effects = %d, want one (the task row):\n%s", len(plan.Effects), out)
			}
			e := plan.Effects[0]
			if e.Kind != "create" || !strings.HasPrefix(e.Target, "task:") {
				t.Errorf("effect = %+v, want a create of a task:\n%s", e, out)
			}
			for _, want := range []string{"probe dry", "P1", "alpha"} {
				if !strings.Contains(e.Detail, want) {
					t.Errorf("effect detail %q lacks %q", e.Detail, want)
				}
			}
			// The plan is not the entity: no record fields at the top level.
			raw := decodeCreateDoc(t, format, out)
			for _, k := range []string{"dry_run", "title", "seq", "display_id", "id", "status"} {
				if _, ok := raw[k]; ok {
					t.Errorf("plan carries entity key %q:\n%s", k, out)
				}
			}

			listed := runTLCOK(t, bin, home, env, "task", "list")
			if strings.Contains(listed, "probe dry") {
				t.Errorf("dry run wrote a row:\n%s", listed)
			}
			// No seq burned either.
			next := runTLCStdout(t, bin, home, env, "task", "create", "next", "--format", "json")
			if got := decodeCreateDoc(t, "json", next)["display_id"]; got != "T-0002" {
				t.Errorf("next display_id = %v, want T-0002 (dry run burned a seq)", got)
			}
		})

		t.Run(format+"/dry-run-new-track", func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, customStatusConfig)
			out := runTLCStdout(t, bin, home, env,
				"task", "create", "probe dry", "--dry-run", "--no-prompt", "--track", "fresh-track", "--format", format)
			plan := decodePlan(t, format, out)

			if len(plan.Effects) != 2 {
				t.Fatalf("effects = %d, want the track and the task:\n%s", len(plan.Effects), out)
			}
			if plan.Effects[0].Kind != "create" || plan.Effects[0].Target != "track:fresh-track" {
				t.Errorf("first effect = %+v, want the auto-created track:\n%s", plan.Effects[0], out)
			}
			if !strings.HasPrefix(plan.Effects[1].Target, "task:") || !strings.Contains(plan.Effects[1].Detail, "fresh-track") {
				t.Errorf("second effect = %+v, want the task linked to the track", plan.Effects[1])
			}
			if listed := runTLCStdout(t, bin, home, env, "track", "list", "--format", "json"); strings.Contains(listed, "fresh-track") {
				t.Errorf("dry run created the track:\n%s", listed)
			}
		})
	}
}

// planEffect and planDoc are the plan document kit's RenderPlan writes.
type planEffect struct {
	Kind       string `json:"kind" yaml:"kind"`
	Target     string `json:"target" yaml:"target"`
	Reversible bool   `json:"reversible" yaml:"reversible"`
	Detail     string `json:"detail" yaml:"detail"`
}

type planDoc struct {
	Command     string       `json:"command" yaml:"command"`
	Effects     []planEffect `json:"effects" yaml:"effects"`
	Warnings    []string     `json:"warnings" yaml:"warnings"`
	GeneratedAt string       `json:"generated_at" yaml:"generated_at"`
}

func decodePlan(t *testing.T, format, out string) planDoc {
	t.Helper()
	var p planDoc
	var err error
	switch format {
	case "json":
		err = json.Unmarshal([]byte(out), &p)
	case "yaml":
		err = yaml.Unmarshal([]byte(out), &p)
	}
	if err != nil {
		t.Fatalf("stdout is not one %s plan: %v\n%s", format, err, out)
	}
	return p
}

// TestTaskCreateHumanOutputUnchanged pins the default rendering.
func TestTaskCreateHumanOutputUnchanged(t *testing.T) {
	t.Parallel()
	bin, home, env := statusVocabFixture(t, customStatusConfig)

	if got := runTLCStdout(t, bin, home, env, "task", "create", "plain one"); got != "Created task T-0001: plain one\n" {
		t.Errorf("human create output changed: %q", got)
	}
	got := runTLCStdout(t, bin, home, env, "task", "create", "plain two", "--dry-run")
	if !strings.HasPrefix(got, "Dry run — would create task: plain two\n  Status: ") {
		t.Errorf("human dry-run output changed: %q", got)
	}
}
