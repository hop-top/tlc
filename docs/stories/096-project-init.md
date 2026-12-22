---
status: shipped
---

# 096 - Project Init

**ID**: 096
**Feature**: Project Data - Init
**Persona**: [Solo Developer](../personas/solo-developer.md)
**Related Personas**: [AI Agent](../personas/ai-agent.md)
**Priority**: P2

## Story

As a Solo Developer, I want `tlc init --dry-run` to show what `tlc init` would
do and write nothing, so that I can check the project id, the database and
the `.gitignore` changes before the directory becomes a tlc project.

## Acceptance Scenarios

### Dry run

1. **Given** a directory with no `.tlc`, **When** I run `tlc init --dry-run`,
   **Then** it prints "Dry run — would initialize TLC in <dir>" and one line
   each for the config file, the project id, the storage backend with its
   database path, the `.gitignore` changes and the registry registration,
   exits 0, and creates nothing: no `.tlc`, no `.gitignore`, no database,
   no migration backup, no registry row. A plain `tlc init` right after
   succeeds without `--force`.

2. **Given** `--storage`, `--db-path` or `--global`, **When** I run
   `tlc init --dry-run`, **Then** the storage line shows those values and the
   registry line shows the database the row will name.

3. **Given** a directory that already holds a config, **When** I run
   `tlc init --dry-run`, **Then** it fails with the message and exit code of
   `tlc init`. With `--force` it says it would overwrite and the file stays
   byte for byte as it was.

4. **Given** a git repository, **When** I run `tlc init --dry-run --track`,
   **Then** the preview names the `.gitignore` change and the repository's
   `.gitignore` is neither created nor edited.

5. **Given** a project already in the registry, **When** I run
   `tlc init --dry-run`, **Then** the preview says it would reconnect and the
   registry row is unchanged.

6. **Given** other tasks already use the detected project id, **When** I run
   `tlc init --dry-run`, **Then** it never prompts: it follows
   `--duplicate-id-strategy` (or `project.duplicate_id_strategy`), and for
   `prompt` it takes the non-interactive answer (share) and says so. The
   "Add .tlc/ to .gitignore?" question is not asked either; without
   `--track`, `--no-track` or `git.track` the preview takes the answer a
   non-interactive run takes (no) and says so.

7. **Given** `--format json` or `--format yaml`, **When** I run
   `tlc init --dry-run`, **Then** stdout is one plan document whose effects
   name the files and the registry row, like `task create --dry-run`.

8. **Given** an export file, **When** I run
   `tlc init --dry-run --from-export <file>`, **Then** the preview shows
   the project id, storage backend and database path the real run would
   write (explicit flags over the file's allowlisted values over
   defaults), prints the not-applied notice, and writes nothing; a bad file
   is the same usage error as without `--dry-run`. See the "Project
   config" scenarios of [095](095-project-export-import.md).

## Tests

### E2E
- `internal/cli/init_dry_run_test.go` - fresh directory, flags, existing config, `--force`, git repository, registry row, duplicate id, `--format json`
- `internal/cli/init_from_export_dry_run_test.go` - `--from-export` preview, flag precedence, bad file

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test Coverage | Status |
|----------|----------|---------------|--------|
| 1 | Preview, nothing written, real init follows | `TestInitDryRun_FreshDirWritesNothing` | COVERED |
| 2 | Flags shown | `TestInitDryRun_FlagsReflectedNothingWritten` | COVERED |
| 3 | Same failure; `--force` leaves file alone | `TestInitDryRun_ExistingConfigSameFailure`, `TestInitDryRun_ForceOverwriteLeavesFileAlone` | COVERED |
| 4 | `.gitignore` untouched | `TestInitDryRun_GitIgnoreUntouched` | COVERED |
| 5 | Registry row untouched | `TestInitDryRun_RegistryRowUntouched` | COVERED |
| 6 | No prompt | `TestInitDryRun_DuplicateIDNoPrompt` | COVERED |
| 7 | Plan document | `TestInitDryRun_StructuredFormat` | COVERED |
| 8 | Dry run with `--from-export` previews the file | `TestInitDryRun_FromExportPreviewsTheFile`, `TestInitDryRun_FromExportFlagBeatsFile`, `TestInitDryRun_FromExportBadFileIsUsageError` | COVERED |
