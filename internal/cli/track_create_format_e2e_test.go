package cli

// `track create` printed prose under --format json|yaml: the created
// line, the scaffold listing and the next-step hints were all written
// with fmt.Fprintf and the format flag was never consulted.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrackCreateStructuredFormats(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "yaml"} {
		t.Run(format+"/real", func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, customStatusConfig)
			out := runTLCStdout(t, bin, home, env,
				"track", "create", "probe track", "--type", "fix", "--format", format)
			doc := decodeCreateDoc(t, format, out)

			if doc["title"] != "probe track" || doc["slug"] != "probe-track" || doc["type"] != "fix" {
				t.Errorf("identity fields wrong:\n%s", out)
			}
			for _, k := range []string{"id", "display_id", "seq", "status", "project_id", "progress", "assigned_to"} {
				if _, ok := doc[k]; !ok {
					t.Errorf("record lacks %q:\n%s", k, out)
				}
			}
			if _, ok := doc["dry_run"]; ok {
				t.Errorf("a real create carries no dry_run marker:\n%s", out)
			}
			files, ok := doc["scaffolded"].([]any)
			if !ok || len(files) == 0 {
				t.Fatalf("scaffolded = %v, want the created files:\n%s", doc["scaffolded"], out)
			}
			for _, f := range files {
				p, _ := f.(string)
				if filepath.IsAbs(p) {
					t.Errorf("scaffolded path %q is absolute", p)
				}
				if _, err := os.Stat(filepath.Join(home, p)); err != nil {
					t.Errorf("scaffolded path %q does not exist: %v", p, err)
				}
			}
			if _, ok := doc["warnings"].([]any); !ok {
				t.Errorf("warnings must be a list:\n%s", out)
			}
			if strings.Contains(out, "Next steps") {
				t.Errorf("hints leaked into the document:\n%s", out)
			}
		})

		t.Run(format+"/dry-run", func(t *testing.T) {
			bin, home, env := statusVocabFixture(t, customStatusConfig)
			out := runTLCStdout(t, bin, home, env,
				"track", "create", "probe track", "--type", "fix", "--dry-run", "--format", format)
			plan := decodePlan(t, format, out)

			if plan.Command != "tlc track create" {
				t.Errorf("command = %q, want tlc track create\n%s", plan.Command, out)
			}
			if plan.GeneratedAt == "" {
				t.Errorf("plan lacks generated_at:\n%s", out)
			}
			if len(plan.Effects) < 2 || plan.Effects[0].Target != "track:probe-track" || plan.Effects[0].Kind != "create" {
				t.Fatalf("first effect must create the track row:\n%s", out)
			}
			var files []string
			for _, e := range plan.Effects[1:] {
				if !strings.HasPrefix(e.Target, "file:") {
					t.Errorf("effect %+v is not a file", e)
					continue
				}
				p := strings.TrimPrefix(e.Target, "file:")
				if filepath.IsAbs(p) {
					t.Errorf("file target %q is absolute", p)
				}
				files = append(files, p)
			}
			for _, want := range []string{"metadata.json", "plan.md", "tracks.md"} {
				found := false
				for _, f := range files {
					found = found || strings.HasSuffix(f, want)
				}
				if !found {
					t.Errorf("no scaffold effect for %s: %v", want, files)
				}
			}
			raw := decodeCreateDoc(t, format, out)
			for _, k := range []string{"dry_run", "slug", "title", "id", "seq", "display_id", "scaffolded"} {
				if _, ok := raw[k]; ok {
					t.Errorf("plan carries entity key %q:\n%s", k, out)
				}
			}

			// Nothing was scaffolded: none of the planned files exists.
			for _, f := range files {
				if _, err := os.Stat(filepath.Join(home, f)); err == nil {
					t.Errorf("dry run wrote %s", f)
				}
			}
			listed := runTLCStdout(t, bin, home, env, "track", "list", "--format", "json")
			if strings.Contains(listed, "probe-track") {
				t.Errorf("dry run wrote a row:\n%s", listed)
			}
		})
	}
}

func TestTrackCreateHumanOutputUnchanged(t *testing.T) {
	t.Parallel()
	bin, home, env := statusVocabFixture(t, customStatusConfig)
	got := runTLCStdout(t, bin, home, env, "track", "create", "plain track", "--type", "fix")
	for _, want := range []string{"Created track ", ": plain track\n", "  Type:   fix\n", "\nScaffolded:\n", "\nNext steps:\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("human output lost %q:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "Created track ") {
		t.Errorf("human output changed shape:\n%s", got)
	}
	dry := runTLCStdout(t, bin, home, env, "track", "create", "plain two", "--type", "fix", "--dry-run")
	if !strings.HasPrefix(dry, "Dry run — would create track ") {
		t.Errorf("human dry-run output changed:\n%s", dry)
	}
}
