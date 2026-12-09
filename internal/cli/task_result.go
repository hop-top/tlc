package cli

import (
	"fmt"

	"github.com/spf13/cobra"
	kitcli "hop.top/kit/go/console/cli"
	"hop.top/tlc/internal/core"
)

// taskResult is the one way a task write verb reports what it changed.
//
// A verb opens a result before its first write, records each task it
// changed with donef (or previews it with preview under --dry-run), and
// flushes once at the end. Under a structured format (json, yaml, csv,
// --template) the flush writes the changed tasks as ONE document: an
// array of taskRecord, one element per task, whatever the number of ids
// the verb was given. Under the human formats the verb's own line is
// printed as it happens. Everything goes through cmd.OutOrStdout(), so a
// caller that redirects the command's writer (-o <path>) captures it.
//
// A dry run under a structured format flushes kit's plan document, one
// "update" effect per task, matching `task create --dry-run`.
//
// Usage:
//
//	out, err := newTaskResult(cmd)
//	if err != nil { return err }
//	for ... {
//	    // after the write succeeds:
//	    out.donef(task, "Claimed task %s\n", taskDisplayID(task))
//	}
//	if err := out.flush(); err != nil { return err }
type taskResult struct {
	cmd     *cobra.Command
	ro      recordOpts
	tasks   []*core.Task
	effects []kitcli.Effect
}

// newTaskResult resolves the output request. It fails before any write
// when the flag combination is invalid, so a usage error never follows a
// state change.
func newTaskResult(cmd *cobra.Command) (*taskResult, error) {
	ro, err := resolveRecordOpts(cmd, taskRecordFields)
	if err != nil {
		return nil, err
	}
	return &taskResult{cmd: cmd, ro: ro}, nil
}

// structured reports whether the result renders as a document.
func (r *taskResult) structured() bool { return r.ro.structured() }

// sayf prints a human line to the command's writer; structured formats
// print nothing (the records carry the same facts).
func (r *taskResult) sayf(format string, a ...any) {
	if r.structured() {
		return
	}
	_, _ = fmt.Fprintf(r.cmd.OutOrStdout(), format, a...)
}

// record notes a changed task without printing a human line.
func (r *taskResult) record(t *core.Task) { r.tasks = append(r.tasks, t) }

// donef records a changed task and prints its human line.
func (r *taskResult) donef(t *core.Task, format string, a ...any) {
	r.record(t)
	r.sayf(format, a...)
}

// preview records a task a dry run would change. verb and detail follow
// printTaskDryRun.
func (r *taskResult) preview(t *core.Task, verb, detail string) {
	if !r.structured() {
		printTaskDryRun(r.cmd, t, verb, detail)
		return
	}
	d := detail
	if d == "" {
		d = verb
	}
	r.effects = append(r.effects, kitcli.Effect{
		Kind: "update", Target: "task:" + t.ID, Reversible: true, Detail: verb + ": " + d,
	})
}

// flushPlan flushes as a dry run even when the command's own --dry-run
// flag is not kit's (sync-projection has a local one).
func (r *taskResult) flushPlan() error {
	if !r.structured() {
		return nil
	}
	return renderCreatePlan(r.cmd, r.ro, kitcli.Plan{Effects: r.effects})
}

// flush writes the structured document, if any. It is a no-op under the
// human formats.
func (r *taskResult) flush() error {
	if !r.structured() {
		return nil
	}
	if dryRunSkipsWrite(r.cmd) {
		return renderCreatePlan(r.cmd, r.ro, kitcli.Plan{Effects: r.effects})
	}
	return writeRecords(r.cmd.OutOrStdout(), r.ro, taskRecordFields, taskRecords(r.tasks), false)
}

// writeDocument renders doc, a report that is not a list of tasks, under a
// structured format and reports whether it did. Under the human formats
// it writes nothing and the caller prints its text. csv has no meaning for
// a report and is refused rather than silently rendered as json.
func writeDocument(cmd *cobra.Command, doc any) (bool, error) {
	ro, err := resolveRecordOpts(cmd, taskRecordFields)
	if err != nil {
		return false, err
	}
	if !ro.structured() {
		return false, nil
	}
	if ro.format == formatCSV {
		return false, usageErr(fmt.Errorf("--format csv is not supported by %s; use json or yaml", cmd.CommandPath()))
	}
	return true, writeDoc(cmd.OutOrStdout(), ro, doc, nil)
}
