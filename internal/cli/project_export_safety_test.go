package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"hop.top/tlc/internal/core"
)

func writeExportFile(t *testing.T, exp core.ProjectExport) string {
	t.Helper()
	data, err := yaml.Marshal(exp)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "in.yaml")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func docTrackRow(id, slug string) core.Track {
	now := time.Now().UTC()
	return core.Track{
		ID: id, Slug: slug, Title: "T", Type: core.TrackTypeFeature,
		Status: core.TrackStatusActive, CreatedAt: now, UpdatedAt: now,
	}
}

func TestProjectImportRejectsHostileTrackDirNames(t *testing.T) {
	outside := t.TempDir()
	cases := []struct{ name, slug, id string }{
		{"dotdot-prefix", "../x", core.NewTrackID()},
		{"slash", "a/b", core.NewTrackID()},
		{"dotdot", "..", core.NewTrackID()},
		{"dot", ".", core.NewTrackID()},
		{"absolute", filepath.Join(outside, "pwn"), core.NewTrackID()},
		{"backslash", `..\x`, core.NewTrackID()},
		{"nul", "a\x00b", core.NewTrackID()},
		{"empty-slug-hostile-id", "", "../../evil"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withTestLock(func() {
				resetDocTestProject(t)
				s, err := getStorageRaw()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				cfg := resolveConfigDir()

				now := time.Now().UTC()
				tid := c.id
				exp := core.ProjectExport{
					Version: "1",
					Tasks: []*core.Task{{
						ID: core.NewTaskID(), Seq: 1, Title: "t", Status: core.StatusTodo,
						TrackID: &tid, CreatedAt: now, UpdatedAt: now,
						Meta: map[string]interface{}{},
					}},
					Tracks: []*core.ExportedTrack{{
						Track:     docTrackRow(c.id, c.slug),
						Documents: []core.TrackDocument{{Path: "x", Content: "evil"}},
					}},
				}
				out, err := runProjectCmd(t, "import", writeExportFile(t, exp))
				if err == nil {
					t.Fatalf("import must fail; out=%s", out)
				}
				if !strings.Contains(err.Error(), "track") {
					t.Errorf("error should name the track: %v", err)
				}
				tracks, _ := s.ListTracks(context.Background(), core.TrackQuery{AllProjects: true})
				tasks, _ := s.ListTasks(context.Background(), core.Query{AllProjects: true, Limit: 10, IncludeArchived: true})
				if len(tracks) != 0 || len(tasks) != 0 {
					t.Errorf("nothing may be written: %d tracks, %d tasks", len(tracks), len(tasks))
				}
				root := filepath.Dir(cfg)
				_ = filepath.WalkDir(root, func(p string, d os.DirEntry, _ error) error {
					if d != nil && !d.IsDir() && d.Name() == "x" {
						t.Errorf("document written at %s", p)
					}
					return nil
				})
				if ents, _ := os.ReadDir(outside); len(ents) != 0 {
					t.Errorf("files created outside: %v", ents)
				}
			})
		})
	}
}

func TestProjectImportDoesNotWriteThroughSymlinks(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "plain"
		if force {
			name = "force"
		}
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				resetDocTestProject(t)
				tr := seedDocTrack(t, map[string]string{"plan.md": "src\n", "sub/a.md": "src a\n"})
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
				outside := t.TempDir()
				victim := filepath.Join(outside, "victim.md")
				if err := os.WriteFile(victim, []byte("orig\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(victim, filepath.Join(dir, "plan.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(dir, "sub")); err != nil {
					t.Fatal(err)
				}

				args := []string{"import", file}
				if force {
					args = append(args, "--force")
				}
				out, err := runProjectCmd(t, args...)
				if err != nil {
					t.Fatalf("import must continue: %v\n%s", err, out)
				}
				if b, _ := os.ReadFile(victim); string(b) != "orig\n" {
					t.Errorf("victim modified through symlink: %q", b)
				}
				if _, err := os.Stat(filepath.Join(outside, "a.md")); err == nil {
					t.Errorf("file written through symlinked directory")
				}
				if !strings.Contains(out, "skipping") || !strings.Contains(out, "documents: 0 written, 2 skipped") {
					t.Errorf("skips must be reported; got %q", out)
				}
			})
		})
	}
}

func TestProjectExportWarnsOnNonRegularEntries(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		tr := seedDocTrack(t, map[string]string{"plan.md": "p\n"})
		dir := trackDocsDir(resolveConfigDir(), tr)
		if err := os.Symlink(filepath.Join(dir, "plan.md"), filepath.Join(dir, "link.md")); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "e.yaml")
		out, err := runProjectCmd(t, "export", file)
		if err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		if !strings.Contains(out, "link.md") || !strings.Contains(out, "not a regular file") {
			t.Errorf("symlink must be warned about; got %q", out)
		}
		data, _ := os.ReadFile(file)
		if strings.Contains(string(data), "link.md") {
			t.Errorf("symlink exported")
		}
	})
}

func TestProjectExportSkipsUnsafeTrackDirName(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		cfg := resolveConfigDir()
		if err := os.MkdirAll(filepath.Join(cfg, "secret"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cfg, "secret", "plan.md"), []byte("top secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := getStorageRaw()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		tr := docTrackRow(core.NewTrackID(), "../secret")
		if err := s.CreateTrack(context.Background(), &tr); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(t.TempDir(), "e.yaml")
		out, err := runProjectCmd(t, "export", file)
		if err != nil {
			t.Fatalf("export must exit 0: %v\n%s", err, out)
		}
		if !strings.Contains(out, "not exporting documents") {
			t.Errorf("expected warning; got %q", out)
		}
		data, _ := os.ReadFile(file)
		if strings.Contains(string(data), "top secret") {
			t.Errorf("read outside the tracks directory")
		}
	})
}

func TestProjectDocumentsLegacySlugRoundTrips(t *testing.T) {
	withTestLock(func() {
		resetDocTestProject(t)
		slug := "Legacy_Track.v2-" + strings.Repeat("ABC", 12)
		tr := seedDocTrackSlug(t, slug, map[string]string{"plan.md": "legacy\n"})
		file := filepath.Join(t.TempDir(), "e.yaml")
		if out, err := runProjectCmd(t, "export", file); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		resetDocTestProject(t)
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		b, err := os.ReadFile(filepath.Join(trackDocsDir(resolveConfigDir(), tr), "plan.md"))
		if err != nil || string(b) != "legacy\n" {
			t.Errorf("legacy slug document not restored: %v %q", err, b)
		}
	})
}

func TestProjectImportExistingTrackDifferentSlug(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "plain"
		if force {
			name = "force"
		}
		t.Run(name, func(t *testing.T) {
			withTestLock(func() {
				resetDocTestProject(t)
				tr := seedDocTrackSlug(t, "src-slug", map[string]string{"plan.md": "from source\n"})
				file := filepath.Join(t.TempDir(), "e.yaml")
				if out, err := runProjectCmd(t, "export", file); err != nil {
					t.Fatalf("export: %v\n%s", err, out)
				}

				resetDocTestProject(t)
				ctx := context.Background()
				s, err := getStorageRaw()
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = s.Close() }()
				cfg := resolveConfigDir()
				existing := docTrackRow(tr.ID, "tgt-slug")
				tgtDir := trackDocsDir(cfg, &existing)
				oldPlan := filepath.Join(tgtDir, "old-plan.md")
				existing.Meta = map[string]any{core.MetaTrackPlans: []any{oldPlan}}
				if err := s.CreateTrack(ctx, &existing); err != nil {
					t.Fatal(err)
				}

				args := []string{"import", file}
				if force {
					args = append(args, "--force")
				}
				if out, err := runProjectCmd(t, args...); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}

				if b, err := os.ReadFile(filepath.Join(tgtDir, "plan.md")); err != nil || string(b) != "from source\n" {
					t.Errorf("document must land in the stored slug's directory: %v %q", err, b)
				}
				srcDir := trackDocsDir(cfg, &core.Track{Slug: "src-slug"})
				if _, err := os.Stat(srcDir); err == nil {
					t.Errorf("document directory created for a slug the row does not have: %s", srcDir)
				}
				got, err := s.GetTrack(ctx, tr.ID)
				if err != nil || got == nil {
					t.Fatalf("track: %v", err)
				}
				if got.Slug != "tgt-slug" {
					t.Errorf("slug = %q, want tgt-slug", got.Slug)
				}
				plans, _ := got.Meta[core.MetaTrackPlans].([]any)
				if len(plans) != 1 {
					t.Fatalf("plans = %v", got.Meta[core.MetaTrackPlans])
				}
				want := oldPlan
				if force {
					want = filepath.Join(tgtDir, "plan.md")
				}
				// macOS temp dirs are reached through a symlink (/var vs
				// /private/var); compare resolved parents.
				gotDir, _ := filepath.EvalSymlinks(filepath.Dir(plans[0].(string)))
				wantDir, _ := filepath.EvalSymlinks(filepath.Dir(want))
				if gotDir != wantDir || filepath.Base(plans[0].(string)) != filepath.Base(want) {
					t.Errorf("meta.plans[0] = %v, want %v", plans[0], want)
				}
			})
		})
	}
}
