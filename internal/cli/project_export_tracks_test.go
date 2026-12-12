package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"hop.top/tlc/internal/core"
)

// runProjectCmd executes `tlc project <args...>` against the current test
// DB and returns stdout+stderr.
func runProjectCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newTestCmd()
	cmd.AddCommand(ProjectCmd)
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	// Cobra keeps parsed flag values on the shared command objects between
	// executions, so a prior --dry-run would leak into later runs; pin it.
	dry := "--dry-run=false"
	for _, a := range args {
		if a == "--dry-run" {
			dry = ""
		}
	}
	full := append([]string{"project"}, args...)
	if dry != "" {
		full = append(full, dry)
	}
	if len(args) > 0 && args[0] == "import" {
		forced := false
		for _, a := range args {
			forced = forced || a == "--force"
		}
		if !forced {
			full = append(full, "--force=false")
		}
	}
	cmd.SetArgs(full)
	err := cmd.Execute()
	return buf.String(), err
}

// seedExportProject fills the current test DB with one track per status
// and tasks linked to them, and returns the tracks and tasks created.
func seedExportProject(t *testing.T) ([]*core.Track, []*core.Task) {
	t.Helper()
	ctx := context.Background()
	s, err := getStorageRaw()
	if err != nil {
		t.Fatalf("getStorageRaw: %v", err)
	}
	defer func() { _ = s.Close() }()

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	statuses := []core.TrackStatus{
		core.TrackStatusPending, core.TrackStatusActive, core.TrackStatusCompleted,
		core.TrackStatusAbandoned, core.TrackStatusArchived,
	}
	tracks := make([]*core.Track, 0, len(statuses))
	tasks := make([]*core.Task, 0, len(statuses)+1)
	assignee := "kai"
	for i, st := range statuses {
		tr := &core.Track{
			ID:         core.NewTrackID(),
			Slug:       "track-" + string(st),
			Title:      "Track " + string(st),
			Type:       core.TrackTypeFeature,
			Status:     st,
			AssignedTo: &assignee,
			CreatedAt:  base.Add(time.Duration(i) * time.Hour),
			UpdatedAt:  base.Add(time.Duration(i)*time.Hour + time.Minute),
			Meta:       map[string]any{"note": "m-" + string(st)},
			PlanMapping: map[int]string{
				1: "task-" + string(st),
			},
		}
		if err := s.CreateTrack(ctx, tr); err != nil {
			t.Fatalf("CreateTrack %s: %v", st, err)
		}
		tracks = append(tracks, tr)

		tid := tr.ID
		task := &core.Task{
			ID:        core.NewTaskID(),
			Title:     "Task in " + string(st),
			Status:    core.StatusTodo,
			TrackID:   &tid,
			CreatedAt: base,
			UpdatedAt: base,
			Meta:      map[string]interface{}{},
		}
		if err := s.CreateTask(ctx, task); err != nil {
			t.Fatalf("CreateTask: %v", err)
		}
		tasks = append(tasks, task)
	}
	// One task outside every track.
	loose := &core.Task{
		ID: core.NewTaskID(), Title: "Loose", Status: core.StatusTodo,
		CreatedAt: base, UpdatedAt: base, Meta: map[string]interface{}{},
	}
	if err := s.CreateTask(ctx, loose); err != nil {
		t.Fatalf("CreateTask loose: %v", err)
	}
	tasks = append(tasks, loose)
	return tracks, tasks
}

func TestProjectExportImportRoundTripTracks(t *testing.T) {
	for _, format := range []string{"yaml", "json"} {
		t.Run(format, func(t *testing.T) {
			withTestLock(func() {
				resetTestDB(t)
				tracks, tasks := seedExportProject(t)

				file := filepath.Join(t.TempDir(), "export."+format)
				out, err := runProjectCmd(t, "export", file, "--format", format)
				if err != nil {
					t.Fatalf("export: %v\n%s", err, out)
				}
				if !contains(out, "5 tracks") {
					t.Errorf("summary should report tracks; got %q", out)
				}

				// Fresh DB.
				resetTestDB(t)
				if out, err := runProjectCmd(t, "import", file); err != nil {
					t.Fatalf("import: %v\n%s", err, out)
				}

				ctx := context.Background()
				s, err := getStorageRaw()
				if err != nil {
					t.Fatalf("getStorageRaw: %v", err)
				}
				defer func() { _ = s.Close() }()

				for _, want := range tracks {
					got, err := s.GetTrack(ctx, want.ID)
					if err != nil || got == nil {
						t.Fatalf("track %s (%s) missing after import: %v", want.ID, want.Status, err)
					}
					if got.Slug != want.Slug || got.Seq != want.Seq || got.Title != want.Title ||
						got.Type != want.Type || got.Status != want.Status {
						t.Errorf("track %s fields: got %+v want %+v", want.ID, got, want)
					}
					if got.AssignedTo == nil || *got.AssignedTo != "kai" {
						t.Errorf("track %s assignee lost: %v", want.ID, got.AssignedTo)
					}
					if got.Meta["note"] != want.Meta["note"] {
						t.Errorf("track %s meta: got %v want %v", want.ID, got.Meta, want.Meta)
					}
					if got.PlanMapping[1] != want.PlanMapping[1] {
						t.Errorf("track %s plan mapping: got %v want %v", want.ID, got.PlanMapping, want.PlanMapping)
					}
					if !got.CreatedAt.Equal(want.CreatedAt) || !got.UpdatedAt.Equal(want.UpdatedAt) {
						t.Errorf("track %s timestamps: got %v/%v want %v/%v",
							want.ID, got.CreatedAt, got.UpdatedAt, want.CreatedAt, want.UpdatedAt)
					}
				}
				for _, want := range tasks {
					got, err := s.GetTask(ctx, want.ID)
					if err != nil || got == nil {
						t.Fatalf("task %s missing: %v", want.ID, err)
					}
					if want.TrackID == nil {
						continue
					}
					if got.TrackID == nil || *got.TrackID != *want.TrackID {
						t.Fatalf("task %s track_id: got %v want %v", want.ID, got.TrackID, *want.TrackID)
					}
					tr, err := s.GetTrack(ctx, *got.TrackID)
					if err != nil || tr == nil {
						t.Errorf("task %s track_id %s does not resolve", want.ID, *got.TrackID)
					}
				}

				// Counters continue after the highest imported sequence.
				next := &core.Task{
					ID: core.NewTaskID(), Title: "next", Status: core.StatusTodo,
					Meta: map[string]interface{}{},
				}
				if err := s.CreateTask(ctx, next); err != nil {
					t.Fatalf("CreateTask next: %v", err)
				}
				var maxTask int64
				for _, tk := range tasks {
					maxTask = max(maxTask, tk.Seq)
				}
				if next.Seq != maxTask+1 {
					t.Errorf("next task seq = %d, want %d", next.Seq, maxTask+1)
				}
				nt := &core.Track{
					ID: core.NewTrackID(), Slug: "after-import", Title: "After", Type: core.TrackTypeFeature,
					Status: core.TrackStatusActive, CreatedAt: time.Now(), UpdatedAt: time.Now(),
				}
				if err := s.CreateTrack(ctx, nt); err != nil {
					t.Fatalf("CreateTrack next: %v", err)
				}
				var maxTrack int64
				for _, tr := range tracks {
					maxTrack = max(maxTrack, tr.Seq)
				}
				if nt.Seq != maxTrack+1 {
					t.Errorf("next track seq = %d, want %d", nt.Seq, maxTrack+1)
				}
			})
		})
	}
}

// Counters exported above the highest live sequence (deleted tail) must
// survive, and an import must never lower a counter already higher.
func TestProjectImportCountersNeverLowered(t *testing.T) {
	withTestLock(func() {
		resetTestDB(t)
		file := filepath.Join(t.TempDir(), "in.yaml")
		doc := "version: \"1\"\nproject_id: \"\"\ntasks: []\nsequences:\n  next_task: 50\n  next_track: 7\n"
		if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		s, err := getStorageRaw()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		if err := s.RaiseSequences(ctx, "", 100, 0); err != nil {
			t.Fatal(err)
		}
		if out, err := runProjectCmd(t, "import", file); err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		nt, nk, err := s.SequenceCounters(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if nt != 100 {
			t.Errorf("task counter lowered to %d, want 100", nt)
		}
		if nk != 7 {
			t.Errorf("track counter = %d, want 7", nk)
		}
	})
}

// A file written before tracks and sequences existed still imports.
func TestProjectImportOldFormat(t *testing.T) {
	withTestLock(func() {
		resetTestDB(t)
		file := filepath.Join(t.TempDir(), "old.yaml")
		old := core.ProjectExport{
			Version: "1",
			Tasks: []*core.Task{{
				ID: core.NewTaskID(), Seq: 3, Title: "old task", Status: core.StatusTodo,
				CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
				Meta: map[string]interface{}{},
			}},
		}
		data, err := yaml.Marshal(old)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("tracks")) || bytes.Contains(data, []byte("sequences")) {
			t.Fatalf("old-format fixture must not carry new keys:\n%s", data)
		}
		if err := os.WriteFile(file, data, 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := runProjectCmd(t, "import", file)
		if err != nil {
			t.Fatalf("import: %v\n%s", err, out)
		}
		if !contains(out, "1 created") {
			t.Errorf("unexpected summary: %q", out)
		}
	})
}

func TestProjectDryRunWritesNothing(t *testing.T) {
	withTestLock(func() {
		resetTestDB(t)
		seedExportProject(t)
		file := filepath.Join(t.TempDir(), "dry.yaml")
		if out, err := runProjectCmd(t, "export", file, "--dry-run"); err != nil {
			t.Fatalf("export --dry-run: %v\n%s", err, out)
		}
		if _, err := os.Stat(file); err == nil {
			t.Errorf("export --dry-run wrote %s", file)
		}

		real := filepath.Join(t.TempDir(), "real.yaml")
		if out, err := runProjectCmd(t, "export", real); err != nil {
			t.Fatalf("export: %v\n%s", err, out)
		}
		resetTestDB(t)
		if out, err := runProjectCmd(t, "import", real, "--dry-run"); err != nil {
			t.Fatalf("import --dry-run: %v\n%s", err, out)
		}
		s, err := getStorageRaw()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.Close() }()
		tracks, err := s.ListTracks(context.Background(), core.TrackQuery{AllProjects: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(tracks) != 0 {
			t.Errorf("import --dry-run created %d tracks", len(tracks))
		}
	})
}
