package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"hop.top/kit/go/storage/blob"
)

type recoverMode int

const (
	// modeAuto settles journals as a normal move finds them: resume an
	// applying journal, finish reverting a reverting one. Stops at the
	// first journal it cannot settle.
	modeAuto recoverMode = iota
	// modeResume is modeAuto run on request: every journal is attempted
	// and reported.
	modeResume
	// modeAbort reverts every journal without trying to resume it.
	modeAbort
)

// Actions a dry run reports in place of an outcome.
const (
	actionWouldResume = "would_resume"
	actionWouldRevert = "would_revert"
)

// recoveredRecord is the report line of one journal.
type recoveredRecord struct {
	Journal string `json:"journal"`
	TaskRef string `json:"task_ref"`
	Action  string `json:"action"`
	Error   string `json:"error,omitempty"`
}

// journalMatches reports whether a user filter names journal j: its old
// task ref, or its file name with or without the .json suffix.
func journalMatches(j *moveJournal, filter string) bool {
	filter = strings.TrimSpace(filter)
	return filter == j.OldRef || filter == j.key() || filter == strings.TrimSuffix(j.key(), ".json")
}

// settleJournals settles the leftover journals selected by filters (all
// when empty) according to mode. A dry run changes nothing and reports the
// action each journal would get.
func settleJournals(
	ctx context.Context, pool *dbPool, mode recoverMode, filters []string, dry bool,
) ([]recoveredRecord, error) {
	st, err := openJournalStore()
	if err != nil {
		return nil, err
	}
	objs, err := st.List(ctx, journalKeyPrefix)
	if err != nil {
		return nil, fmt.Errorf("list move journals: %w", err)
	}
	var recs []recoveredRecord
	var picked []*moveJournal
	matched := make([]bool, len(filters))
	for _, o := range objs {
		if !strings.HasSuffix(o.Key, ".json") {
			continue
		}
		j, err := loadJournal(ctx, st, o.Key)
		if err != nil {
			if mode == modeAuto {
				return nil, err
			}
			if len(filters) == 0 || filterNamesKey(filters, o.Key) || filterNamesKey(filters, strings.TrimSuffix(o.Key, ".json")) {
				recs = append(recs, recoveredRecord{Journal: o.Key, Action: outcomeFailed, Error: err.Error()})
			}
			continue
		}
		sel := len(filters) == 0
		for i, f := range filters {
			if journalMatches(j, f) {
				matched[i] = true
				sel = true
			}
		}
		if sel {
			picked = append(picked, j)
		}
	}
	for i, f := range filters {
		if !matched[i] && !recordNamesJournal(recs, f) {
			return nil, fmt.Errorf("no interrupted move matches %q", f)
		}
	}
	for _, j := range picked {
		rec := settleOne(ctx, pool, st, j, mode, dry)
		recs = append(recs, rec)
		if mode == modeAuto && rec.Action == outcomeFailed {
			return recs, fmt.Errorf("%s", rec.Error)
		}
	}
	return recs, nil
}

func filterNamesKey(list []string, s string) bool {
	for _, x := range list {
		if strings.TrimSpace(x) == s {
			return true
		}
	}
	return false
}

func recordNamesJournal(recs []recoveredRecord, filter string) bool {
	for _, r := range recs {
		if r.Journal == filter || strings.TrimSuffix(r.Journal, ".json") == filter {
			return true
		}
	}
	return false
}

func settleOne(
	ctx context.Context, pool *dbPool, st blob.Store, j *moveJournal, mode recoverMode, dry bool,
) recoveredRecord {
	rec := recoveredRecord{Journal: j.key(), TaskRef: j.OldRef}
	if dry {
		rec.Action = actionWouldResume
		if mode == modeAbort || j.Phase == phaseReverting {
			rec.Action = actionWouldRevert
		}
		return rec
	}
	if mode == modeAbort && j.Phase != phaseReverting {
		j.Phase = phaseReverting
		if err := j.save(ctx, st); err != nil {
			rec.Action, rec.Error = outcomeFailed, err.Error()
			return rec
		}
	}
	outcome, err := j.finish(ctx, pool, st)
	rec.Action = outcome
	if err != nil && (outcome == outcomeFailed || mode != modeAbort) {
		rec.Error = err.Error()
	}
	return rec
}

// recoverMoves settles journals a previous run left behind, before a
// normal move starts: resume, and revert if resuming fails.
func recoverMoves(ctx context.Context, pool *dbPool, report func(string)) error {
	recs, err := settleJournals(ctx, pool, modeAuto, nil, false)
	for _, r := range recs {
		if r.Action != outcomeFailed {
			report(fmt.Sprintf("Recovered interrupted move of %s: %s", r.TaskRef, r.Action))
		}
	}
	return err
}

// runMoveRecover implements `task move --resume|--abort`.
func runMoveRecover(cmd *cobra.Command, args []string, mode recoverMode, dry bool) error {
	pool := newDBPool(nil)
	defer pool.close()
	recs, err := settleJournals(cmdContext(cmd), pool, mode, args, dry)
	if err != nil {
		return err
	}
	if werr := writeRecoverRecords(cmd, recs, dry); werr != nil {
		return werr
	}
	failed := 0
	for _, r := range recs {
		if r.Action == outcomeFailed {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d move journal(s) could not be settled and were kept in %s", failed, moveJournalDir())
	}
	return nil
}

func writeRecoverRecords(cmd *cobra.Command, recs []recoveredRecord, dry bool) error {
	w := cmd.OutOrStdout()
	if viper.GetString("output.format") == formatJSON {
		if recs == nil {
			recs = []recoveredRecord{}
		}
		payload := map[string]any{"recovered": recs}
		if dry {
			payload["dry_run"] = true
		}
		out, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			return fmt.Errorf("encode json: %w", err)
		}
		if _, err := fmt.Fprintln(w, string(out)); err != nil {
			return fmt.Errorf("write output: %w", err)
		}
		return nil
	}
	if len(recs) == 0 {
		_, _ = fmt.Fprintln(w, "No interrupted moves.")
		return nil
	}
	for _, r := range recs {
		line := fmt.Sprintf("%s: %s (%s)", r.TaskRef, r.Action, r.Journal)
		if dry {
			line = "Dry run — " + line
		}
		if r.Error != "" {
			line += ": " + r.Error
		}
		_, _ = fmt.Fprintln(w, line)
	}
	return nil
}
