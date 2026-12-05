package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// leaveJournal plans the move of id to project b, journals it and runs
// `died` steps (all when died < 0), as a process killed mid-move would.
func (f *moveFixture) leaveJournal(t *testing.T, id string, died int) *moveJournal {
	t.Helper()
	dst, err := f.local.LookupProject(f.ctx, moveProjB)
	if err != nil || dst == nil {
		t.Fatalf("lookup: %v", err)
	}
	pool := newDBPool(f.local)
	defer pool.close()
	plan, err := planTaskMove(f.ctx, f.local, pool, f.local.Path(), id, dst)
	if err != nil {
		t.Fatalf("plan %s: %v", id, err)
	}
	st, err := openJournalStore()
	if err != nil {
		t.Fatal(err)
	}
	j := plan.newJournal()
	if err := j.save(f.ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := j.runSteps(f.ctx, pool, st, died); err != nil {
		t.Fatal(err)
	}
	return j
}

// cleanMoveSnapshot is the state after moving task_m cleanly.
func cleanMoveSnapshot(t *testing.T, seed func(*moveFixture, *testing.T)) string {
	t.Helper()
	c := newMoveFixture(t)
	seed(c, t)
	if out, err := runMoveCmd(t, "task_m", "--to", moveProjB); err != nil {
		t.Fatalf("clean move: %v\n%s", err, out)
	}
	return c.snapshot(t)
}

func useJSONOutput(t *testing.T) {
	t.Helper()
	prev := viper.GetString("output.format")
	viper.Set("output.format", "json")
	t.Cleanup(func() { viper.Set("output.format", prev) })
}

type recoveredPayload struct {
	Recovered []recoveredRecord `json:"recovered"`
	DryRun    bool              `json:"dry_run"`
}

func parseRecovered(t *testing.T, out string) recoveredPayload {
	t.Helper()
	var p recoveredPayload
	// A failing run also prints cobra's error text after the payload.
	if err := json.NewDecoder(strings.NewReader(out)).Decode(&p); err != nil {
		t.Fatalf("parse json: %v\n%s", err, out)
	}
	return p
}

func TestTaskMoveResume_FinishesLeftoverAtEveryStepCount(t *testing.T) {
	want := cleanMoveSnapshot(t, (*moveFixture).seedCrossDB)
	for _, died := range []int{0, 1, 3, 4, -1} {
		t.Run(fmt.Sprintf("died_after_%d", died), func(t *testing.T) {
			f := newMoveFixture(t)
			f.seedCrossDB(t)
			f.leaveJournal(t, "task_m", died)

			out, err := runMoveCmd(t, "--resume")
			if err != nil {
				t.Fatalf("--resume: %v\n%s", err, out)
			}
			if got := f.snapshot(t); got != want {
				t.Fatalf("state differs from a clean move\n--- got\n%s\n--- want\n%s", got, want)
			}
			if len(f.journals(t)) != 0 {
				t.Fatalf("journal left: %v", f.journals(t))
			}
			if !strings.Contains(out, "resumed") {
				t.Fatalf("report lacks %q: %s", "resumed", out)
			}
		})
	}
}

func TestTaskMoveResume_RevertsWhenResumeFails(t *testing.T) {
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	before := f.snapshot(t)
	f.leaveJournal(t, "task_m", 1)
	failApply(2, -1)
	useJSONOutput(t)

	out, err := runMoveCmd(t, "--resume")
	if err != nil {
		t.Fatalf("a clean revert is not a failure: %v\n%s", err, out)
	}
	p := parseRecovered(t, out)
	if len(p.Recovered) != 1 || p.Recovered[0].Action != "reverted" {
		t.Fatalf("recovered = %+v", p.Recovered)
	}
	if got := f.snapshot(t); got != before {
		t.Fatalf("state differs from pre-move\n--- got\n%s\n--- want\n%s", got, before)
	}
}

func TestTaskMoveAbort_RevertsToPreMoveState(t *testing.T) {
	for _, sc := range moveScenarios {
		for _, died := range []int{0, 1, sc.steps - 2} {
			t.Run(fmt.Sprintf("%s/died_after_%d", sc.name, died), func(t *testing.T) {
				f := newMoveFixture(t)
				sc.seed(f, t)
				before := f.snapshot(t)
				f.leaveJournal(t, "task_m", died)
				useJSONOutput(t)

				out, err := runMoveCmd(t, "--abort")
				if err != nil {
					t.Fatalf("--abort: %v\n%s", err, out)
				}
				p := parseRecovered(t, out)
				if len(p.Recovered) != 1 || p.Recovered[0].Action != "reverted" || p.Recovered[0].Error != "" {
					t.Fatalf("recovered = %+v", p.Recovered)
				}
				if got := f.snapshot(t); got != before {
					t.Fatalf("state differs from pre-move\n--- got\n%s\n--- want\n%s", got, before)
				}
				if len(f.journals(t)) != 0 {
					t.Fatalf("journal left: %v", f.journals(t))
				}
			})
		}
	}
}

// A journal whose every step ran but was never removed describes a move
// that finished: aborting it must not undo anything.
func TestTaskMoveAbort_CompletedMoveIsNotReverted(t *testing.T) {
	want := cleanMoveSnapshot(t, (*moveFixture).seedCrossDB)
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	f.leaveJournal(t, "task_m", -1)
	useJSONOutput(t)

	out, err := runMoveCmd(t, "--abort")
	if err != nil {
		t.Fatalf("--abort: %v\n%s", err, out)
	}
	p := parseRecovered(t, out)
	if len(p.Recovered) != 1 || p.Recovered[0].Action != "completed" {
		t.Fatalf("recovered = %+v", p.Recovered)
	}
	if got := f.snapshot(t); got != want {
		t.Fatalf("a completed move was disturbed\n--- got\n%s\n--- want\n%s", got, want)
	}
	if len(f.journals(t)) != 0 {
		t.Fatalf("journal left: %v", f.journals(t))
	}
}

func TestTaskMoveRecover_FilterByRefOrFileName(t *testing.T) {
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	f.add(t, f.local, moveProjA, "task_z")
	f.add(t, f.local, moveProjA, "task_w")
	jm := f.leaveJournal(t, "task_m", 0)
	jz := f.leaveJournal(t, "task_z", 0)
	jw := f.leaveJournal(t, "task_w", 0)
	useJSONOutput(t)

	// By moved task ref.
	out, err := runMoveCmd(t, "--abort", jm.OldRef)
	if err != nil {
		t.Fatalf("abort by ref: %v\n%s", err, out)
	}
	p := parseRecovered(t, out)
	if len(p.Recovered) != 1 || p.Recovered[0].TaskRef != jm.OldRef {
		t.Fatalf("recovered = %+v", p.Recovered)
	}
	if got := f.journals(t); len(got) != 2 {
		t.Fatalf("journals = %v, want the other two kept", got)
	}

	// By file name, with and without the suffix.
	out, err = runMoveCmd(t, "--abort", jz.key())
	if err != nil {
		t.Fatalf("abort by file: %v\n%s", err, out)
	}
	if p := parseRecovered(t, out); len(p.Recovered) != 1 || p.Recovered[0].TaskRef != jz.OldRef {
		t.Fatalf("recovered = %+v", p.Recovered)
	}
	out, err = runMoveCmd(t, "--abort", strings.TrimSuffix(jw.key(), ".json"))
	if err != nil {
		t.Fatalf("abort by bare name: %v\n%s", err, out)
	}
	if len(f.journals(t)) != 0 {
		t.Fatalf("journals left: %v", f.journals(t))
	}

	// A filter naming nothing is an error, and touches nothing.
	f.leaveJournal(t, "task_m", 0)
	if _, err := runMoveCmd(t, "--abort", "acme/a/T-9999"); err == nil {
		t.Fatal("want an error for a filter that matches no journal")
	}
	if len(f.journals(t)) != 1 {
		t.Fatalf("journals = %v, want untouched", f.journals(t))
	}
}

func TestTaskMoveRecover_FlagMisuse(t *testing.T) {
	newMoveFixture(t)
	cases := map[string][]string{
		"resume+abort": {"--resume", "--abort"},
		"resume+to":    {"--resume", "--to", moveProjB},
		"abort+to":     {"--abort", "--to", moveProjB},
		"neither":      {"task_m"},
		"to alone":     {"--to"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := runMoveCmd(t, args...)
			if err == nil {
				t.Fatalf("want an error\n%s", out)
			}
		})
	}
	_, err := runMoveCmd(t, "--resume", "--abort")
	if err == nil || !strings.Contains(err.Error(), "resume") || !strings.Contains(err.Error(), "abort") {
		t.Fatalf("error should name the flags: %v", err)
	}
}

func TestTaskMoveRecover_DryRunWritesNothing(t *testing.T) {
	for _, mode := range []recoverMode{modeResume, modeAbort} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			f := newMoveFixture(t)
			f.seedCrossDB(t)
			f.leaveJournal(t, "task_m", 2)
			before := f.snapshot(t)
			journalsBefore := f.journals(t)

			cmd := &cobra.Command{}
			buf := new(bytes.Buffer)
			cmd.SetOut(buf)
			useJSONOutput(t)
			if err := runMoveRecover(cmd, nil, mode, true); err != nil {
				t.Fatalf("dry run: %v", err)
			}
			p := parseRecovered(t, buf.String())
			want := actionWouldResume
			if mode == modeAbort {
				want = actionWouldRevert
			}
			if !p.DryRun || len(p.Recovered) != 1 || p.Recovered[0].Action != want {
				t.Fatalf("payload = %+v, want action %s", p, want)
			}
			if got := f.snapshot(t); got != before {
				t.Fatalf("dry run changed state\n--- got\n%s\n--- want\n%s", got, before)
			}
			if got := f.journals(t); strings.Join(got, ",") != strings.Join(journalsBefore, ",") {
				t.Fatalf("dry run changed journals: %v", got)
			}
		})
	}
}

func TestTaskMoveRecover_JSONShape(t *testing.T) {
	f := newMoveFixture(t)
	f.seedCrossDB(t)
	j := f.leaveJournal(t, "task_m", 1)
	useJSONOutput(t)

	out, err := runMoveCmd(t, "--resume")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var raw map[string][]map[string]any
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	recs := raw["recovered"]
	if len(recs) != 1 {
		t.Fatalf("recovered = %v", raw)
	}
	r := recs[0]
	if r["journal"] != j.key() || r["task_ref"] != j.OldRef || r["action"] != "resumed" {
		t.Fatalf("record = %v", r)
	}
	if _, has := r["error"]; has {
		t.Fatalf("error must be omitted when empty: %v", r)
	}
}

func TestTaskMoveRecover_NoJournalsIsFriendlyNoop(t *testing.T) {
	newMoveFixture(t)
	for _, flag := range []string{"--resume", "--abort"} {
		out, err := runMoveCmd(t, flag)
		if err != nil || !strings.Contains(out, "No interrupted moves") {
			t.Fatalf("%s: err=%v out=%q", flag, err, out)
		}
	}
	useJSONOutput(t)
	out, err := runMoveCmd(t, "--resume")
	if err != nil {
		t.Fatal(err)
	}
	if p := parseRecovered(t, out); p.Recovered == nil || len(p.Recovered) != 0 {
		t.Fatalf("want an empty recovered array, got %s", out)
	}
}

func TestTaskMoveRecover_FailedRevertKeepsJournalAndFails(t *testing.T) {
	for _, flag := range []string{"--resume", "--abort"} {
		t.Run(flag, func(t *testing.T) {
			f := newMoveFixture(t)
			f.seedCrossDB(t)
			f.leaveJournal(t, "task_m", 2)
			moveStepHook = func(phase string, i int, kind string) error {
				if phase == "revert" || (phase == "apply" && i == 3) {
					return errInjected
				}
				return nil
			}
			useJSONOutput(t)

			out, err := runMoveCmd(t, flag)
			if err == nil {
				t.Fatalf("want a non-zero exit when a journal ends failed\n%s", out)
			}
			p := parseRecovered(t, out)
			if len(p.Recovered) != 1 || p.Recovered[0].Action != "failed" || p.Recovered[0].Error == "" {
				t.Fatalf("recovered = %+v", p.Recovered)
			}
			if len(f.journals(t)) != 1 {
				t.Fatalf("journal must be kept: %v", f.journals(t))
			}

			// Once the fault clears, the kept journal can be settled.
			moveStepHook = nil
			if out, err := runMoveCmd(t, "--abort"); err != nil {
				t.Fatalf("second abort: %v\n%s", err, out)
			}
			if len(f.journals(t)) != 0 {
				t.Fatalf("journal left: %v", f.journals(t))
			}
		})
	}
}
