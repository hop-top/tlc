# TLC Configuration Specification v0.1

## Overview

This document defines the configuration system for TLC (Task Line CLI), including config file formats, hierarchy, settings, and environment variable overrides.

## Design Principles

1. **Convention over configuration**: Sensible defaults for most use cases
2. **Hierarchical**: System → User → Project → Environment variables
3. **Git-aware**: Auto-detect repository context and conventions
4. **Extensible**: Support for plugin-specific configuration
5. **Secure**: Credentials stored separately from config files

---

## Configuration Hierarchy

Configuration is loaded and merged in this order (later overrides
earlier) via `kit/config.Load` (see `internal/config/loader.go`):

1. **System defaults** (built-in)
2. **System config** (`/etc/tlc/config.yaml`)
3. **User config** (`<os user config dir>/tlc/config.yaml`)
4. **Project config** (`.tlc/config.yaml`)
5. **Environment variables** (`TLC_*`)

### Precedence Example

```yaml
# System default
output.format: table

# User config (<os user config dir>/tlc/config.yaml)
output.format: json

# Project config (.tlc/config.yaml)
output.format: yaml

# Environment variable
TLC_OUTPUT_FORMAT=table

# Final value: table (environment wins)
```

---

## Configuration File Format

### File Location

**User config** (resolved via XDG then OS-native fallback;
see [XDG Base Directory Support](#xdg-base-directory-support)):
- Linux: `~/.config/tlc/config.yaml`
- macOS: `~/Library/Application Support/tlc/config.yaml`
- Windows: `%APPDATA%\tlc\config.yaml`

**Project config**:
- `.tlc/config.yaml` (in project root)

### Format

YAML format with nested keys:

```yaml
# Project settings
project:
  id: my-app
  workspace: personal

# General settings
output:
  format: table
  color: true
  verbose: false

# Task defaults
task:
  default_status: todo

# Git integration
git:
  track: true

# External system sync
sync:
  github:
    repo: org/repo
    sync_direction: bidirectional

# Storage backend
storage:
  backend: sqlite
  db_path: .tlc/db.sqlite

# Plugins
plugins:
  directory: ~/.config/tlc/plugins
  enabled:
    - github-sync
    - jira-sync

# UI preferences
ui:
  pager: auto
  editor: $EDITOR
  date_format: "2006-01-02 15:04:05"
  timezone: local
```

---

## Configuration Schema

### `output` — Output Settings

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `format` | enum | `table` (TTY), `json` (pipe) | Output format: `table`, `json`, `yaml`, `tls`, `summary` |
| `color` | bool | `true` (TTY), `false` (pipe) | Enable colored output |
| `verbose` | bool | `false` | Verbose logging |
| `quiet` | bool | `false` | Suppress non-essential output |

**Example**:
```yaml
output:
  format: json
  color: false
  verbose: true
```

---

### `project` — Project Settings

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `id` | string | - | Unique project identifier |
| `fallback_mode` | enum | `auto` | Fallback behavior: `auto`, `detected`, `prompt` |
| `duplicate_id_strategy` | enum | `share` | Duplicate ID handling: `share`, `unique`, `prompt` |
| `workspace` | string | - | Workspace name (must match a `workspaces[].name`) |

The `workspace` field is optional. When set, TLC resolves the
named workspace from the `workspaces` list in user config and
uses its spaces for storage and sync operations.

**Example**:
```yaml
project:
  id: my-app
  fallback_mode: auto
  duplicate_id_strategy: share
  workspace: personal
```

---

### `task` — Task Defaults

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `default_status` | enum | `todo` | Initial status for new tasks (the `initial`-role status) |
| `archive_threshold` | duration | `168h` (7d) | Auto-archive `done`/`cancelled` tasks after this duration |

**Task identity is not configurable**. A task's durable identity is a
TypeID (`task_01h455vbqkfsn02nk084ksn02q`) assigned at creation. The
familiar `T-0042` is a *display alias* rendered on demand from the
per-project sequence number, never stored as the identity. The alias
shape is fixed at `T-` plus at-least-4-digit zero padding because it is
parsed back by independent readers — plan `blocked_by` refs,
cross-project `<org/project>#T-NNNN` refs, the todo.txt round trip, and
URI normalisation — each of which hardcodes that grammar.

**Examples**:
```yaml
task:
  archive_threshold: 48h          # Archive after 2 days
```

#### `task.statuses` — Custom Status Definitions

Define custom statuses replacing the 7 defaults (see
[Default statuses](#default-statuses)). Each entry is a
`StatusDefinition` with the following fields:

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `name` | string | yes | Unique status identifier (e.g. `todo`) |
| `label` | string | no | Human-readable display label |
| `description` | string | no | Short explanation of purpose |
| `is_terminal` | bool | no | Terminal state; no outbound transitions |
| `color` | string | no | ANSI/hex color for TUI/CLI output |
| `role` | enum | no | Semantic role: `backlog`, `initial`, `active`, `review`, `blocked`, `completed`, `skipped` |
| `tls_marker` | string | no | TLS bracket marker (e.g. `x`, `~`, `-`) |

Semantic roles drive shortcut commands:

- `backlog` — parked work not yet ready to start
- `initial` — landing status for new tasks; target of `tlc task unclaim`
  and `tlc task reopen`
- `active` — target of `tlc task claim`
- `review` — target of `tlc task submit`
- `blocked` — target of `tlc task block`
- `completed` — target of `tlc task complete`
- `skipped` — target of `tlc task cancel`

A role is resolved to the FIRST status declaring it, so declare each
role once. `completed` and `skipped` are separate roles because both
are terminal and `is_terminal` cannot tell "done" from "abandoned"
apart; without a distinct role the skip target is unreachable.

Code resolves statuses by role, never by name, so a custom vocabulary
that declares the roles it uses gets the same behaviour: VTODO `STATUS`,
colors, board columns and counters all follow the role.

If no status declares `skipped`, `tlc task cancel` falls back to a status
literally named `cancelled` and warns. If neither exists it refuses rather
than electing an arbitrary terminal status.

##### Default statuses

When no custom statuses are configured, TLC uses 7 defaults:

| Name | Label | Role | Terminal | TLS Marker | Color |
|------|-------|------|----------|------------|-------|
| `backlog` | Backlog | `backlog` | no | `-` | gray |
| `todo` | To Do | `initial` | no | ` ` (space) | yellow |
| `in_progress` | In Progress | `active` | no | `>` | blue |
| `in_review` | In Review | `review` | no | `?` | magenta |
| `blocked` | Blocked | `blocked` | no | `!` | red |
| `done` | Done | `completed` | yes | `x` | green |
| `cancelled` | Cancelled | `skipped` | yes | `~` | gray |

Status names are stored lowercase. New tasks land in `todo`.

#### `task.tags` — Tag Policy and Vocabulary

Controls whether a tag has to be in a vocabulary before it can be
written to a task.

| Field | Type | Default | Description |
|-------|------|---------|-------------|
| `policy` | enum | `open` | `open` accepts any tag; `closed` accepts only tags the vocabulary admits |
| `allowed` | list | — | Project-specific tags a `closed` policy admits, in addition to the generated axes |

`open` is the default and preserves the historical behaviour: any tag
may be created on use. A config that says nothing about tags behaves
exactly as it did before this key existed.

Under `closed`, the axes TLC already generates are admitted **by
construction** and do not need restating in `allowed`:

- `type:*` — one per Conventional Commits type, plus `type:breaking`
- `priority:*` — from `task.priorities` (the built-in `P0`–`P3` are
  admitted under both their own names and the `critical`/`high`/
  `medium`/`low` aliases the sync plugins put on the wire)
- `effort:*` — from `task.efforts`
- `status:*` — from `task.statuses`, plus `status:blocked`

So `allowed` says only what is specific to the project. An entry ending
in `:*` opens a whole dimension — `domain:*` admits `domain:storage` and
any other `domain:` tag — which is what makes an open-ended axis usable
without abandoning the guarantee elsewhere. That is the only wildcard
shape accepted: it is anchored to a dimension prefix, so it can widen a
namespace but never widen to everything.

Enforcement covers every write path — `task create --tag`,
`task update --add-tag`, `tlc tag <id> <tag…>`, the `serve` HTTP routes,
the plan importer and the inbox. The two paths that read `todo.txt`
(startup ingest and `doctor --fix`) drop disallowed tags and keep the
task rather than failing, because they run on the happy path of ordinary
read commands.

A rejection names the offending tag and the whole allowed set, and
`task create --help` / `task update --help` advertise the vocabulary when
the policy is closed.

```yaml
task:
  tags:
    policy: closed
    allowed:
      - storage
      - cli
      - domain:*
```

#### `task.state_machine` — Transition Rules and Guards

`task.state_machine.rules` maps each status to the statuses it may move
to. Unlisted transitions are rejected unless `--force` is passed. The
only exit from a terminal status is `tlc task reopen`, which requires a
note, writes an audit entry and lands on the `initial` status.

Default rules:

```yaml
task:
  state_machine:
    rules:
      backlog:     [todo, cancelled]
      todo:        [backlog, in_progress, blocked, cancelled]
      in_progress: [todo, in_review, blocked, done, cancelled]
      in_review:   [in_progress, done, blocked, cancelled]
      blocked:     [todo, in_progress, in_review, cancelled]
```

##### `task.state_machine.guards` — Transition Guards

A guard adds conditions a permitted move must meet. It applies to every
transition matching its `from` and `to`; at least one of the two is set.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `from` | string | no | Source status name; omitted matches any source |
| `to` | string | no | Target status name; omitted matches any target |
| `require` | list | yes | Named checks; all must pass |

Checks (a fixed, named set; unknown names are rejected):

| Check | Passes when |
|-------|-------------|
| `note` | the transition carries a non-empty note |
| `reason` | the transition carries a non-empty reason (block reason) |
| `assignee` | the task has an assignee after the transition |
| `blockers_clear` | every `blocked_by` task is terminal |

Default guards:

```yaml
task:
  state_machine:
    guards:
      - to: blocked
        require: [reason]
      - to: cancelled
        require: [note]
      - to: done
        require: [blockers_clear]
      - from: in_progress
        to: in_review
        require: [assignee]
```

A failed guard refuses the move with an error naming the transition, the
guard and the failed check:

```
in_progress → done refused: blockers_clear: T-0012 is still open
```

`--force` bypasses rules and guards; the audit entry records that the
move was forced. Config validation rejects unknown checks, guards that
name undeclared statuses, and guards with neither `from` nor `to`.

Guards are also valid in a per-tag
`task.workflows.<tag>.state_machine.guards`. A per-tag guard list
replaces the default list for tasks carrying that tag; it does not
merge with it.

##### Blocked

`blocked` is a status. Entering it records the status the task came
from, with the block reason. `tlc task unblock` returns the task to that
status, falling back to the `initial` status when the recorded one is no
longer allowed.

#### `task.workflows` — Per-Tag Workflow Overrides

Override statuses and rules for tasks matching specific tags.
Each entry under `task.workflows` is keyed by tag name and
contains its own `statuses` and `state_machine` blocks.

**Full Custom Statuses Example**:

```yaml
task:
  default_status: OPEN
  statuses:
    - name: OPEN
      label: Open
      role: initial
      tls_marker: " "
      color: "#888888"
    - name: ACTIVE
      label: Active
      role: active
      tls_marker: "~"
      color: "#00AAFF"
    - name: REVIEW
      label: In Review
      role: review
      tls_marker: "r"
      color: "#FFAA00"
    - name: MERGED
      label: Merged
      role: completed
      is_terminal: true
      tls_marker: "x"
      color: "#00FF00"
    - name: WONTFIX
      label: Won't Fix
      role: skipped
      is_terminal: true
      tls_marker: "-"
      color: "#FF0000"

  state_machine:
    rules:
      OPEN: [ACTIVE, WONTFIX]
      ACTIVE: [REVIEW]
      REVIEW: [MERGED, ACTIVE]
    guards:
      - to: WONTFIX
        require: [note]

  workflows:
    hotfix:
      statuses:
        - name: OPEN
          role: initial
          tls_marker: " "
        - name: ACTIVE
          role: active
          tls_marker: "~"
        - name: MERGED
          role: completed
          is_terminal: true
          tls_marker: "x"
      state_machine:
        rules:
          OPEN: [ACTIVE]
          ACTIVE: [MERGED]
```

#### `task.stale` — Staleness Detection

Controls how long a task can be idle before it is considered stale, and
which shell hooks to fire when the threshold is crossed.

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `default_timeout` | duration | `6h` | Project-wide stale threshold; applies to tasks without a per-task `stale_timeout` |
| `hooks` | list | `[]` | Shell commands run when a task crosses the stale threshold |

Each entry in `hooks` has a single `command` field — a shell command that
supports Go `text/template` expansion with the following variables:

| Variable | Type | Description |
|----------|------|-------------|
| `{{.ID}}` | string | Task ID (e.g. `T-0042`) |
| `{{.Title}}` | string | Task title |
| `{{.AssignedTo}}` | string | Assignee profile name |
| `{{.UpdatedAt}}` | time.Time | Last updated timestamp |
| `{{.Timeout}}` | duration | Effective stale threshold |
| `{{.StaleSince}}` | duration | How long the task has been stale |

Hook failures are non-fatal; all hooks run regardless of individual errors.

**Example**:

```yaml
task:
  stale:
    default_timeout: 8h
    hooks:
      - command: 'echo "Task {{.ID}} ({{.Title}}) is stale since {{.StaleSince}}"'
      - command: 'tlc task update {{.ID}} --tag stale'
```

---

### `git` — Git Integration

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `track` | bool | `false` | Track the `.tlc` directory in git |

**Example**:
```yaml
git:
  track: true
```

tlc neither names branches nor writes commit messages, so it has no
branch, commit, or worktree settings. Earlier drafts of this spec
documented `git.branch.*`, `git.commit.*` and `git.worktree.*`; no
release ever read them.

---

### `sync` — External System Sync

Sync runs when a sync command is invoked. There is no polling loop, no
batching setting, and no configured conflict default: `tlc sync pull`
takes its conflict strategy from `--strategy` (`remote-wins`,
`local-wins`, `last-write-wins`, `manual`).

#### `sync.github` — GitHub Integration

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `repo` | string | - | Repository (org/repo) |
| `sync_direction` | enum | - | Sync mode: `pull`, `push`, `bidirectional` |
| `use_gh_auth` | bool | `false` | Set by tlc when a `GITHUB_TOKEN` is detected |

Both `repo` and `sync_direction` are normally written by tlc itself the
first time a sync command runs in a GitHub checkout, rather than typed by
hand. An unrecognised `sync_direction` is rejected at config validation.

**Sync Directions**:
- `pull` — Only pull from GitHub (read-only)
- `push` — Only push to GitHub (write-only)
- `bidirectional` — Two-way sync

**Example**:
```yaml
sync:
  github:
    repo: myorg/myrepo
    sync_direction: bidirectional
```

#### Other providers

Jira, Linear, GitLab, Gitea, Bitbucket, Azure DevOps and vTodo are sync
**plugins**. Each is configured through its own plugin settings and
environment (for example `JIRA_EMAIL` / `JIRA_TOKEN`), not through
`sync.*` keys in this file. Earlier drafts of this spec documented
`sync.jira.*` and `sync.linear.*` blocks; no release ever read them.

---

### `storage` — Storage Backend

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `backend` | enum | `sqlite` | Storage backend: `sqlite`, `local` |
| `db_path` | path | `.tlc/db.sqlite` | Database file path; relative paths in a project config resolve against the project root (see `config-discovery.md`) |

`postgres` is still accepted by config validation but is not
implemented; there is no connection-string key to go with it.

**Two databases**: TLC maintains two distinct SQLite files:
- **Project DB** — `.tlc/db.sqlite` (or `.hop/tlc/db.sqlite` in hop mode); stores tasks,
  logs, recipe runs, sequences for a single project.
- **Global DB** — user-level data dir (`<XDG_DATA_HOME>/tlc/db.sqlite`); stores the
  `projects` registry tracking all known projects across clones/worktrees. Created
  automatically on first `tlc init`.

The `storage.db_path` config key refers to the project DB only.

**Example (SQLite)**:
```yaml
storage:
  backend: sqlite
  db_path: .tlc/tasks.db
```

---

### Project Registry (`projects` table)

Stored in the **Global DB**; added in schema migration v2. Current schema version: **v4**.

```sql
CREATE TABLE projects (
    project_id    TEXT PRIMARY KEY,
    db_path       TEXT NOT NULL,
    space_uri     TEXT,
    label         TEXT,
    registered_at TEXT NOT NULL,
    last_seen_at  TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'active'
);
CREATE INDEX idx_projects_space_uri ON projects(space_uri);
CREATE INDEX idx_projects_status    ON projects(status);
```

| Column | Description |
|--------|-------------|
| `project_id` | Unique identifier; from git remote (`owner/repo`) or dir name |
| `db_path` | Absolute path to project's local SQLite DB |
| `space_uri` | Workspace org path; inferred from `$HOME/.w/<org>` layout; empty if CWD |
|             | is not under `$HOME/.w/` |
| `label` | Short name; last `/`-segment of `project_id` |
| `registered_at` | ISO-8601 timestamp of first registration |
| `last_seen_at` | ISO-8601 timestamp of last access or path update |
| `status` | Project state; default `active` |

**Schema migration history**:

| Version | Change |
|---------|--------|
| v1 | Initial schema: `tasks`, `task_logs`, `flow_runs`, `task_sequences` |
| v2 | Added `projects` registry table + indexes |
| v3 | Added `effort TEXT NOT NULL DEFAULT ''` to `tasks` |
| v4 | Added `priority TEXT NOT NULL DEFAULT ''` to `tasks` |

See `internal/storage/migrations.go` for authoritative DDL.

---

### `plugins` — Plugin System

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `directory` | path | `~/.config/tlc/plugins` | Plugin directory |
| `enabled` | string[] | `[]` | List of enabled plugins |
| `auto_discover` | bool | `true` | Auto-discover plugins in directory |

**Example**:
```yaml
plugins:
  directory: ~/.config/tlc/plugins
  auto_discover: true
  enabled:
    - github-sync
    - slack-notify
    - custom-executor
```

Plugin-specific settings:
```yaml
plugins:
  slack-notify:
    webhook_url: https://hooks.slack.com/...
    channel: "#dev"
    notify_on:
      - TASK_COMPLETED
      - FLOW_FAILED
```

---

### `ui` — UI Preferences

| Key | Type | Default | Description |
|-----|------|---------|-------------|
| `timezone` | string | `local` | Timezone: `local`, `UTC`, or IANA name |
| `table_style` | enum | `unicode` | Table border: `unicode`, `rounded`, `thick`, `double`, `ascii`, `none` |
| `theme` | enum | `neon` | Color theme: `neon`, `dark`, `bauhaus` |

Both keys style output only. An unrecognised value warns and is ignored
rather than aborting the command.

Styled table rendering activates on terminals only. When output is piped
or redirected, tables render as plain columns and `table_style` has no
visible effect.

**Table Styles**:
```
unicode:  ┌───┬───┐
          │ A │ B │
          ├───┼───┤

rounded:  ╭───┬───╮
          │ A │ B │
          ├───┼───┤

ascii:    +---+---+
          | A | B |
          +---+---+

none:     (no border; theme colors retained)
```

**Example**:
```yaml
ui:
  timezone: America/New_York
  table_style: unicode
  theme: neon
```

---

### `workspaces` — Workspace Definitions

A workspace groups one or more **spaces** (storage locations).
Defined in user config; referenced by project config via
`project.workspace`.

#### `WorkspaceConfig` Fields

| Key | Type | Required | Description |
|-----|------|----------|-------------|
| `name` | string | yes | Unique workspace identifier |
| `wsm_id` | string | no | External workspace-manager ID |
| `spaces` | SpaceConfig[] | yes | List of space definitions |
| `default` | bool | no | Mark as default workspace (at most one) |

#### `SpaceConfig` Fields

| Key | Type | Required | Description |
|-----|------|----------|-------------|
| `uri` | string | yes | Space location (path or URI) |
| `adapter` | string | no | Storage adapter name; inferred from URI when omitted |
| `label` | string | no | Human-readable label |
| `options` | map[string]string | no | Adapter-specific key-value options |

**Adapter inference** (`InferAdapterFromURI`):

| URI pattern | Inferred adapter |
|-------------|-----------------|
| Bare path (`/home/user/data`) | `filesystem` |
| `file://` scheme | `filesystem` |
| Unknown/other scheme | *(empty -- must be set explicitly)* |

Known adapters: `filesystem`. Unknown adapter names produce a
warning at load time but do not fail validation.

**Validation rules**:
- Workspace `name` must not be empty or whitespace-only
- Space `uri` must not be empty or whitespace-only
- Workspace names must be unique across the list
- At most one workspace may have `default: true`
- When no workspace is marked default, the first entry is used

**Example -- single workspace**:
```yaml
workspaces:
  - name: personal
    default: true
    spaces:
      - uri: ~/Documents/tlc-data
        label: local docs
      - uri: file:///mnt/backup/tlc
        label: backup
        options:
          read_only: "true"
```

**Example -- multi-workspace**:
```yaml
workspaces:
  - name: work
    wsm_id: ws_abc123
    default: true
    spaces:
      - uri: ~/work/tasks
        adapter: filesystem
        label: primary
      - uri: /shared/team/tasks
        label: team shared

  - name: personal
    spaces:
      - uri: ~/personal/tasks
        label: home projects
```

Bind a project to a workspace in `.tlc/config.yaml`:
```yaml
project:
  workspace: work
```

---

## XDG Base Directory Support

TLC honours XDG Base Directory environment variables with
OS-native fallbacks when unset. Each directory function checks
the corresponding XDG variable first; if empty, it falls back
to platform-conventional paths.

### Directory Resolution

| Purpose | XDG variable | macOS fallback | Linux fallback |
|---------|-------------|----------------|----------------|
| Config | `XDG_CONFIG_HOME` | `~/Library/Application Support/tlc` | `~/.config/tlc` |
| Data | `XDG_DATA_HOME` | `~/Library/Application Support/tlc` | `~/.local/share/tlc` |
| Cache | `XDG_CACHE_HOME` | `~/Library/Caches/tlc` | `~/.cache/tlc` |
| State | `XDG_STATE_HOME` | `~/Library/Application Support/tlc/state` | `~/.local/state/tlc` |

**Windows fallbacks** (when XDG variable unset):

| Purpose | Windows path |
|---------|-------------|
| Config | `%APPDATA%\tlc` |
| Data | `%LOCALAPPDATA%\tlc` |
| Cache | `%LOCALAPPDATA%\tlc\cache` |
| State | `%LOCALAPPDATA%\tlc\state` |

When an XDG variable **is** set, TLC appends `/tlc` to its
value regardless of OS. For example:

```bash
export XDG_CONFIG_HOME=$HOME/.myconfig
# Config dir becomes: $HOME/.myconfig/tlc
# Config file:        $HOME/.myconfig/tlc/config.yaml
```

### Directory Purposes

- **Config** -- configuration files (`config.yaml`)
- **Data** -- persistent application data
- **Cache** -- regenerable cached data (created on demand
  with `0750` permissions)
- **State** -- runtime state that persists across restarts
  but is not configuration (created on demand with `0750`
  permissions)

---

## Environment Variables

Environment variables override all config file settings.

### Naming Convention

```
TLC_<SECTION>_<KEY>=value
```

Nested keys use underscores:
```
TLC_SYNC_GITHUB_REPO=org/repo
TLC_TASK_STALE_DEFAULT_TIMEOUT=6h
```

### Common Variables

| Variable | Equivalent Config | Example |
|----------|-------------------|---------|
| `TLC_CONFIG` | Config file path | `/custom/config.yaml` |
| `TLC_OUTPUT_FORMAT` | `output.format` | `json` |
| `TLC_NO_COLOR` | `output.color=false` | `1` |
| `TLC_VERBOSE` | `output.verbose` | `true` |
| `TLC_TASK_DEFAULT_STATUS` | `task.default_status` | `IN_PROGRESS` |
| `TLC_GIT_TRACK` | `git.track` | `true` |
| `TLC_SYNC_GITHUB_REPO` | `sync.github.repo` | `org/repo` |
| `TLC_UI_TIMEZONE` | `ui.timezone` | `UTC` |
| `TLC_STORAGE_BACKEND` | `storage.backend` | `sqlite` |

### Credential Variables

| Variable | Description |
|----------|-------------|
| `GITHUB_TOKEN` | GitHub personal access token |
| `JIRA_TOKEN` | Jira API token |
| `JIRA_EMAIL` | Jira account email |
| `LINEAR_API_KEY` | Linear API key |

**Note**: Credentials are NOT stored in config files. Use environment variables or system keychain (see tlc-auth-spec-0.1.md).

---

## Auto-Detection

TLC automatically detects context when config is missing:

### Repository Detection

```bash
# Detects Git repo
cd /path/to/repo
tlc init
# Creates: /path/to/repo/.tlc/config.yaml
```

Project ID fallback chain (first non-empty wins):
1. `git remote get-url origin` — parses `owner/repo` from GitHub/GitLab/Bitbucket URLs
2. `git rev-parse --show-toplevel` — uses repo root basename
3. Ancestor `.git` walk — uses first `.git`-bearing ancestor's basename
4. Falls back to `"unknown"` if all fail

### Project Type Detection

```yaml
# Detects Go binary project (go.mod exists)
task:
  default_status: TODO

# Auto-suggests domain labels for Go projects
# (see github-label-convention-0.1.md)
```

### Output Format Detection

```bash
# TTY detected
tlc task list
# Uses: output.format = table

# Pipe detected
tlc task list | jq
# Uses: output.format = json
```

---

## Configuration Commands

See `tlc config --help` for the full command reference.

### Get Configuration

```bash
# Get single value
tlc config get output.format

# Get nested value
tlc config get sync.github.repo
```

### Set Configuration

```bash
# Set project-level
tlc config set output.format json

# Set user-level
tlc config set --global ui.theme dark

# Set nested value
tlc config set sync.github.repo myorg/myrepo
```

### List Configuration

```bash
# Show all config (merged)
tlc config list

# Show user config only
tlc config list --global

# Show project config only
tlc config list --project

# JSON output
tlc config list --format json
```

### Edit Configuration

```bash
# Edit project config in $EDITOR
tlc config edit

# Edit user config
tlc config edit --global
```

---

## Validation

### Schema Validation

TLC validates config on load:

```yaml
# Invalid: bad enum value
output:
  format: xml  # Error: format must be table|json|yaml|tls|summary

# Invalid: bad type
tracks:
  stale_threshold: "not-a-duration"  # Error: must be duration (e.g., 48h)

# Invalid: value outside the enum
sync:
  github:
    sync_direction: sideways  # Error: must be pull, push, or bidirectional
```

### Validation Command

```bash
tlc config validate

# Output
✓ Config valid
  - User config: valid
  - Project config: valid
  - Merged config: valid

# Or with errors
✗ Config invalid
  - sync.github.repo: required when enabled=true
  - task.default_status: not among defined statuses
```

---

## Migration

When upgrading TLC versions, config may need migration.

### Version Detection

```yaml
# Config file header
version: 0.1

# Settings...
```

### Migration Command

```bash
# Check if migration needed
tlc config migrate --dry-run

# Output
Config version: 0.1
TLC version: 0.2
Migration required:
  - Rename: task.stale_timeout → task.stale.default_timeout
  - Add: tracks.stale_threshold (default: 48h)

# Perform migration
tlc config migrate

# Output
✓ Migrated to version 0.2
  - Renamed 1 key
  - Added 1 default
  - Backed up to .tlc/config.yaml.backup
```

---

## Examples

### Minimal Config (Defaults)

```yaml
version: 0.1

# Everything else uses built-in defaults
```

### Local-Only Development

```yaml
version: 0.1

output:
  format: table
  color: true

task:
  default_status: TODO

git:
  track: false

storage:
  backend: sqlite
  db_path: .tlc/db.sqlite
```

### GitHub-Synced Team Project

```yaml
version: 0.1

output:
  format: json

task:
  default_status: TODO

git:
  track: true

sync:
  github:
    repo: myorg/myrepo
    sync_direction: bidirectional

storage:
  backend: sqlite
  db_path: .tlc/db.sqlite

ui:
  timezone: UTC
  theme: dark
```

---

## Security Considerations

### Credential Storage

**DO NOT** store credentials in config files:

```yaml
# ❌ WRONG - Never do this
sync:
  github:
    token: ghp_xxxxxxxxxxxxx  # NEVER store tokens in config!
```

**✅ CORRECT** — Use environment variables or system keychain:

```bash
# Option 1: Environment variable
export GITHUB_TOKEN=ghp_xxxxxxxxxxxxx
tlc sync pull github

# Option 2: System keychain (via tlc auth)
tlc auth login github
# Stores token in OS keychain (macOS Keychain, Windows Credential Manager, etc.)
```

### File Permissions

Config files should have restrictive permissions:

```bash
# Recommended permissions
chmod 600 ~/.config/tlc/config.yaml
chmod 700 ~/.config/tlc/
```

### Sensitive Data

Mark sensitive config keys (plugins may add):

```yaml
plugins:
  custom-plugin:
    api_key: "${CUSTOM_API_KEY}"  # Use env var reference
```

---

## Per-command defaults

Any `* list` command flag can be pre-set via config, so you can
change the default behaviour without repeating CLI flags every run.

### Resolution ladder

For every flag on a `list` command, the runtime resolves the effective
value in this order (first match wins; explicit CLI flags always take
priority over all config layers):

1. Explicit CLI flag (`--columns`, `--status`, `--limit`, `--sort-by`, …)
2. `<domain>.list.<flag>` — domain-scoped default (e.g. `task.list.columns`)
3. `defaults.list.<flag>` — cross-command fallback
4. Built-in default (compiled-in value)

The `track` command maps to the `tracks` config namespace
(not `track`). So `tracks.list.columns` controls `tlc track list --columns`.

### Typed schema

```go
type ListDefaults struct {
    Columns []string `yaml:"columns,omitempty"`
    Status  []string `yaml:"status,omitempty"`
    Limit   int      `yaml:"limit,omitempty"`
    SortBy  string   `yaml:"sort-by,omitempty"`
}
```

All fields are optional. Absence means "use the built-in default".

### Column vocabulary

**task list** — available keys:

| Key        | Description                        |
|------------|------------------------------------|
| `id`       | Task ID                            |
| `title`    | Task title                         |
| `status`   | Task status                        |
| `priority` | Priority label                     |
| `assigned` | Assigned-to handle                 |
| `track`    | Track ID the task belongs to       |
| `effort`   | Effort estimate                    |
| `due`      | Due date                           |
| `stale`    | Staleness indicator                |
| `blocked`  | Blocked indicator                  |

**track list** — available keys:

| Key        | Description                        |
|------------|------------------------------------|
| `id`       | Track ID                           |
| `project`  | Project the track belongs to       |
| `title`    | Track title                        |
| `type`     | Track type                         |
| `status`   | Track status                       |
| `state`    | Track state                        |
| `progress` | Progress percentage                |
| `assignee` | Assigned-to handle                 |

### Status-column pruning

When `--status` is provided (explicitly or via config), the `status`
column is automatically dropped from the rendered table — it adds no
information when every row has the same value.

### Example

```yaml
task:
  list:
    columns: [id, title, status, assigned, due]
    status: [TODO]
    limit: 50
tracks:
  list:
    columns: [id, title, type, status, progress]
defaults:
  list:
    columns: [id, title, status]   # fallback for any `* list`
```

---

## References

- [tlc-auth-spec-0.1.md](tlc-auth-spec-0.1.md) — Authentication (to be created)
- [tlc-plugin-spec-0.1.md](tlc-plugin-spec-0.1.md) — Plugin system (to be created)
- [sync-architecture-0.1.md](sync-architecture-0.1.md) — Sync architecture
- [git-worktree-convention-0.1.md](git-worktree-convention-0.1.md) — Worktree conventions

---

**Version**: 0.1
**Last Updated**: 2026-03-28
**Status**: Normative
