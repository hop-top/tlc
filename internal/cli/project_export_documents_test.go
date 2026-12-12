package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"

	"hop.top/tlc/internal/core"
)

// resetDocTestProject is resetTestDB plus a loaded config file, so the
// project's config dir (where track directories live) resolves the way it
// does in a real run.
func resetDocTestProject(t *testing.T) {
	t.Helper()
	resetTestDB(t)
	viper.SetConfigFile(cfgFile)
}

// seedDocTrack creates a track and fills its on-disk directory with the
// given files (relative path -> content), links plan.md in meta.plans, and
// returns the track.
func seedDocTrack(t *testing.T, files map[string]string) *core.Track {
	t.Helper()
	return seedDocTrackSlug(t, "doc-track", files)
}

// seedDocTrackSlug is seedDocTrack with a chosen slug.
func seedDocTrackSlug(t *testing.T, slug string, files map[string]string) *core.Track {
	t.Helper()
	ctx := context.Background()
	s, err := getStorageRaw()
	if err != nil {
		t.Fatalf("getStorageRaw: %v", err)
	}
	defer func() { _ = s.Close() }()

	cfgDir := resolveConfigDir()
	if cfgDir == "" {
		t.Fatal("no config dir resolved in test project")
	}
	tr := &core.Track{
		ID: core.NewTrackID(), Slug: slug, Title: "Docs", Type: core.TrackTypeFeature,
		Status:    core.TrackStatusActive,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}
	dir := trackDocsDir(cfgDir, tr)
	tr.Meta = map[string]any{core.MetaTrackPlans: []any{filepath.Join(dir, "plan.md")}}
	if err := s.CreateTrack(ctx, tr); err != nil {
		t.Fatalf("CreateTrack: %v", err)
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return tr
}

func TestProjectExportImportTrackDocuments(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			withTestLock(func() {
				resetDocTestProject(t)
				files := map[string]string{
					"plan.md":       "# Plan\n\n- [ ] one\n",
					"metadata.json": "{\"k\": 1}\n",
					"notes/deep.md": "deep note\n",
					"notes/ünï.txt": "unicode name\n",
				}
				tr := seedDocTrack(t, files)

				file := filepath.Join(t.TempDir(), "export."+format)
				out, err := runProjectCmd(t, "export", file, "--format", format)
				if err != nil {
					t.Fatalf("export: %v\n%s", err, out)
				}

				resetDocTestProject(t)
				// Touch storage so the new project's config dir resolves.
				s, err := getStorageRaw()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}

				got, err := s.GetTrack(context.Background(), tr.ID)
				if err != nil || got == nil {
					t.Fatalf("track missing: %v", err)
				}
				dir := trackDocsDir(resolveConfigDir(), got)
				for rel, want := range files {
					b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
					if err != nil {
						t.Errorf("document %s not restored: %v", rel, err)
						continue
					}
					if string(b) != want {
						t.Errorf("document %s content = %q, want %q", rel, b, want)
					}
				}
				plans, _ := got.Meta[core.MetaTrackPlans].([]any)
				if len(plans) != 1 {
					t.Fatalf("meta.plans = %v", got.Meta[core.MetaTrackPlans])
				}
				planPath, _ := plans[0].(string)
				if planPath != filepath.Join(dir, "plan.md") {
					t.Errorf("plan path = %q, want %q", planPath, filepath.Join(dir, "plan.md"))
				}
				if _, err := os.Stat(planPath); err != nil {
					t.Errorf("plan path not valid in target: %v", err)
				}
			})
		})
	}
}

func TestProjectExportSkipsUnreadableDocuments(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		big := strings.Repeat("x", (1<<20)+1)
		seedDocTrack(t, map[string]string{
			"plan.md":      "ok\n",
			"binary.bin":   "\xff\xfe\x00bad",
			"sub/huge.txt": big,
		})
		file := filepath.Join(t.TempDir(), "e.yaml")
		out, err := runProjectCmd(t, "export", file)
		if err != nil {
			t.Fatalf("export must exit 0, got %v\n%s", err, out)
		}
		for _, name := range []string{"binary.bin", "huge.txt"} {
			if !strings.Contains(out, "skipping") || !strings.Contains(out, name) {
				t.Errorf("expected a warning naming %s; got %q", name, out)
			}
		}
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var exp core.ProjectExport
		if err := yaml.Unmarshal(data, &exp); err != nil {
			t.Fatal(err)
		}
		if len(exp.Tracks) != 1 || len(exp.Tracks[0].Documents) != 1 ||
			exp.Tracks[0].Documents[0].Path != "plan.md" {
			t.Errorf("only plan.md should be exported; got %+v", exp.Tracks)
		}
	})
}

func TestProjectImportRejectsEscapingDocumentPaths(t *testing.T) {
	for _, bad := range []string{"../evil.md", "a/../../evil.md", "/etc/evil.md", `..\evil.md`} {
		t.Run(bad, func(t *testing.T) {
			withTestLock(func() {
				resetDocTestProject(t)
				s, err := getStorageRaw()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				id := core.NewTrackID()
				exp := core.ProjectExport{
					Version: "1",
					Tracks: []*core.ExportedTrack{{
						Track: core.Track{
							ID: id, Slug: "esc-track", Title: "E", Type: core.TrackTypeFeature,
							Status:    core.TrackStatusActive,
							CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
						},
						Documents: []core.TrackDocument{
							{Path: "plan.md", Content: "fine"},
							{Path: bad, Content: "evil"},
						},
					}},
				}
				data, err := yaml.Marshal(exp)
				if err != nil {
					t.Fatal(err)
				}
				file := filepath.Join(t.TempDir(), "bad.yaml")
				if err := os.WriteFile(file, data, 0o600); err != nil {
					t.Fatal(err)
				}
				out, err := runProjectCmd(t, "import", file)
				if err == nil {
					t.Fatalf("import should fail for %q; out=%s", bad, out)
				}
				if got, _ := s.GetTrack(context.Background(), id); got != nil {
					t.Errorf("nothing may be imported when a path escapes; track exists")
				}
				cfg := resolveConfigDir()
				if cfg != "" {
					if _, err := os.Stat(filepath.Join(cfg, tracksDir(), "esc-track", "plan.md")); err == nil {
						t.Errorf("valid sibling document written despite rejection")
					}
					if _, err := os.Stat(filepath.Join(cfg, tracksDir(), "evil.md")); err == nil {
						t.Errorf("escaping file written")
					}
				}
			})
		})
	}
}

func TestProjectImportDocumentConflictSkipsUnlessForce(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		tr := seedDocTrack(t, map[string]string{"plan.md": "source plan\n"})
		file := filepath.Join(t.TempDir(), "e.yaml")
		if out, err := runProjectCmd(t, "export", file); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}

		resetDocTestProject(t)
		s, err := getStorageRaw()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		dir := trackDocsDir(resolveConfigDir(), tr)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		local := filepath.Join(dir, "plan.md")
		if err := os.WriteFile(local, []byte("local edits\n"), 0o644); err != nil {
			t.Fatal(err)
		}

		out, err := runProjectCmd(t, "import", file)
		if err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		if b, _ := os.ReadFile(local); string(b) != "local edits\n" {
			t.Errorf("differing file overwritten without --force: %q", b)
		}
		if !strings.Contains(out, "plan.md") || !strings.Contains(out, "different content") {
			t.Errorf("skip must be reported; got %q", out)
		}

		if out, err := runProjectCmd(t, "import", file, "--force"); err != nil {
			t.Fatalf("import --force: %v\n%s", err, out)
		}
		if b, _ := os.ReadFile(local); string(b) != "source plan\n" {
			t.Errorf("--force should overwrite; got %q", b)
		}
	})
}
