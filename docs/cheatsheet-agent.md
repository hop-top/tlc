# tlc Cheatsheet — Task Management (Agent)

Quick reference for autonomous agents, scripts, and LLMs using the CLI.
Scannable in 30 seconds.

---

## Prerequisites

```bash
tlc version                              # verify install
tlc doctor                               # check env + config health
tlc init                                 # initialise project (first time only)
tlc init --dry-run                       # preview only; writes nothing (--format json for a plan)

# Target another project per-call
tlc -c /path/to/.tlc/config.yaml task list

# Registry rows pointing at the wrong database ("task not found in project" on cross-project refs)
tlc project repair --format json         # verdict + task counts per database; report only
tlc project repair --yes                 # re-point mismatched rows; split rows are never touched
```

---

## Agent Loop Contract

```
1. Claim      →  tlc task claim <id>              (transitions todo → in_progress)
2. Work       →  implement, commit, test
3. Log        →  tlc task update <id> -d "<prev>\n\nSessions:\n- <session-id> (<agent>)"
4. Complete   →  tlc task complete <id>           (transitions in_progress → done)
```

**DO:** claim before starting. **DON'T:** make plan/code/doc changes without a claimed task.
**DO:** read current description before `-d` (it replaces, not appends).
**DON'T:** use built-in TaskCreate/TaskUpdate/TaskList — use `tlc` exclusively.

---

## Create

```bash
tlc task create "Title"                          # tlc auto-assigns ID
tlc task create "Title" --tag feat --priority P1
tlc task create "Title" --assigned-to exo
tlc task create "Title" --blocked-by T-0041 --blocked-by other-project/T-0007
tlc task create "Title" --effort M -d "Details"
tlc task create "Title" --format json            # the new task as one record (id, display_id, ...)
tlc task create "Title" --dry-run --format json  # preview: kit plan (command, effects, warnings), writes nothing
```

| Flag | Values | Purpose |
|------|--------|---------|
| `--tag` | string (repeatable) | categorise |
| `--priority` | P0 P1 P2 P3 | importance |
| `--effort` | XS S M L XL | size estimate |
| `--blocked-by` | task ID (repeatable) | dependency |
| `--assigned-to` | profile/username | ownership |
| `--timeout` | `2h`, `30m` | per-task stale timeout |
| `--due` | `tomorrow`, `in 3d`, ISO | deadline |
| `--remind-at` | datetime | one-shot reminder |
| `--remind-every` | `1h`, `30m` | recurring reminder |
| `--no-auto-remind` | flag | suppress 12h auto-remind |

---

## Reminders

```bash
tlc task remind                          # upcoming + overdue
tlc task remind --check                  # exit 1 if overdue
```

---

## List / Query — Deterministic First

```bash
tlc task list                            # in_progress first, then todo
tlc task list --status todo
tlc task list --status in_progress --status todo
tlc task list --priority P0 --priority P1
tlc task list --assigned-to exo
tlc task list --mine                     # current user
tlc task list --tag feat
tlc task list --blocked                  # has a blocker set
tlc task list --blocked-by T-0041        # blocked by specific task
tlc task list --stale                    # past stale timeout
tlc task list --limit 30                 # default is 100; narrow when needed
tlc task list --counters                 # flat status counts (for monitoring)
tlc task list --all-projects             # across all registered projects
tlc task list --format json              # machine-readable
```

### ID flexibility

`46`, `0046`, `T-0046`, `@T-0046` all resolve to the same task.

---

## Inspect

```bash
tlc task show T-0046                     # full detail
tlc task show T-0046 --format json       # structured output
tlc log T-0046                           # audit trail
tlc log --all --action CLAIMED --by exo  # filtered log
```

---

## State Transitions

```
backlog → todo → in_progress → in_review → done
   ↘       ↕         ↕            ↕
     cancelled ←──  blocked ──────┘
```

Defaults: `backlog`, `todo`, `in_progress`, `in_review`, `blocked`, `done`,
`cancelled`. `done` and `cancelled` are terminal; only `reopen` leaves them.

```bash
tlc task claim   T-0046                              # todo → in_progress
tlc task unclaim T-0046                              # in_progress → todo
tlc task complete T-0046                             # in_progress → done
tlc task complete T-0046 --no-verify                 # bypass state machine (NOT --force)
tlc task claim T-0046 T-0047 --format json         # one array of task records, one per id changed
tlc task complete T-0046 --dry-run --format json  # preview: kit plan, one effect per task
tlc task update   T-0046 --status in_progress --note "reason"  # records on STATUS_CHANGED
tlc task update   T-0046 --priority P0 --note "reason"         # records on UPDATED
tlc task update   T-0046 --note "<sha> linkage"                # note alone; records on UPDATED
tlc task update   T-0046 --status in_progress --force          # force any transition
tlc task reopen   T-0046 --note "reason"             # done/cancelled → todo (--note required)
tlc task submit   T-0046                             # in_progress → in_review (needs assignee)
tlc task approve  T-0046                             # in_review → done
tlc task reject   T-0046 --reason "why"              # in_review → in_progress
tlc task block    T-0046 --reason "why"              # any open status → blocked
tlc task unblock  T-0046                             # blocked → status it came from
tlc task cancel   T-0046 --note "why"                # → cancelled (skip is an alias)
tlc task delete   T-0046 --yes --note "reason"       # --note required by default policy
```

Bypass flags (NOT interchangeable):

| Flag | Scope | Effect |
|------|-------|--------|
| `complete --no-verify` | complete only | skip state machine |
| `update --force` | update only | force status transition |
| `delete --yes` / `-y` | delete only | skip confirmation prompt |
| `--no-prompt` | batch ops | skip batch confirmation prompts |

---

## Update

```bash
# Read description first — -d REPLACES, does not append
tlc task show T-0046
tlc task update T-0046 -d "<existing content>\n\nSessions:\n- sess-xyz (exo)"

tlc task update T-0046 --title "New title"
tlc task update T-0046 --priority P0
tlc task update T-0046 --effort L
tlc task update T-0046 --assigned-to alice
tlc task update T-0046 --assigned-to -           # clear assignee
tlc task update T-0046 --add-tag refactor
tlc task update T-0046 --remove-tag feat
tlc task update T-0046 --add-blocked-by T-0041
tlc task update T-0046 --remove-blocked-by T-0041
tlc task update T-0046 --clear-blocked-by
tlc task update T-0046 --blocked "waiting on deploy"
tlc task update T-0046 --unblock
tlc task update T-0046 --timeout 4h
tlc task update T-0046 --meta owner=ana --unset-meta stale   # merge user meta
```

---

## Assign / Unassign

```bash
tlc task assign alice T-0046             # assignee FIRST, then task IDs
tlc task assign alice T-0041 T-0042      # batch assign
tlc task unassign T-0046 --note "reason" # --note required
```

### Assignee lookup order

1. Check `wsm workspace list --json` + `wsm workspace show <ws> --json`
2. Fallback: `aps profile list` + `aps profile show <profile>`
3. If still unclear: ask user — never guess

---

## Batch Operations

```bash
# Multiple explicit IDs
tlc task complete T-0041 T-0042 T-0043 --no-prompt

# Regex pattern
tlc task complete "T-00[12]\d" --no-prompt

# Glob all
tlc task claim "*" --no-prompt

# Batch update
tlc task update T-0041 T-0042 --priority P1 --no-prompt
tlc task delete T-0041 T-0042 --yes --no-prompt
```

---

## Stale Detection

```bash
tlc task stale                           # list stale tasks
tlc task stale --run-hooks               # fire hooks + record StaleFiredAt
tlc task list --stale                    # stale in standard list view
tlc config get task.stale.default_timeout
```

---

## Tracks

Tracks group tasks into work streams with lifecycle, state, and progress.

### Create & manage

```bash
tlc track create "Browser rendering" --type feature
tlc track create "Auth fix" --type bug --id auth-fix --assigned-to @me
tlc track create "Auth fix" --format json        # one record: track fields + scaffolded[] + warnings[]
tlc track create "Auth fix" --dry-run --format json   # preview: kit plan, one effect per row and scaffold file
tlc track list                                   # table: ID, Title, Type, Status, State, Progress
tlc track list --status active --type feature
tlc track list --state stale
tlc track list --all-projects                    # adds Project column
tlc track show browser-rendering                 # detail + phase breakdown
tlc track update browser-rendering --title "Browser Engine"
tlc track update browser-rendering --status completed   # validated
tlc track update browser-rendering --meta owner=ana --unset-meta stale   # merge user meta
tlc track list --meta owner=ana --meta env=prod  # user meta equals, all must match
tlc track archive browser-rendering              # completed/abandoned → archived
tlc track abandon browser-rendering              # active → abandoned
tlc track delete browser-rendering               # fails if linked tasks
tlc track summary                                # project pulse: health + counts
```

### Link tasks to tracks

```bash
tlc task create "Parse HTML" --track browser-rendering
tlc task update T-0046 --track browser-rendering # link existing
tlc task update T-0046 --track -                 # unlink
tlc task list --track browser-rendering          # filter by track
```

Auto-transition: claiming a linked task transitions pending track → active.

### Plan linkage

```bash
tlc track update browser-rendering --add-plan docs/plans/rendering.md
```

Extracts tasks from plan frontmatter `tasks:` field. Falls back to configured
`tracks.plan_extractor` command. Links plan without tasks if neither yields
results.

### Track state (computed, never stored)

| Flag | Condition |
|------|-----------|
| `stale` | pending/active, 1+ tasks, max(task.updated_at) < now − threshold |
| `unlinked` | 0 linked tasks |
| `blocked` | all non-terminal tasks have unresolved blocked_by |
| `healthy` | none of the above |

### Config

```yaml
tracks:
  stale_threshold: 48h           # default
  health:
    max_active: 3                # soft cap before overcommit warning
    min_progress_to_start: 50    # avg progress % threshold
  plan_extractor: ""             # optional external command
```

---

## Recipes

```bash
tlc recipe list                          # recipes on the search path
tlc recipe show <recipe>                 # header, vars, expanded steps
tlc recipe validate <recipe>             # parse + validate + expand
tlc recipe import <track|url>            # capture or convert into a recipe
tlc recipe runs [<recipe>[@<ver>]]       # the run ledger
tlc recipe diff <track>                  # steps vs. ledger vs. tasks
```

Materialize, then execute:

```bash
tlc track create --recipe <r> --var k=v [--task 1-3 --with-deps --for <id> --assign]
tlc task create --recipe <r> --var k=v [--track <id> --for <id>]
tlc task execute <task> --recipe <r>     # decompose a task, run its steps
tlc track execute <track> [--recipe <r> --recreate] [--agent <name>
  --with-pod --concurrency N --permissive --reclaim 30m --wait --poll 30s
  --timeout --dry-run]
tlc task approve <id> [--by --note]      # human-kind steps
tlc task reject <id> --reason "<why>"
```

A recipe is referenced by name, `name@version`, or file path. Search path:
`recipe.dir` → `.tlc/recipes` → `~/.config/tlc/recipes` → built-in (compiled
into tlc; `tlc recipe list --source builtin`).

---

## Sync

```bash
tlc sync status                          # push queue + sync state
tlc sync push                            # push to external system (GitHub etc.)
tlc sync pull                            # pull updates
```

---

## Output Formats

```bash
tlc task list --format json              # structured, machine-readable
tlc task list --format yaml
tlc task list --format csv               # header = JSON field names
tlc task list --json display_id,priority,track_id   # field selection (bare --json lists fields)
tlc task list --json display_id --jq '.[].display_id'
tlc task list --format table             # human table (default)
tlc task list --format tls               # compact TLS style
tlc task list --format summary           # status counts
```

---

## Task Completion Protocol

```bash
# 1. Read current description
tlc task show T-0046

# 2. Append session log (replaces; preserve existing content)
tlc task update T-0046 -d "<existing>\n\nSessions:\n- <session-id> (<agent>)"

# 3. Mark complete
tlc task complete T-0046
# or, if stuck in wrong state:
tlc task complete T-0046 --no-verify
```

---

## Error Handling

| Error | Cause | Fix |
|-------|-------|-----|
| `cannot transition from todo to done` | skipped claim | `tlc task claim <id>` first |
| `<from> → <to> refused: <check>: ...` | a `state_machine.guards` check failed | satisfy the named check (`--note`, `--reason`, assignee, close blockers) or `--force` |
| `--note is required` | reopen/unassign without note | add `--note "<reason>"` |
| `policy "delete-requires-note" denied: ...` (exit 4) | `tlc task delete` without `--note` | add `--note "<reason>"`; see [policies.md](policies.md) |
| `task delete requires confirmation` | missing --yes | add `--yes` |
| `task T-XXXX not found` | wrong ID or project | `tlc task list` to verify |
| `project ... is not in the global registry` | project not registered | `tlc project list`; `tlc project register <id> --db-path <db>` |
| done/cancelled immutable | terminal state | use `--force` or `reopen` first |
| `cannot delete track with linked tasks` | tasks reference this track | unlink first: `tlc task update <id> --track -` |
| `track type "X" invalid` | wrong --type value | use: feature, bug, refactor |

---

## Task Data Model (Key Fields)

| Field | Values | Notes |
|-------|--------|-------|
| `id` | `T-XXXX` | stable; auto-assigned |
| `title` | string | required |
| `status` | `backlog` `todo` `in_progress` `in_review` `blocked` `done` `cancelled` | canonical lowercase; case-insensitive on input, accepts aliases (see below) |
| `priority` | `P0` `P1` `P2` `P3` | P0 = highest; case-insensitive on input, accepts aliases (see below) |
| `effort` | `XS` `S` `M` `L` `XL` | size estimate; case-insensitive on input, accepts aliases (see below) |
| `assigned_to` | profile/username | optional |
| `blocked_by` | `[]task-id` | dependency list |
| `blocked` | string | current blocker reason |
| `tags` | `[]string` | categories |
| `description` | string | freeform; replaced by `-d` |
| `created_at` | ISO 8601 | set on create |
| `updated_at` | ISO 8601 | updated on any change |
| `stale_timeout` | duration | per-task override; inherits project default |
| `track_id` | track slug | optional; links task to track |

### Accepted forms (status / priority / effort)

All three enum fields are case-insensitive and accept aliases on
**filter** (`task list`, since story 069), **create** (`task create`,
since story 082 / PR #114), and **update** (`task update`, since
story 082 / PR #114). Source of truth: `internal/cli/fieldnorm.go`.

| Field | Canonical | Accepts (case-insensitive) |
|-------|-----------|----------------------------|
| `status` | `todo` | `open`, `to-do` |
| `status` | `in_progress` | `wip`, `inprogress`, `in-progress` |
| `status` | `in_review` | `review`, `in-review`, `inreview` |
| `status` | `done` | `complete`, `completed`, `finish`, `finished` |
| `status` | `cancelled` | `canceled`, `skipped`, `skip` |
| `priority` | `P0` | `p0`, `0`, `critical` |
| `priority` | `P1` | `p1`, `1`, `high` |
| `priority` | `P2` | `p2`, `2`, `medium`, `med` |
| `priority` | `P3` | `p3`, `3`, `low` |
| `effort` | `XS` | `xs`, `extra-small`, `extrasmall`, `xsmall`, `tiny` |
| `effort` | `S` | `s`, `small` |
| `effort` | `M` | `m`, `medium`, `med` |
| `effort` | `L` | `l`, `large` |
| `effort` | `XL` | `xl`, `extra-large`, `extralarge`, `xlarge`, `huge` |

### Clear sentinels (update path)

To clear an optional field on `task update`, pass `""` or `-` (mirrors
the existing `--assigned-to -` pattern). Shipped in PR #114:

```bash
tlc task update T-0046 --assigned-to -   # clear assignee
tlc task update T-0046 --priority ""     # clear priority
tlc task update T-0046 --priority -      # clear priority
tlc task update T-0046 --effort ""       # clear effort
tlc task update T-0046 --effort -        # clear effort
tlc task update T-0046 --track -         # unlink from track
tlc task update T-0046 --rrule -         # clear recurring reminder
```
