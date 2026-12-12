package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/tlc/internal/core"
)

// exportRegistryProject seeds one track per status in a project with a
// config dir, exports it, and leaves a fresh project (config dir resolved,
// no tracks) ready to import into. Returns the export file and the tracks
// in creation order.
func exportRegistryProject(t *testing.T, format string) (string, []*core.Track) {
	t.Helper()
	resetDocTestProject(t)
	tracks, _ := seedExportProject(t)
	file := filepath.Join(t.TempDir(), "export."+format)
	if out, err := runProjectCmd(t, "export", file, "--format", format); err != nil {
		t.Fatalf("export: %v\n%s", err, out)
	}
	resetDocTestProject(t)
	s, err := getStorageRaw() // resolves the new project's config dir
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	return file, tracks
}

func registryPath(t *testing.T) string {
	t.Helper()
	cfgDir := resolveConfigDir()
	if cfgDir == "" {
		t.Fatal("no config dir resolved")
	}
	return filepath.Join(cfgDir, tracksDir(), "tracks.md")
}

func wantRegistry(tracks []*core.Track) string {
	var b strings.Builder
	b.WriteString("# Tracks Registry\n\n| ID | Title | Type | Status |\n|----|-------|------|--------|\n")
	for _, tr := range tracks {
		fmt.Fprintf(&b, "| [%s](%s/) | %s | %s | %s |\n", tr.Slug, tr.Slug, tr.Title, tr.Type, tr.Status)
	}
	return b.String()
}

func TestProjectImportRestoresTracksRegistry(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			withTestLock(func() {
				file, tracks := exportRegistryProject(t, format)
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}
				got, err := os.ReadFile(registryPath(t))
				if err != nil {
					t.Fatalf("tracks.md not restored: %v", err)
				}
				if string(got) != wantRegistry(tracks) {
					t.Errorf("tracks.md =\n%s\nwant\n%s", got, wantRegistry(tracks))
				}

				// Re-import adds nothing.
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("re-import: %v\n%s", err, out)
				}
				again, _ := os.ReadFile(registryPath(t))
				if string(again) != string(got) {
					t.Errorf("re-import changed tracks.md:\n%s", again)
				}
				if out, err := runProjectCmd(t, "import", file, "--force"); err != nil {
					t.Fatalf("forced re-import: %v\n%s", err, out)
				}
				forced, _ := os.ReadFile(registryPath(t))
				if string(forced) != string(got) {
					t.Errorf("--force re-import changed tracks.md:\n%s", forced)
				}
			})
		})
	}
}

func TestProjectImportKeepsExistingTracksRegistry(t *testing.T) {
	withTestLock(func() {
		file, tracks := exportRegistryProject(t, "yaml")
		reg := registryPath(t)
		if err := os.MkdirAll(filepath.Dir(reg), 0o755); err != nil {
			t.Fatal(err)
		}
		// Hand-edited: custom preamble, reordered and reworded row, a
		// stray line, and no trailing newline.
		existing := "# My tracks\n\nnotes by hand\n" +
			"| [" + tracks[2].Slug + "](" + tracks[2].Slug + "/) | reworded | feature | done |\n" +
			"| ID | Title |\n" +
			"stray line"
		if err := os.WriteFile(reg, []byte(existing), 0o644); err != nil {
			t.Fatal(err)
		}
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		got, _ := os.ReadFile(reg)
		if !strings.HasPrefix(string(got), existing) {
			t.Fatalf("existing bytes changed:\n%s", got)
		}
		tail := string(got)[len(existing):]
		var wantRows string
		for i, tr := range tracks {
			if i == 2 {
				continue
			}
			wantRows += tracksRegistryRow(tr)
		}
		if tail != "\n"+wantRows {
			t.Errorf("appended = %q, want %q", tail, "\n"+wantRows)
		}
		if out, err := runProjectCmd(t, "import", file, "--force"); err != nil {
			t.Fatalf("forced re-import: %v\n%s", err, out)
		}
		again, _ := os.ReadFile(reg)
		if string(again) != string(got) {
			t.Errorf("re-import changed tracks.md:\n%s", again)
		}
	})
}

func TestProjectImportDryRunSkipsTracksRegistry(t *testing.T) {
	withTestLock(func() {
		file, _ := exportRegistryProject(t, "yaml")
		if out, err := runProjectCmd(t, "import", file, "--dry-run"); err != nil {
			t.Fatalf("dry-run import: %v\n%s", err, out)
		}
		if _, err := os.Lstat(registryPath(t)); !os.IsNotExist(err) {
			t.Errorf("dry run wrote tracks.md (err=%v)", err)
		}
	})
}

func TestProjectImportTracksRegistrySymlinkEscape(t *testing.T) {
	withTestLock(func() {
		file, _ := exportRegistryProject(t, "yaml")
		reg := registryPath(t)
		if err := os.MkdirAll(filepath.Dir(reg), 0o755); err != nil {
			t.Fatal(err)
		}
		victim := filepath.Join(t.TempDir(), "victim.md")
		const orig = "outside file\n"
		if err := os.WriteFile(victim, []byte(orig), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, reg); err != nil {
			t.Fatal(err)
		}
		out, err := runProjectCmd(t, "import", file)
		if err != nil {
			t.Fatalf("import must carry on: %v\n%s", err, out)
		}
		if b, _ := os.ReadFile(victim); string(b) != orig {
			t.Errorf("outside file modified through symlink: %q", b)
		}
		if n := strings.Count(out, "warning:"); n != 1 || !strings.Contains(out, "tracks.md") {
			t.Errorf("want exactly one tracks.md warning; got %d in %q", n, out)
		}
		if !strings.Contains(out, "Imported:") {
			t.Errorf("import summary missing: %q", out)
		}
	})
}

func TestProjectImportNoConfigDirSkipsTracksRegistry(t *testing.T) {
	withTestLock(func() {
		file, _ := exportRegistryProject(t, "yaml")
		resetTestDB(t) // no loaded config file: no config dir
		if resolveConfigDir() != "" {
			t.Skip("config dir resolves without a config file")
		}
		out, err := runProjectCmd(t, "import", file)
		if err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		if strings.Contains(out, "tracks.md") {
			t.Errorf("no tracks.md mention expected without a config dir; got %q", out)
		}
	})
}
