package cli

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

// seedCrossDB builds one move with every kind of edge: an outbound
// blocker, and inbound holders in the source, target and a third project.
// A move of task_m to project b runs target, three holders, source.
func (f *moveFixture) seedCrossDB(t *testing.T) {
	t.Helper()
	f.add(t, f.local, moveProjA, "task_x")
	f.add(t, f.b, moveProjB, "task_y")
	f.add(t, f.local, moveProjA, "task_m", "task_x", moveProjB+"/task_y")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")
	f.add(t, f.b, moveProjB, "task_b1", moveProjA+"/task_m")
	f.add(t, f.c, moveProjC, "task_c1", moveProjA+"/task_m")
}

// seedSameDB puts project b in the local database too.
func (f *moveFixture) seedSameDB(t *testing.T) {
	t.Helper()
	if err := f.local.RegisterProject(f.ctx, moveProjB, f.local.Path(), "", "b"); err != nil {
		t.Fatal(err)
	}
	f.add(t, f.local, moveProjB, "task_y")
	f.add(t, f.local, moveProjA, "task_m", moveProjB+"/task_y")
	f.add(t, f.local, moveProjA, "task_a1", "task_m")
	f.add(t, f.local, moveProjB, "task_b1", moveProjA+"/task_m")
	f.add(t, f.c, moveProjC, "task_c1", moveProjA+"/task_m")
}

// snapshot renders every task and its log trail in every database, minus
// timestamps and sequence counters.
func (f *moveFixture) snapshot(t *testing.T) string {
	t.Helper()
	var lines []string
	seen := map[string]bool{}
	for name, s := range map[string]*storage.SQLiteStorage{"local": f.local, "b": f.b, "c": f.c} {
		if seen[s.Path()] {
			continue
		}
		seen[s.Path()] = true
		tasks, err := s.ListTasks(f.ctx, core.Query{AllProjects: true, IncludeArchived: true, Limit: 1000})
		if err != nil {
			t.Fatalf("list %s: %v", name, err)
		}
		for _, tk := range tasks {
			track := ""
			if tk.TrackID != nil {
				track = *tk.TrackID
			}
			lines = append(lines, fmt.Sprintf("%s|%s|%s|%d|%s|%v|%s|%s|%v",
				name, tk.ID, taskProject(tk), tk.Seq, track, tk.BlockedBy(), tk.Title, tk.Status, tk.Tags))
			logs, err := s.TaskLogsRaw(f.ctx, taskProject(tk), tk.ID)
			if err != nil {
				t.Fatalf("logs: %v", err)
			}
			for _, l := range logs {
				lines = append(lines, fmt.Sprintf("%s|%s|log|%s|%s|%s", name, tk.ID, l.By, l.Action, l.Note))
			}
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}

func (f *moveFixture) journals(t *testing.T) []string {
	t.Helper()
	ents, _ := os.ReadDir(f.journalDir)
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), journalKeyPrefix) {
			out = append(out, e.Name())
		}
	}
	return out
}

var errInjected = errors.New("injected failure")

// failApply fails the apply phase at step idx the first n times it is
// reached (n < 0: always).
func failApply(idx, n int) {
	hits := 0
	moveStepHook = func(phase string, i int, kind string) error {
		if phase == "apply" && i == idx && (n < 0 || hits < n) {
			hits++
			return errInjected
		}
		return nil
	}
}

type moveScenario struct {
	name  string
	seed  func(*moveFixture, *testing.T)
	steps int
	// cells are the step boundaries a fault is injected at. Holder steps
	// run one code path, so only the first and last holder are sampled.
	cells []int
}

var moveScenarios = []moveScenario{
	{"cross-db", (*moveFixture).seedCrossDB, 5, []int{0, 1, 3, 4}},
	{"same-db", (*moveFixture).seedSameDB, 4, []int{0, 1, 3}},
}

// moveDirect plans and executes the move of task_m to project b without
// going through the command: fault-injection cells need the journal logic,
// not cobra, config loading or the projection rewrite.
func (f *moveFixture) moveDirect(t *testing.T) error {
	t.Helper()
	dst, err := f.local.LookupProject(f.ctx, moveProjB)
	if err != nil || dst == nil {
		t.Fatalf("lookup: %v", err)
	}
	pool := newDBPool(f.local)
	defer pool.close()
	plan, err := planTaskMove(f.ctx, f.local, pool, f.local.Path(), "task_m", dst)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	_, err = plan.execute(f.ctx, pool)
	return err
}

var (
	cleanSnapMu sync.Mutex
	cleanSnaps  = map[string]string{}
)

// cleanSnapshot is the state after moving task_m cleanly in scenario sc,
// computed once per scenario.
func cleanSnapshot(t *testing.T, sc moveScenario) string {
	t.Helper()
	cleanSnapMu.Lock()
	defer cleanSnapMu.Unlock()
	if s, ok := cleanSnaps[sc.name]; ok {
		return s
	}
	c := newMoveFixture(t)
	sc.seed(c, t)
	if err := c.moveDirect(t); err != nil {
		t.Fatalf("%s clean move: %v", sc.name, err)
	}
	cleanSnaps[sc.name] = c.snapshot(t)
	return cleanSnaps[sc.name]
}

// A step that fails and then succeeds on retry must leave exactly the
// state of a clean move.
func TestTaskMove_Journal_ResumeMatchesCleanMove(t *testing.T) {
	for _, sc := range moveScenarios {
		want := cleanSnapshot(t, sc)
		for _, idx := range sc.cells {
			t.Run(fmt.Sprintf("%s/step%d", sc.name, idx), func(t *testing.T) {
				f := newMoveFixture(t)
				sc.seed(f, t)
				failApply(idx, moveMaxAttempts-1)
				if err := f.moveDirect(t); err != nil {
					t.Fatalf("move should resume past the failure: %v", err)
				}
				if got := f.snapshot(t); got != want {
					t.Fatalf("state after resume differs from a clean move\n--- got\n%s\n--- want\n%s", got, want)
				}
				if j := f.journals(t); len(j) != 0 {
					t.Fatalf("journal left behind: %v", j)
				}
			})
		}
	}
}

// A step that never succeeds must revert every completed step and leave
// the databases exactly as they were. Each revert restores the pre-move
// state, so the cells of a scenario share one fixture.
func TestTaskMove_Journal_ResumeFailureRevertsEverything(t *testing.T) {
	for _, sc := range moveScenarios {
		f := newMoveFixture(t)
		sc.seed(f, t)
		before := f.snapshot(t)
		for _, idx := range sc.cells {
			failApply(idx, -1)
			err := f.moveDirect(t)
			if err == nil || !errors.Is(err, errMoveReverted) {
				t.Fatalf("%s/step%d: want a reverted-move error, got %v", sc.name, idx, err)
			}
			if got := f.snapshot(t); got != before {
				t.Fatalf("%s/step%d: state differs from pre-move\n--- got\n%s\n--- want\n%s", sc.name, idx, got, before)
			}
			if j := f.journals(t); len(j) != 0 {
				t.Fatalf("%s/step%d: journal left behind after revert: %v", sc.name, idx, j)
			}
		}
	}
}

// A revert that itself fails keeps the journal; the next run finishes the
// revert.
func TestTaskMove_Journal_FailedRevertKeepsJournalAndRecovers(t *testing.T) {
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	before := f.snapshot(t)

	failApply(3, -1) // last holder
	moveStepHook2 := moveStepHook
	moveStepHook = func(phase string, i int, kind string) error {
		if phase == "revert" && i == 1 {
			return errInjected
		}
		return moveStepHook2(phase, i, kind)
	}
	_, err := runMoveCmd(t, "task_m", "--to", moveProjB)
	if err == nil || !strings.Contains(err.Error(), "journal kept") {
		t.Fatalf("want a journal-kept error, got %v", err)
	}
	if len(f.journals(t)) != 1 {
		t.Fatalf("journals = %v, want 1", f.journals(t))
	}

	moveStepHook = nil
	var msgs []string
	pool := newDBPool(f.local)
	defer pool.close()
	if err := recoverMoves(f.ctx, pool, func(m string) { msgs = append(msgs, m) }); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if got := f.snapshot(t); got != before {
		t.Fatalf("state after recovery differs from pre-move\n--- got\n%s\n--- want\n%s", got, before)
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0], "reverted") {
		t.Fatalf("report = %v", msgs)
	}
	if len(f.journals(t)) != 0 {
		t.Fatal("journal not removed")
	}
}

// A process that died mid-move leaves a journal; the next `task move`
// resumes it before doing its own work.
func TestTaskMove_Journal_LeftoverResumedByNextMove(t *testing.T) {
	clean := newMoveFixture(t)
	clean.seedCrossDB(t)
	clean.add(t, clean.local, moveProjA, "task_z")
	for _, id := range []string{"task_m", "task_z"} {
		if out, err := runMoveCmd(t, id, "--to", moveProjB); err != nil {
			t.Fatalf("clean move of %s: %v\n%s", id, err, out)
		}
	}
	want := clean.snapshot(t)

	for _, died := range []int{1, 3} { // steps completed before the crash
		t.Run(fmt.Sprintf("died_after_%d", died), func(t *testing.T) {
			f := newMoveFixture(t)
			f.seedCrossDB(t)
			f.add(t, f.local, moveProjA, "task_z")
			f.leaveJournal(t, "task_m", died)
			if len(f.journals(t)) != 1 {
				t.Fatalf("journals = %v", f.journals(t))
			}

			out, err := runMoveCmd(t, "task_z", "--to", moveProjB)
			if err != nil {
				t.Fatalf("next move: %v\n%s", err, out)
			}
			if !strings.Contains(out, "Recovered interrupted move") {
				t.Fatalf("no recovery notice in output: %s", out)
			}
			if got := f.snapshot(t); got != want {
				t.Fatalf("state differs from two clean moves\n--- got\n%s\n--- want\n%s", got, want)
			}
			if len(f.journals(t)) != 0 {
				t.Fatalf("journal left: %v", f.journals(t))
			}
		})
	}
}

// Only the final step removes the source: until every other step is done
// the source task and its logs are intact.
func TestTaskMove_Journal_SourceRemovedLast(t *testing.T) {
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	moveStepHook = func(phase string, i int, kind string) error {
		if phase != "apply" {
			return nil
		}
		src, _ := f.local.GetTaskByIDAnyProject(f.ctx, "task_m")
		if kind == stepSource && src == nil {
			t.Errorf("source gone before the source step")
		}
		if kind != stepSource && src == nil {
			t.Errorf("source removed at step %d (%s), before the last step", i, kind)
		}
		return nil
	}
	if out, err := runMoveCmd(t, "task_m", "--to", moveProjB); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
