package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"charm.land/huh/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"
	kitcli "hop.top/kit/go/console/cli"
	"hop.top/tlc/internal/config"
	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

var TaskCreateCmd = &cobra.Command{
	Use:   "create [title]",
	Short: "Create new task",
	Long: `Create a new task with the given title.

Without a title argument or with --interactive, prompts for fields
through an interactive form. Mints a durable TypeID and allocates a
per-project monotonic sequence number for the human-facing alias.
Each invocation creates a fresh task, so the operation is not idempotent.

With --recipe the recipe's steps become the tasks instead of a title:
into --track, into the track of the task named by --for (which is
bound as subject.* and blocked on the run's leaves), into a track named
by --for, or trackless. --var binds the recipe's vars, --task keeps a
subset of the steps, --assign picks assignees for steps that name none.

--dry-run prints what would be created without writing, for both a
single task and a recipe run. It is not available with --interactive.

With --format json or yaml (or csv, or --template) a single create prints
the task as one record with the fields of a task list row. A dry run
prints the same record without seq and display_id, which storage has not
allocated, and with "dry_run": true.

Examples:
  tlc task create "Fix login" --track auth
  tlc task create --recipe fix-flow --for T-0042
  tlc task create --recipe code-review --var pr=42 --track review-42
  tlc task create --recipe code-review --var pr=42 --task lint,review`,
	Annotations: map[string]string{
		"kit/side-effect": "write-local",
		"kit/idempotent":  "no",
	},
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if recipeFlagRecipe != "" {
			if len(taskMeta) > 0 {
				return fmt.Errorf("--meta cannot be combined with --recipe")
			}
			return runTaskCreateRecipe(cmd, args)
		}
		var title string
		if len(args) > 0 {
			title = trimMatchingQuotes(args[0])
		}

		if taskInteractive || title == "" {
			if !interactiveAvailable(cmd) {
				return fmt.Errorf(
					"interactive task creation requires a terminal; " +
						"pass a title and flags instead",
				)
			}
			// The form collects the fields and then stores them, so a
			// dry run here would prompt for a whole task only to throw
			// it away. Refuse instead of misleading either way.
			if kitcli.IsDryRun(cmd) {
				return fmt.Errorf(
					"--dry-run cannot preview an interactive create; " +
						"pass a title and flags instead",
				)
			}
			return createTaskInteractive(title)
		}

		meta := make(map[string]interface{})
		if blockedBy := core.NormalizeBlockedBy(taskBlockedBy); len(blockedBy) > 0 {
			meta["blocked_by"] = blockedBy
		}
		if eva := core.NormalizeStringSliceMeta(taskEva); len(eva) > 0 {
			meta["eva"] = eva
		}
		// User meta merges last-in-code but cannot collide with the
		// internal keys above: reserved names are refused up front.
		meta, err := core.MergeUserMeta(meta, metaFromFlags(taskMeta), nil)
		if err != nil {
			return metaWriteError(err)
		}

		var staleTimeout *time.Duration
		if taskCreateTimeout != "" {
			d, err := time.ParseDuration(taskCreateTimeout)
			if err != nil {
				return fmt.Errorf("invalid --timeout %q: %w", taskCreateTimeout, err)
			}
			staleTimeout = &d
		}

		var sched taskScheduling
		if err := sched.parse(taskDue, taskRemindAt, taskRRule, taskNoAutoRemind); err != nil {
			return err
		}

		status, err := resolveInitialStatus(taskStatus)
		if err != nil {
			return err
		}

		dryRun := kitcli.IsDryRun(cmd)
		ro, err := resolveRecordOpts(cmd, taskRecordFields)
		if err != nil {
			return err
		}
		var structured *recordOpts
		if ro.structured() {
			structured = &ro
		}
		err = saveTask(cmd, cmd.OutOrStdout(), structured, taskID, title, taskDescription, status, taskAssignedTo, taskEffort, taskPriority, taskTags, taskReference, meta, staleTimeout, &sched, dryRun)
		if err != nil {
			return err
		}
		if dryRun {
			// Nothing was written, so there is no new state for the
			// projection to describe. Rewriting it here would be a
			// side effect of the flag that suppresses side effects.
			return nil
		}
		return writeProjection()
	},
}

func createTaskInteractive(initialTitle string) error {
	var (
		title       = initialTitle
		description string
		status      string
		assignee    string
		tags        []string
		prio        string
		effort      string
		domain      string
	)

	wm := core.DefaultWorkflow()
	// Preselect the same status the non-interactive path would choose,
	// rather than a hardcoded TODO that a renamed vocabulary does not
	// contain (the select would then open on no option at all).
	if initial, err := wm.InitialStatus(); err == nil {
		status = string(initial)
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Task Title").
				Value(&title).
				Validate(func(s string) error {
					if len(s) == 0 {
						return fmt.Errorf("title required")
					}
					return nil
				}),

			huh.NewText().
				Title("Description").
				Value(&description).
				Lines(5),
		),

		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Status").
				Options(interactiveStatusOptions(wm)...).
				Value(&status),

			huh.NewInput().
				Title("Assigned To").
				Placeholder("@username").
				Value(&assignee),
		),

		huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Tags").
				Options(interactiveTagOptions()...).
				Value(&tags),

			huh.NewSelect[string]().
				Title("Priority").
				Options(interactivePriorityOptions()...).
				Value(&prio),

			huh.NewSelect[string]().
				Title("Effort").
				Options(interactiveEffortOptions()...).
				Value(&effort),

			huh.NewInput().
				Title("Domain").
				Placeholder("cli, core, storage...").
				Value(&domain),
		),
	)

	if err := form.Run(); err != nil {
		return fmt.Errorf("failed to run form: %w", err)
	}

	meta := make(map[string]interface{})
	if domain != "" {
		meta["domain"] = domain
	}

	// Never a dry run: the caller refuses --dry-run before showing the
	// form rather than prompting for a task it would discard.
	err := saveTask(nil, os.Stdout, nil, "", title, description, status, assignee, effort, prio, tags, "", meta, nil, nil, false)
	if err != nil {
		return err
	}
	return writeProjectionGlobal()
}

// The interactive form's option builders.
//
// Extracted from the form for two reasons. huh's runner needs a
// terminal, so what the form OFFERED is otherwise unobservable to a
// test — and "what was offered" is precisely the contract that broke.
// And every one of these lists feeds saveTask, which normalises against
// the CONFIGURED vocabulary, so an option list that does not come from
// config is not a cosmetic default: under a renamed vocabulary EVERY
// offered value is rejected on submit and the user's filled-in form is
// discarded.

// interactiveStatusOptions renders the workflow's statuses, labeled.
//
// Takes the WorkflowManager rather than reaching for the singleton so
// the caller's instance and the offered list cannot disagree.
func interactiveStatusOptions(wm *core.WorkflowManager) []huh.Option[string] {
	all := wm.GetAllStatuses()
	opts := make([]huh.Option[string], 0, len(all))
	for _, s := range all {
		def, _ := wm.GetStatusDef(core.TaskStatus(s)) //nolint:errcheck // best-effort label lookup
		label := s
		if def != nil && def.Label != "" {
			label = def.Label
		}
		opts = append(opts, huh.NewOption(label, s))
	}
	return opts
}

// interactivePriorityOptions renders the configured priorities in
// declared order, which IS rank order — most urgent first — so the list
// must not be sorted.
//
// The value is always the configured NAME, because that is what
// NormalizePriority accepts; the label carries the human gloss the
// hardcoded "P0 (Critical)" list used to spell out inline.
func interactivePriorityOptions() []huh.Option[string] {
	defs := core.ConfiguredPriorityDefinitions()
	opts := make([]huh.Option[string], 0, len(defs))
	for _, d := range defs {
		opts = append(opts, huh.NewOption(vocabOptionLabel(d.Name, d.Label), d.Name))
	}
	return opts
}

// interactiveEffortOptions renders the configured efforts in declared
// order — smallest first — behind an empty option.
//
// Effort is optional, and a select has no other way to express "none":
// without the empty entry the form would force an estimate the
// non-interactive path leaves unset.
func interactiveEffortOptions() []huh.Option[string] {
	defs := core.ConfiguredEffortDefinitions()
	opts := make([]huh.Option[string], 0, len(defs)+1)
	opts = append(opts, huh.NewOption("(none)", ""))
	for _, d := range defs {
		opts = append(opts, huh.NewOption(vocabOptionLabel(d.Name, d.Label), d.Name))
	}
	return opts
}

// interactiveTagOptions renders the configured tag vocabulary.
//
// Sourced from core.SuggestedTags under BOTH policies, not only closed.
// Under `closed` the reason is the same as priority's: core.ValidateTags
// rejects anything outside the vocabulary, so a hardcoded list fails on
// submit. Under `open` nothing would reject a hardcoded list — but the
// composed axes are the tags tlc's own `label init` and `sync` emit, so
// suggesting them keeps a hand-picked tag spelled the way a forge
// round-trips it, and it is the only source that cannot fall a rename
// behind the way the bare feat/fix list did.
func interactiveTagOptions() []huh.Option[string] {
	tags := core.SuggestedTags()
	opts := make([]huh.Option[string], 0, len(tags))
	for _, t := range tags {
		opts = append(opts, huh.NewOption(t, t))
	}
	return opts
}

// vocabOptionLabel renders "NAME (Label)", or bare NAME when the
// definition declares no label — never a dangling "NAME ()".
func vocabOptionLabel(name, label string) string {
	if label == "" {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, label)
}

// saveTask builds the task, runs every rule that governs a create, and
// stores it. With dryRun set it stops short of the write and reports
// what would have been created — after the validation, the derivation
// and the stage gate, so a preview is refused by exactly what would
// refuse the real thing rather than reporting a create that cannot
// happen.
//
// A non-nil structured request renders the task as one record (json,
// yaml, csv or a template) and nothing else on w: the human chatter
// that accompanies a create is dropped or sent to stderr.
func saveTask(cmd *cobra.Command, w io.Writer, structured *recordOpts, id, title, description, status, assignedTo, effort, priority string, tags []string, reference string, meta map[string]interface{}, staleTimeout *time.Duration, sched *taskScheduling, dryRun bool) error {
	description = unescapeMarkdown(description)
	log.Debug("Saving task", "id", id, "title", title, "status", status)

	// Normalize enum fields (empty stays empty — those fields are optional).
	// Done before config validation so downstream rules see canonical values
	// and so the storage row only ever contains canonical forms.
	if status != "" {
		normalized, ok := NormalizeStatus(status)
		if !ok {
			return unknownStatusError(status)
		}
		status = normalized
	}
	if effort != "" {
		normalized, ok := NormalizeEffort(effort)
		if !ok {
			return unknownEffortError(effort)
		}
		effort = normalized
	}
	if priority != "" {
		normalized, ok := NormalizePriority(priority)
		if !ok {
			return invalidPriorityError(priority)
		}
		priority = normalized
	}

	// The tag vocabulary gate. Before the regex rules below, not after:
	// ValidationConfig can only see tags as one comma-joined string, so
	// it can assert a shape but never membership, and its message would
	// name a pattern rather than the offending tag.
	if err := core.ValidateTags(tags); err != nil {
		return err //nolint:wrapcheck // policy message names the offending tag; wrapping buries it
	}

	// Config-driven validation for create.
	valCfg := getValidationConfig()
	if err := valCfg.ValidateTaskOp(config.ValidationOpCreate, config.TaskFields{
		Title:       title,
		Description: description,
		Status:      status,
		AssignedTo:  assignedTo,
		Effort:      effort,
		Priority:    priority,
		Tags:        tags,
		Reference:   reference,
	}); err != nil {
		return err
	}

	s, err := getStorage()
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	// Structured output owns w; anything human written along the way
	// (an auto-created track, a warning) must not corrupt the document.
	human, warn := w, w
	if structured != nil {
		human, warn = io.Discard, os.Stderr
	}

	ctx := context.Background()
	if blockedBy := core.NormalizeBlockedBy(meta["blocked_by"]); len(blockedBy) > 0 {
		validated, err := validateBlockedByRefs(ctx, s, s, blockedBy)
		if err != nil {
			return err
		}
		meta["blocked_by"] = validated
	}

	// Mint a durable TypeID when the user didn't pass --id. Seq is allocated
	// atomically by storage on insert (per-project monotonic counter) so we
	// don't pre-allocate here.
	finalID := id
	if finalID == "" {
		finalID = core.NewTaskID()
	}

	now := time.Now().UTC()

	var assigneePtr *string
	if assignedTo != "" {
		assigneePtr = &assignedTo
	}

	task := &core.Task{
		ID:           finalID,
		Title:        title,
		Description:  description,
		Status:       core.TaskStatus(status),
		AssignedTo:   assigneePtr,
		Effort:       core.Effort(effort),
		Priority:     core.Priority(priority),
		Tags:         tags,
		Reference:    reference,
		CreatedAt:    now,
		UpdatedAt:    now,
		Meta:         meta,
		StaleTimeout: staleTimeout,
	}
	if sched != nil {
		task.DueAt = sched.dueAt
		task.RemindAt = sched.remindAt
		task.RRule = sched.rrule
		task.NoAutoRemind = sched.noAutoRemind
	}

	// Provenance first, then derivation, then the priority-keyed
	// scheduling defaults — in that order, because each reads what the
	// previous one settled.
	//
	// A -p on create is a human's value, so it is marked manual here and
	// no rule will ever overwrite it. A task created WITHOUT -p gets a
	// derived one only when the user opted in via
	// `task.priority_derivation.on_create`; with that off, or with no
	// rules declared at all, this whole block is a no-op and the task is
	// stored exactly as it was before.
	if task.Priority != "" {
		core.MarkPriorityManual(task)
	} else if err := deriveTaskPriorityOnCreate(w, task); err != nil {
		return err
	}

	// Apply priority-based scheduling defaults from config.
	applySchedulingConfig(task)

	// Auto-assign project_id if in a project context.
	if proj := core.DetectProject(); proj != nil && proj.ProjectID != "" {
		task.ProjectID = &proj.ProjectID
	}

	// Link to track if specified.
	var parentTrackType string
	var plannedTrack *core.Track
	if taskTrack != "" {
		var resolved string
		var trackErr error
		if dryRun {
			resolved, plannedTrack, trackErr = planTrackLink(ctx, human, s, taskTrack)
		} else {
			resolved, trackErr = resolveOrCreateTrack(ctx, human, s, taskTrack)
		}
		if trackErr != nil {
			return trackErr
		}
		task.TrackID = &resolved
		if plannedTrack != nil {
			parentTrackType = plannedTrack.Type
		}
		// Read parent track type for the stage gate so feature_freeze
		// can permit fix/chore tasks under fix/chore tracks. Errors are
		// non-fatal here — the gate falls back to treating an unknown
		// type as a feature task (the most-restrictive default).
		if tr, _ := s.GetTrack(ctx, resolved); tr != nil {
			parentTrackType = tr.Type
		}
	}

	// Stage gate: refuse the create when the active scope's stage
	// forbids it. Empty scope (no project context) skips the gate.
	if task.ProjectID != nil && *task.ProjectID != "" {
		if err := core.GateTaskCreate(*task.ProjectID, parentTrackType); err != nil {
			return err
		}
	}

	if task.Reference == "" {
		task.Reference = buildTaskReference(task.ID, core.DetectProject())
	}

	// Everything that could refuse this create has now run. Stop here
	// on a dry run: seq is allocated by storage on insert, so reaching
	// CreateTask would burn a per-project sequence number and leave a
	// gap in the alias run with no task behind it.
	if dryRun {
		if structured != nil {
			return renderCreatePlan(cmd, *structured, taskCreatePlan(task, plannedTrack))
		}
		printTaskCreateDryRun(w, task)
		return nil
	}

	// Retry with a fresh TypeID if the generated ID collides. TypeIDs are
	// uuidv7-backed so collisions are vanishingly rare, but the retry is
	// cheap and keeps create-task robust under any concurrent insert that
	// happened to mint the same suffix.
	for {
		err := s.CreateTask(ctx, task)
		if err == nil {
			break
		}
		if id != "" || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return fmt.Errorf("failed to create task: %w", err)
		}
		task.ID = core.NewTaskID()
		task.Seq = 0 // re-allocate seq for the new id
		task.Reference = buildTaskReference(task.ID, core.DetectProject())
	}

	logEntry := &core.LogEntry{
		TaskID:    task.ID,
		Timestamp: now,
		By:        core.GetCurrentUser(),
		Action:    "CREATED",
		Note:      "Task created via CLI",
	}
	if err := s.AddLog(ctx, logEntry); err != nil {
		_, _ = fmt.Fprintf(warn, "Warning: failed to write log: %v\n", err)
	}

	if structured != nil {
		return writeTaskCreateRecord(w, *structured, task)
	}

	// Display alias by default; verbose output adds the durable TypeID.
	alias := core.FormatTaskAlias(task)
	if alias == "" {
		alias = task.ID
	}
	_, _ = fmt.Fprintf(w, "Created task %s: %s\n", alias, task.Title)
	if isShowTypeIDOutput() && alias != task.ID {
		_, _ = fmt.Fprintf(w, "  ID: %s\n", task.ID)
	}
	return nil
}

// taskCreateRecord is a created task in structured output: the same
// record `task list` emits per row.
type taskCreateRecord struct {
	taskRecord
}

// writeTaskCreateRecord renders the created task as ONE record with
// exactly the `task list` fields.
func writeTaskCreateRecord(w io.Writer, ro recordOpts, task *core.Task) error {
	rec := taskCreateRecord{taskRecord: taskRecords([]*core.Task{task})[0]}
	return writeRecords(w, ro, taskRecordFields, rec, true)
}

// planTrackLink resolves the --track of a dry run. A track that does not
// exist is returned as the one a real run would auto-create, validated
// the way the real create validates it, and is not stored.
func planTrackLink(ctx context.Context, w io.Writer, s *storage.SQLiteStorage, ref string) (string, *core.Track, error) {
	resolved, err := resolveTrackID(ctx, s, ref)
	if err == nil {
		return resolved, nil, nil
	}
	if !errors.Is(err, ErrTrackNotFound) {
		return "", nil, err
	}
	track, err := newAutoTrack(w, ref)
	if err != nil {
		return "", nil, err
	}
	return track.ID, track, nil
}

// taskCreatePlan is kit's plan for a create: the track the run would
// auto-create, if any, then the task row.
func taskCreatePlan(task *core.Task, planned *core.Track) kitcli.Plan {
	var p kitcli.Plan
	if planned != nil {
		p.Effects = append(p.Effects, trackCreateEffect(planned))
		if !taskNoPrompt {
			p.Warnings = append(p.Warnings, fmt.Sprintf(
				"track %q does not exist; the real run asks before creating it (--no-prompt skips the question)",
				planned.ID))
		}
	}
	p.Effects = append(p.Effects, taskCreateEffect(task))
	return p
}

// printTaskCreateDryRun reports the task a real create would have
// stored, mirroring `track create --dry-run`.
//
// No alias is printed: the per-project seq behind it is allocated by
// storage on insert, so naming one here would either invent a number or
// burn a real one. The durable TypeID is already settled and is shown
// under the same --verbose gate the create path uses.
func printTaskCreateDryRun(w io.Writer, task *core.Task) {
	_, _ = fmt.Fprintf(w, "Dry run — would create task: %s\n", task.Title)
	_, _ = fmt.Fprintf(w, "  Status: %s\n", task.Status)
	if task.AssignedTo != nil && *task.AssignedTo != "" {
		_, _ = fmt.Fprintf(w, "  Assigned: %s\n", *task.AssignedTo)
	}
	if task.Priority != "" {
		_, _ = fmt.Fprintf(w, "  Priority: %s\n", task.Priority)
	}
	if task.Effort != "" {
		_, _ = fmt.Fprintf(w, "  Effort: %s\n", task.Effort)
	}
	if len(task.Tags) > 0 {
		_, _ = fmt.Fprintf(w, "  Tags: %s\n", strings.Join(task.Tags, ", "))
	}
	if task.TrackID != nil && *task.TrackID != "" {
		_, _ = fmt.Fprintf(w, "  Track: %s\n", *task.TrackID)
	}
	if isShowTypeIDOutput() {
		_, _ = fmt.Fprintf(w, "  ID: %s\n", task.ID)
	}
}

// buildTaskReference constructs an absolute task URI.
// Format: tlc://<projectID>/<taskID> when a project is detected;
// falls back to tlc://<taskID> (relative) otherwise.
func buildTaskReference(taskID string, proj *core.ProjectDetection) string {
	if proj != nil && proj.ProjectID != "" {
		return fmt.Sprintf("tlc://%s/%s", proj.ProjectID, taskID)
	}
	return fmt.Sprintf("tlc:///%s", taskID)
}

// resolveInitialStatus returns the status a create lands in.
//
// An explicit --status passes through untouched, so scripts naming a
// status keep working and an invalid one is still rejected downstream by
// saveTask's normaliser (which names the configured vocabulary).
//
// Empty means the user nominated nothing, and the answer comes from the
// workflow: task.default_status when set, else the initial-role status.
// Both live in the same TaskConfig the workflow already validates
// against, so create cannot disagree with the config that gates it.
func resolveInitialStatus(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	wm, err := core.DefaultWorkflowE()
	if err != nil {
		return "", fmt.Errorf("invalid task workflow configuration: %w", err)
	}
	status, err := wm.InitialStatus()
	if err != nil {
		return "", fmt.Errorf(
			"no initial status to create into: %w; "+
				"set task.default_status or give a status role \"initial\"", err,
		)
	}
	return string(status), nil
}

// initialStatusFlagUsageDefault is the usage string the flag carries at
// registration time.
//
// It names no status on purpose. Registration runs from init(), long
// before any config file is read, and DefaultWorkflowE caches its answer
// in a sync.Once — so resolving a concrete status here would permanently
// pin the process to the BUILT-IN vocabulary and defeat the whole fix.
// refreshCreateStatusUsage fills in the real one after initConfig.
const initialStatusFlagUsageDefault = "Initial status (default: configured task.default_status)"

// initialStatusFlagUsage renders --status help that stays true under a
// renamed vocabulary. The flag default is empty, so cobra prints no
// "(default ...)" of its own; naming the resolved status here keeps help
// from implying that omitting the flag leaves the status unset.
//
// Reads the config provider directly rather than going through
// DefaultWorkflowE. This runs from the help path, which fires BEFORE
// argv's `-c key=value` overrides are merged; DefaultWorkflowE memoises
// its answer in a sync.Once, so resolving through it here would pin the
// process to the pre-override config and silently drop those overrides
// for every later caller.
func initialStatusFlagUsage() string {
	status := core.ConfiguredInitialTaskStatus()
	if status == "" {
		return initialStatusFlagUsageDefault
	}
	return fmt.Sprintf("Initial status (default %s)", status)
}

// refreshCreateStatusUsage re-renders the --status usage string against
// the now-loaded config. Called from the same post-initConfig points as
// restampConfiguredStatusEnum, for the same reason: the flag is
// registered before the config file is read.
//
// Only the leading prose is replaced. kit appends its own "(one of:
// ...)" enum suffix to the same Usage string, and restampConfiguredStatusEnum
// rewrites that half; overwriting the whole string here would drop the
// vocabulary list from help.
func refreshCreateStatusUsage() {
	f := TaskCreateCmd.Flags().Lookup("status")
	if f == nil {
		return
	}
	suffix := ""
	if i := strings.Index(f.Usage, "(one of:"); i >= 0 {
		suffix = " " + f.Usage[i:]
	}
	f.Usage = initialStatusFlagUsage() + suffix
}

// ResetCreateFlags clears all flag state on TaskCreateCmd using
// cobra's built-in ResetFlags, then re-registers with fresh defaults.
// Call before Execute() to prevent stale state from a prior
// invocation leaking into the next one (T-0231).
func ResetCreateFlags() {
	TaskCreateCmd.ResetFlags()
	registerCreateFlags(TaskCreateCmd)
}

// registerCreateFlags binds task-create flags to package-level vars.
func registerCreateFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&taskID, "id", "", "Task ID (e.g. T-0042)")
	cmd.Flags().StringVarP(&taskDescription, "description", "d", "", "Task description")
	// Empty, not "TODO": a hardcoded default is supplied on every run and
	// so outranks task.default_status, which under a renamed vocabulary
	// means create is rejected by the user's own config. Empty keeps "not
	// specified" distinguishable from an explicit choice; resolveInitialStatus
	// fills it in.
	cmd.Flags().StringVarP(&taskStatus, "status", "s", "", initialStatusFlagUsageDefault)
	cmd.Flags().StringVarP(&taskAssignedTo, "assigned-to", "a", "", "Assignee username")
	cmd.Flags().StringVarP(&taskEffort, "effort", "e", "", "Effort estimate")
	cmd.Flags().StringVarP(&taskPriority, "priority", "p", "", "Priority")
	cmd.Flags().StringSliceVar(&taskBlockedBy, "blocked-by", []string{}, "Blocking task IDs (repeatable)")
	cmd.Flags().StringSliceVar(&taskTags, "tag", []string{}, "Tags (repeatable)")
	cmd.Flags().StringVarP(&taskReference, "reference", "r", "", "Reference pointer")
	cmd.Flags().BoolVarP(&taskInteractive, "interactive", "i", false, "Interactive prompt mode")
	cmd.Flags().StringVar(&taskCreateTimeout, "timeout", "", "Stale timeout (e.g. 2h)")
	cmd.Flags().StringVar(&taskTrack, "track", "", "Link task to a track ID")
	cmd.Flags().StringVar(&taskDue, "due", "", "Due date (tomorrow, in 3d, 2025-05-01)")
	cmd.Flags().StringVar(&taskRemindAt, "remind-at", "", "One-shot reminder time")
	cmd.Flags().StringVar(&taskRRule, "rrule", "", "Recurring reminder RRULE (e.g. FREQ=DAILY, FREQ=WEEKLY;BYDAY=MO,WE,FR)")
	cmd.Flags().BoolVar(&taskNoAutoRemind, "no-auto-remind", false, "Suppress 12h-before-due reminder")
	cmd.Flags().StringSliceVar(&taskEva, "eva", []string{}, "Eva annotations (repeatable)")
	cmd.Flags().StringToStringVar(&taskMeta, "meta", nil, "Set user meta key=value (repeatable; string values)")
	registerRecipeFlags(cmd)
}

func init() {
	registerCreateFlags(TaskCreateCmd)
}
