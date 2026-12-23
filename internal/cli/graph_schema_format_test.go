package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// In-process tests below pin the default renderings byte for byte; the
// subprocess tests further down exercise the real --format/-f flag, which a
// reused in-process command tree cannot (cobra keeps the first root's
// inherited flags on the shared command globals).

func execInProc(t *testing.T, args ...string) string {
	t.Helper()
	resetTaskFlags()
	helpLLMDialect = "json"
	cmd := newTestCmd()
	cmd.AddCommand(TaskCmd, helpLLMCmd)
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return buf.String()
}

func goldenFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoCLIDir(t), "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestTaskGraph_StyleDotMatchesGolden(t *testing.T) {
	createGraphTasks(t)
	out := execInProc(t, "task", "graph", "--status", "TODO,IN_PROGRESS,DONE", "--style", "dot")
	if want := goldenFile(t, "task_graph_dot.golden"); out != want {
		t.Errorf("dot output drifted\n--- got\n%s\n--- want\n%s", out, want)
	}
}

func TestSchema_DialectOutputMatchesGolden(t *testing.T) {
	resetTestDB(t)
	if got, want := execInProc(t, "schema"), goldenFile(t, "schema_default.golden"); got != want {
		t.Errorf("default schema output drifted")
	}
	if got, want := execInProc(t, "schema", "--dialect", "openai"), goldenFile(t, "schema_openai.golden"); got != want {
		t.Errorf("openai schema output drifted")
	}
}

// --- subprocess ---------------------------------------------------------

func graphFixture(t *testing.T) (bin, cwd string, env []string) {
	t.Helper()
	bin = buildTLCBinary(t)
	home := t.TempDir()
	cwd = t.TempDir()
	env = e2eEnv(t, home, filepath.Join(home, "test.db"))
	runTLCOK(t, bin, cwd, env, "init")
	runTLCOK(t, bin, cwd, env, "track", "create", "Dep track")
	runTLCOK(t, bin, cwd, env, "task", "create", "root", "--id", "T-0001", "--track", "dep-track")
	runTLCOK(t, bin, cwd, env, "task", "create", "child", "--id", "T-0002", "--blocked-by", "T-0001", "--track", "dep-track")
	return bin, cwd, env
}

func wantUsage(t *testing.T, out string, code int, newFlag string) {
	t.Helper()
	if code != 2 {
		t.Errorf("exit = %d, want 2\n%s", code, out)
	}
	if !strings.Contains(out, newFlag) {
		t.Errorf("output does not name %q:\n%s", newFlag, out)
	}
}

func TestTaskGraph_FormatFlagsE2E(t *testing.T) {
	t.Parallel()
	bin, cwd, env := graphFixture(t)

	for _, args := range [][]string{{"--format", "json"}, {"-f", "json"}} {
		out := runTLCOK(t, bin, cwd, env, append([]string{"task", "graph"}, args...)...)
		var doc graphDoc
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatalf("%v: not one JSON document: %v\n%s", args, err, out)
		}
		if len(doc.Nodes) != 2 || len(doc.Edges) != 1 || doc.Edges[0] != (graphEdge{From: "T-0001", To: "T-0002"}) {
			t.Errorf("%v: doc = %+v", args, doc)
		}
	}

	out := runTLCOK(t, bin, cwd, env, "task", "graph", "--format", "yaml")
	var doc graphDoc
	if err := yaml.Unmarshal([]byte(out), &doc); err != nil || len(doc.Nodes) != 2 || len(doc.Edges) != 1 {
		t.Fatalf("not one YAML document: %v\n%s", err, out)
	}

	out = runTLCOK(t, bin, cwd, env, "task", "graph", "--style", "dot")
	if !strings.HasPrefix(out, "digraph tasks {") || !strings.Contains(out, `"T-0001" -> "T-0002";`) {
		t.Errorf("--style dot output:\n%s", out)
	}

	out = runTLCOK(t, bin, cwd, env, "task", "graph")
	if !strings.HasPrefix(out, "Task Dependency Graph") {
		t.Errorf("default output not ascii:\n%s", out)
	}

	out, code := runTLC(t, bin, cwd, env, "task", "graph", "--format", "dot")
	wantUsage(t, out, code, "--style dot")

	out, code = runTLC(t, bin, cwd, env, "task", "graph", "--style", "dot", "--format", "json")
	wantUsage(t, out, code, "--style")
}

func TestTrackGraph_FormatFlagsE2E(t *testing.T) {
	t.Parallel()
	bin, cwd, env := graphFixture(t)

	for _, args := range [][]string{{"--format", "json"}, {"-f", "json"}} {
		out := runTLCOK(t, bin, cwd, env, append([]string{"track", "graph", "dep-track"}, args...)...)
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v: not one JSON document: %v\n%s", args, err, out)
		}
		if _, ok := m["batches"]; !ok {
			t.Errorf("%v: no batches in %s", args, out)
		}
	}

	out := runTLCOK(t, bin, cwd, env, "track", "graph", "dep-track", "--format", "yaml")
	var m map[string]any
	if err := yaml.Unmarshal([]byte(out), &m); err != nil || m["batches"] == nil {
		t.Fatalf("not one YAML document: %v\n%s", err, out)
	}

	out = runTLCOK(t, bin, cwd, env, "track", "graph", "dep-track", "--style", "mermaid")
	if !strings.HasPrefix(out, "flowchart TB") {
		t.Errorf("--style mermaid output:\n%s", out)
	}

	out = runTLCOK(t, bin, cwd, env, "track", "graph", "dep-track")
	if !strings.Contains(out, "Execution Strategy") {
		t.Errorf("default output not ascii:\n%s", out)
	}

	out, code := runTLC(t, bin, cwd, env, "track", "graph", "dep-track", "--format", "mermaid")
	wantUsage(t, out, code, "--style mermaid")

	out, code = runTLC(t, bin, cwd, env, "track", "graph", "dep-track", "--style", "mermaid", "--format", "json")
	wantUsage(t, out, code, "--style")
}

func TestSchema_FormatFlagsE2E(t *testing.T) {
	t.Parallel()
	bin, cwd, env := graphFixture(t)

	for _, args := range [][]string{{"--format", "json"}, {"-f", "json"}} {
		out := runTLCOK(t, bin, cwd, env, append([]string{"schema", "--dialect", "openai"}, args...)...)
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v: not one JSON document: %v\n%s", args, err, out)
		}
		if m["type"] != "function" {
			t.Errorf("%v: openai dialect not selected: %v", args, m["type"])
		}
	}

	out := runTLCOK(t, bin, cwd, env, "schema", "--dialect", "anthropic", "--format", "yaml")
	var m map[string]any
	if err := yaml.Unmarshal([]byte(out), &m); err != nil || m["input_schema"] == nil {
		t.Fatalf("not one YAML document in anthropic dialect: %v\n%s", err, out)
	}

	out, code := runTLC(t, bin, cwd, env, "schema", "--format", "openai")
	wantUsage(t, out, code, "--dialect openai")

	out, code = runTLC(t, bin, cwd, env, "schema", "--dialect", "bogus")
	wantUsage(t, out, code, "--dialect")
}

// repoCLIDir returns this package's source dir; tests chdir into temp
// project dirs, so relative testdata paths do not resolve.
func repoCLIDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Dir(file)
}
