# Project Detection in TLC

TLC automatically detects projects using a fallback strategy when no explicit configuration is found. This makes working with multiple clones of the same repository seamless.

## How Project Detection Works

When you run any TLC command, the system follows this detection order:

1. **Explicit Config**: Check for `.tlc/config.yaml` in the current directory or parent
   directories
2. **Git Remote Fallback**: If no config is found, attempt to detect from git remote URL
3. **Git Toplevel Fallback**: If no usable remote, use `git rev-parse --show-toplevel`
   basename
4. **Directory Fallback**: Walk ancestors looking for `.git`; use that dir's basename

## Fallback Modes

You can configure how TLC handles projects when no explicit configuration is present:

### Auto Mode (default)

Automatically creates a `.tlc/config.yaml` file on first use.

```bash
tlc init --fallback-mode auto
```

Behavior:
- Detects project from git remote
- Creates `.tlc/config.yaml` automatically
- Shows a log message: `Detected project from git remote, created .tlc/config.yaml`

### Detected Mode

Uses inferred project ID without creating a config file.

```bash
tlc init --fallback-mode detected
```

Behavior:
- Detects project from git remote
- Does NOT create a config file
- Project ID is inferred on each command
- Useful for ephemeral clones or CI/CD environments

### Prompt Mode

Interactively asks the user how to proceed on first use.

```bash
tlc init --fallback-mode prompt
```

Behavior:
- Detects project from git remote
- Shows interactive prompt:
  ```
  Detected project 'org/repo' from git remote
  How should TLC handle project detection?

  > Create config file (recommended)
    Use detected mode without config
  ```

## Project ID Fallback Chain

`DetectProjectID()` in `internal/core/project.go` resolves in order; first non-empty wins:

1. **Git Remote** (`DetectFromGitRemote`) — runs `git remote get-url origin`; parses
   `owner/repo` from GitHub, GitLab, or Bitbucket URLs (SSH and HTTPS both supported);
   strips `.git` suffix.
2. **Git Toplevel** (`detectFromGitToplevel`) — runs `git rev-parse --show-toplevel`;
   uses `filepath.Base` of the result.
3. **Directory Walk** (`detectFromDirectory`) — walks ancestors from cwd looking for a
   `.git` entry; returns `filepath.Base` of the first match.
4. **Unknown** — returns `"unknown"` if all three fail.

## Git Remote Detection

TLC supports automatic project ID detection from the following git hosts:

- **GitHub**: `github.com/user/repo` → `user/repo`
- **GitLab**: `gitlab.com/user/repo` → `user/repo`
- **Bitbucket**: `bitbucket.org/user/repo` → `user/repo`

Both HTTPS (`https://github.com/…`) and SSH (`git@github.com:…`) remotes are supported.
The detection uses the `origin` remote by default.

## Config File Merging

TLC automatically merges configurations from parent directories:

```
/repo/
  .tlc/config.yaml        ← Project-specific config
  feature-branch/
    .tlc/config.yaml      ← Overrides parent
    current-dir/           ← Working here
```

Config files are merged from root-most to closest, with closer files taking precedence.

## Configuration Reference

Project detection settings in `.tlc/config.yaml`:

```yaml
project:
  id: "user/my-repo"              # Project identifier (auto-detected from git remote)
  fallback_mode: "auto"            # auto, detected, or prompt
  duplicate_id_strategy: "share"     # share, unique, or prompt (for clones)
```

### `project.id`

The unique identifier for your project. Automatically detected from git remote URL, but can be manually set.

### `project.fallback_mode`

Determines behavior when no explicit project config is found:

- `auto` (default): Automatically create config file on first use
- `detected`: Use inferred ID without creating config file
- `prompt`: Ask user interactively

### `project.duplicate_id_strategy`

Determines how to handle duplicate project IDs when running `tlc init` in a clone:

- `share` (default): Use the same project ID (tasks are shared across clones)
- `unique`: Generate a unique project ID (tasks are isolated)
- `prompt`: Ask user interactively

See [Multi-Clone Setup](multi-clone-setup.md) for more details.

## Entry Point Detection

TLC operates in two modes depending on how it was invoked: **standalone**
or **hop**. Mode determines config directory layout and validation.

### Detection Order

`DetectMode()` in `internal/config/mode.go` resolves mode as follows:

1. **`TLC_MODE` env var** -- if set to `hop` or `standalone`, returns
   immediately (case-insensitive)
2. **CWD path contains `.hop/` segment** -- any path component literally
   named `.hop` triggers hop mode
3. **Ancestor directory has a hop config** -- walks from cwd to
   filesystem root; if any ancestor contains `.hop/tlc/` (directory) or
   `.hop/tlc.yaml` (file), returns hop mode. A bare `.hop/` without
   either (what repair tooling leaves behind) does not count.
4. **Default** -- standalone

`tlc init` scaffolds into the directory this rule selects: `.tlc/`
unless a hop config already exists. It refuses (exit 4) when a local
config already exists at the target in either layout, unless `--force`.

### Config Paths per Mode

| Mode         | `LocalConfigDir` | `LocalConfigFile` |
|:-------------|:-----------------|:------------------|
| `standalone` | `.tlc`           | `.tlc.yaml`       |
| `hop`        | `.hop/tlc`       | `.hop/tlc.yaml`   |

### `ValidateLocalConfig` Behavior

Walks from `startDir` (or cwd) upward, checking each ancestor for:
- the mode's config directory (`LocalConfigDir`), OR
- the mode's flat config file (`LocalConfigFile`)

If neither is found:
- **Hop mode** -- returns an error (`"hop mode detected but no
  .hop/tlc or .hop/tlc.yaml found..."`)
- **Standalone mode** -- returns `nil` (user/system config may still
  apply)

## Project Reconnection on Init

When `tlc init` runs, it registers or reconnects the project in the
global `projects` table. See `internal/cli/init.go`.

`tlc init --dry-run` prints what this would do (config path, project id,
database, `.gitignore` changes, registry registration or reconnect) and
writes nothing; it never prompts, taking the non-interactive answer for the
duplicate-id and `.gitignore` questions.

### Flow

1. Detect project ID from git remote (`core.DetectProjectID()`)
2. Open the project's task database and the global registry
   (see Global Registry)
3. Look up `finalProjectID` in the registry via `LookupProject()`
4. **Existing project found** -- reconnect: call
   `UpdateProjectPath()` on the registry to update `db_path` to the resolved database
   (see Inferred Fields). Logs `"Reconnected to existing project"` with
   original `registered_at` date.
5. **No existing project** -- register: call `RegisterProject()` on the registry
   with inferred `space_uri`, `label`, and the resolved `db_path`. Logs
   `"Registered new project"`.

### Inferred Fields

- **`db_path`** (`chooseInitDBPath`, `resolvedInitDBPath`) — the database the project
  keeps its tasks in, written to `storage.db_path` and recorded in the registry row:
  `--db-path` when given; else, with `--global`/`-g`, the global database (the registry's
  own); else the `storage.db_path` of `--from-export` (relative, inside the project); else
  the project's own `<config dir>/db.sqlite`. `--global` with `--db-path` is a usage error
  (exit 2). A relative path is made absolute against the directory init ran in for the row.
  Init creates the database file when it does not exist yet and fails when it cannot,
  leaving no config dir, registry row or database this run created. An export-supplied path may not contain URI syntax (`?`, `#`, `%`,
  `file:`) or control characters, and may not reach outside the project through a symbolic
  link. `<config dir>/.gitignore` lists `tasks/`, `*.sqlite`, `*.sqlite-wal`, `*.sqlite-shm`,
  `*.sqlite-journal` and `.dbs/`.
- **`space_uri`** (`inferSpaceURI`) — space-inference logic:
  1. Resolve `$HOME/.w/` (symlinks expanded).
  2. Compute `filepath.Rel($HOME/.w/, cwd)`.
  3. If cwd is not under `$HOME/.w/`, return `""`.
  4. Split relative path on `filepath.Separator`; take first segment as org name.
  5. Return `$HOME/.w/<org>` (unexpanded, using `$HOME` literal path).
  - Example: cwd `$HOME/.w/ideacrafterslabs/tlc/hops/main` →
    `space_uri = $HOME/.w/ideacrafterslabs`
- **`label`** (`inferLabel`) — last `/`-delimited segment of project ID; e.g.
  `org/repo` → `repo`.

## Global Projects Table

Added in schema **migration v2** (`internal/storage/migrations.go`).
Tracks all known projects across clones/worktrees. Current schema version: **v4**
(v3 added `effort` column to `tasks`; v4 added `priority` column to `tasks`).

### Schema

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
```

### Columns

| Column          | Description                                      |
|:----------------|:-------------------------------------------------|
| `project_id`    | Unique project identifier (from git remote)      |
| `db_path`       | Absolute path to project's local SQLite DB       |
| `space_uri`     | Workspace org path (inferred from `$HOME/.w/`)   |
| `label`         | Short name (last segment of project ID)          |
| `registered_at` | Timestamp of first registration                  |
| `last_seen_at`  | Timestamp of last access/update                  |
| `status`        | Project state; default `active`                  |

### Indexes

- `idx_projects_space_uri` -- on `space_uri`
- `idx_projects_status` -- on `status`

## Common Scenarios

### Working in a Clone Without Config

```bash
cd ~/repo-clone/  # No .tlc directory here
tlc task list       # Automatically detects project from git remote
```

Result: Project ID is detected from git remote, tasks are filtered accordingly.

### Different Fallback Modes for Different Environments

Local development (auto-create config):
```bash
# ~/.tlc/config.yaml
project:
  fallback_mode: auto
```

CI/CD (no config files):
```bash
# .github/workflows/ci.yml
env:
  TLC_PROJECT_FALLBACK_MODE: detected
```

Ephemeral test environments:
```bash
tlc init --fallback-mode prompt
```

## Troubleshooting

### Project Not Detected

If TLC reports "Not in a project":

1. Check that you're in a git repository: `git status`
2. Verify you have a remote configured: `git remote -v`
3. Check the remote URL is supported (GitHub, GitLab, or Bitbucket)

### Wrong Project Detected

If TLC detects the wrong project:

1. Explicitly set the project ID in your config:
   ```yaml
   project:
     id: "my-custom-project-id"
   ```
2. Or use environment variable: `TLC_PROJECT_ID=my-custom-project-id tlc task list`

### Config Not Created in Auto Mode

If auto mode doesn't create a config file:

1. Check write permissions in current directory
2. Verify TLC has access to create `.tlc` directory
3. Check logs for error messages: `tlc task list --verbose`

## Global Registry

The `projects` table lives in one global database per user, whatever `storage.db_path` a
project uses for its tasks: `TLC_STORAGE_DB_PATH`, else `storage.db_path` in the user-level
config, else `<data dir>/db.sqlite`. A project with an in-repo database holds tasks only.
Cross-project resolution, `tlc project ...`, `tlc init` and `-C <project>` all use that
registry.

A task database written before this may still hold `projects` rows. They are not read and not
merged. When a command opens the registry from such a project it warns on stderr, naming the
rows the registry lacks and the rows it records with another database; reconcile them with
`tlc project repair --adopt-local` (below) or by hand with `tlc project list`,
`tlc project register` and `tlc project update`.

## Registry Maintenance

Rows in the `projects` table are managed with `tlc project` subcommands; none of them
touches a project's tasks or database file.

```bash
tlc project register org/repo --db-path /abs/db.sqlite [--space-uri URI] [--label L]
tlc project update org/repo --db-path /abs/db.sqlite     # re-point; unset flags keep stored values
tlc project rm org/repo --yes                            # delete the row only
tlc project repair                                       # report rows pointing at the wrong database
tlc project repair --yes                                 # re-point the mismatched rows
```

All accept `--dry-run` and `--format json|yaml`. Exit codes: 3 for an unregistered project,
4 when `register` finds the id already registered.

`project repair` checks, for every row (or only the projects named as arguments), whether the
row's `db_path` holds tasks for that `project_id`. When it does not, it looks in the registry
database and in every other database a row names. Each row gets a verdict, with the task count
per database as evidence:

| Verdict | Meaning | `--yes` |
|---------|---------|---------|
| `ok` | the row's database holds the tasks | nothing |
| `mismatch` | the tasks live in exactly one other database | re-points the row there |
| `split` | the tasks live in more than one database | nothing; merge them first |
| `missing` | the row's database file does not exist | nothing; see `project prune` |
| `empty` | no known database holds tasks for the project | nothing |
| `unreadable` | the row's database cannot be read | nothing |

Databases are opened read-only and never created. Without `--yes`, or with `--dry-run`,
repair only reports. A cross-project reference that fails with "task not found in project"
for a project whose tasks exist usually means a `mismatch` row.

### Folding stray rows into the registry

```bash
tlc project repair --adopt-local            # report only
tlc project repair --adopt-local --yes      # apply; --dry-run wins over --yes
```

Scans the current project's task database and every database a registry row names for
`projects` rows. Rows are never read from a task database otherwise; this is the one way to move
them. Project ids as arguments limit the run to those rows. `--format json|yaml` gives the
top-level keys of plain `repair` (`dry_run`, `registry`, `summary`, `rows`, optional `warnings`);
each row carries `local_db`, `db_path`, `registry_db_path`, `evidence` task counts, `applied` and,
for a stale row, `reason`.

| Verdict | Meaning | `--yes` |
|---------|---------|---------|
| `adopted` | the registry lacks the id and the row's database file exists | copies the row in, `db_path` made absolute (a relative path is read against the directory of the database holding the row), deletes the local row |
| `duplicate_removed` | the registry holds the id with the same database | deletes the local row |
| `stale` | the row's `db_path` file does not exist (`reason`: `db_path missing`) and the registry lacks the id or names another database that exists | never adopted; deletes the local row (dry run: "would be removed (stale)") |
| `conflict` | the registry holds the id with another database | nothing; both paths and the task count in each are shown; settle it with `tlc project update`; also when both files are missing, which is not guessed |

Each task database is written in one step with the registry: both transactions open before
either commits, and a failure rolls both back. The registry commits first, so an interruption
between the two commits leaves a row in both places, which a re-run removes as a duplicate.
Only `projects` rows move, never tasks. Once a database has no stray rows left, the warning stops
for it.

### Cross-project references and stale rows

A reference to another project's task (`tlc://<project>/<task>`, `<project>/T-NNNN`) is looked
up in the database the project's registry row names. When that database does not hold the task,
the resolver reads the project's own config (`storage.db_path` at the project root the row's
path implies) and tries that database next; a hit is returned with a warning that the row is
stale. A row that is correct never causes a config read. When neither database holds the task,
the error lists every database checked and, if the row's database has no tasks for the project
or does not exist, points at `tlc project repair`. The registry database is never searched on
another project's behalf, and a missing database is reported, not created.
