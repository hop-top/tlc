---
status: shipped
---

# 095 - Project Export and Import

**ID**: 095
**Feature**: Project Data - Export and Import
**Persona**: [Solo Developer](../personas/solo-developer.md)
**Related Personas**: [Team Lead](../personas/team-lead.md),
[AI Agent](../personas/ai-agent.md)
**Priority**: P2

## Story

As a Solo Developer, I want `tlc project export` and `tlc project import`
to move a whole project between databases, so that nothing is lost on the
way: tasks, tracks in every status, logs, the task and track counters, and
the files in each track's directory (plan.md and notes). Importing a file
must never write outside the project's tracks directory, however the file
was produced.

## Acceptance Scenarios

### Export

1. **Given** a project with tracks in every status (archived included) and
   tasks linked to them, **When** I run `tlc project export <file>`
   (`--format yaml|json`), **Then** the file carries `tasks`, `tracks`
   (every persisted field), `logs` and `sequences` (`next_task`,
   `next_track`) with the same structure in YAML and JSON, and the summary
   reports tasks, tracks and logs. Each task's log entries are listed
   oldest first (ascending id). `tracks/tracks.md` is not carried; import
   rebuilds it.

2. **Given** a track directory holding regular files, **When** I export,
   **Then** each track carries `documents`: the path relative to the track
   directory and the content, found through the same
   `<config dir>/<tracks dir>/<slug>` layout `track create` scaffolds.

3. **Given** a file that is not valid UTF-8, is larger than 1 MiB, or is
   not a regular file (symlink, device, socket), **When** I export,
   **Then** it is left out, a warning on stderr names it, and the command
   exits 0.

4. **Given** a track whose directory name (slug, else ID) is not a single
   safe path segment, **When** I export, **Then** it gets no documents,
   nothing is read for it, and one warning is printed.

### Import

5. **Given** an export file and a fresh database, **When** I run
   `tlc project import <file>`, **Then** tracks are created before tasks
   with their original IDs, every task `track_id` resolves, and the next
   created task and track continue after the highest imported sequence.

5a. **Given** a file with log entries, **When** I import, **Then** each
   task's entries are inserted oldest first (by their original `id`, or by
   `timestamp` when an entry has none; file order breaks ties), so
   ascending log id in the target reproduces the source order. This holds
   for files written before export listed entries oldest first. Original
   log ids are not kept; the target allocates new ones. Importing the same
   file again appends its entries again.

6. **Given** counters already higher than the file's, **When** I import,
   **Then** counters are only raised, never lowered.

7. **Given** documents in the file, **When** I import, **Then** they are
   written under the tracks directory (directories created as needed) and
   `meta.plans` entries that pointed into the source track directory point
   at the same file in the target.

7a. **Given** a project config dir and tracks in the database, **When** I
    import (not `--dry-run`), **Then** `tracks/tracks.md` is created when
    absent, with the header and one row per track of the project (every
    status, display-sequence order, current status), in the format
    `track create` writes. When it exists, only rows for tracks whose
    directory link it does not mention are appended; existing lines are
    never rewritten, reordered or removed, also under `--force`, and a
    second import adds nothing. A `tracks.md` that is a symlink out of the
    tracks directory is skipped with one warning and the import continues.
    Without a config dir nothing is written and no extra warning appears.

8. **Given** a task, track or document file that already exists with
   different content, **When** I import without `--force`, **Then** it is
   skipped (documents with a stderr warning); with `--force` it is
   overwritten. An identical document is left alone.

9. **Given** an existing track whose slug differs from the file's, **When**
   I import (with or without `--force`), **Then** the stored slug wins:
   documents and plan paths use its directory and the row is not renamed.

10. **Given** a file written before `tracks`, `sequences` or `documents`
    existed, **When** I import, **Then** it imports as before.

### Safety

11. **Given** a document path that is empty, absolute, or escapes the track
    directory (`..`, backslash forms), or a track directory name that is
    empty, `.`, `..`, or holds a separator or NUL, **When** I import,
    **Then** the whole import is rejected with a usage error naming the
    track, before any file or database write. Legacy slugs and IDs that are
    safe single segments still import.

12. **Given** a symlink in the target track directory that would take a
    write outside the tracks directory (a linked file or a linked parent
    directory), **When** I import, **Then** nothing is written through it,
    the document is reported skipped with a warning, and the import
    continues.

### Dry run

13. **Given** `--dry-run`, **When** I export or import, **Then** nothing is
    written (no file, no rows, no documents) and the command says what it
    would do.

### Project config

14. **Given** a project with a `config.yaml` in its config directory,
    **When** I export, **Then** the file carries it under `config` as a
    mapping, exactly as the file has it (YAML and JSON alike). No key of
    the config schema holds a credential, so nothing is withheld. A project
    with no config directory or no `config.yaml` exports no `config` key;
    `version` stays `"1"` and files without `config` import as before.

15. **Given** an export that carries `config`, **When** I run
    `tlc init --from-export <file>` in an empty directory, **Then** the new
    config is init's defaults plus only these keys from the file:
    `project.id`, `project.fallback_mode`, `project.duplicate_id_strategy`,
    `storage.backend`, `storage.db_path`, `output.format`, `output.color`,
    `git.track`. The set is closed because the file is untrusted: any
    other key (hooks, plan extractors, sync, workspaces, directories) is
    never written and is listed once on stderr as not applied. Explicit
    `--db-path`, `--storage`, `--fallback-mode` and
    `--duplicate-id-strategy` win over the file, the file over defaults,
    and the file's `project.id` over the inferred one. Gitignore handling,
    registration and `--force` on an existing config behave as for plain
    `init`. YAML and JSON exports both work.

16. **Given** a file that cannot be read, is not an export, has no
    `config` key, or holds an invalid value for an applied key (an unknown
    enumerated value, a non-boolean, a `project.id` with control
    characters, a backslash, a leading `/` or a `..` segment), **When** I
    run `tlc init --from-export <file>`, **Then** it is a usage error
    naming the key and nothing is written.

16b. **Given** a `storage.db_path` in the file that is absolute or escapes
    the project directory, **When** I run `tlc init --from-export <file>`
    without `--db-path`, **Then** it is a usage error showing the value
    and asking for `--db-path`, and nothing is written (falling back to the
    default would point the project at the shared database). With
    `--db-path` it succeeds and uses the flag's value. A relative path
    inside the project is applied as written.

17. **Given** an export, an empty directory, `tlc init --from-export` and
    `tlc project import`, **When** I export again, **Then** tasks, tracks,
    sequences and config equal the source's and the database file sits
    where the config says.

18. **Given** an export that carries `config`, **When** I import and any
    `storage.*` key of the current config differs, **Then** one warning per
    differing key names both values on stderr, followed by the hint `tlc init --force --from-export <file>`; with no project config
    in the directory, one warning and the hint `tlc init --from-export
    <file>`. The import proceeds either way. No warning when the configs
    agree on those keys or the file has no `config`.

19. **Given** an export (old format included) whose top-level `project_id`
    differs from the id of the project I run in, both being non-empty,
    **When** I import (also with `--dry-run`), **Then** it is refused with a
    usage error naming both ids, plus the hint
    `tlc init --force --from-export <file>` when the file carries `config`
    (without it that command cannot work, so no hint), before any row or file is
    written. With no project resolved or an empty id, import behaves as
    before.

## Tests

### E2E
- `internal/cli/project_export_tracks_test.go` - round trip (YAML and JSON), counters, old-format file, dry run
- `internal/cli/project_export_documents_test.go` - document round trip, skipped files, path escapes, conflicts
- `internal/cli/project_export_logs_test.go` - log order round trip (YAML and JSON), old newest-first layout, entries without ids, export order
- `internal/cli/project_import_registry_test.go` - `tracks.md` restore, existing file kept, re-import, dry run, symlink escape, no config dir
- `internal/cli/project_export_safety_test.go` - hostile directory names, symlink escapes, non-regular entries, legacy slugs, stored-slug precedence
- `internal/cli/project_export_config_test.go` - config in the export, `init --from-export`, recovery round trip, import warnings, project id refusal

### Unit
- `internal/cli/project_export_tracks_test.go::TestProjectImportCountersNeverLowered` - counter raising (`RaiseSequences`)

## Acceptance Criteria Validation Status

| Scenario | Criteria | Test Coverage | Status |
|----------|----------|---------------|--------|
| 1 | Export carries tracks, logs, counters | `TestProjectExportImportRoundTripTracks` | COVERED |
| 2 | Documents exported | `TestProjectExportImportTrackDocuments` | COVERED |
| 3 | Skipped files warned | `TestProjectExportSkipsUnreadableDocuments`, `TestProjectExportWarnsOnNonRegularEntries` | COVERED |
| 4 | Unsafe name exports no documents | `TestProjectExportSkipsUnsafeTrackDirName` | COVERED |
| 5 | Tracks first, IDs and counters | `TestProjectExportImportRoundTripTracks` | COVERED |
| 5a | Log order after import | `TestProjectExportImportKeepsLogOrder`, `TestProjectImportOldLayoutLogOrder`, `TestProjectImportLogsWithoutIDsOrderByTimestamp`, `TestProjectExportLogsAscending` | COVERED |
| 6 | Counters never lowered | `TestProjectImportCountersNeverLowered` | COVERED |
| 7 | Documents and plan paths | `TestProjectExportImportTrackDocuments` | COVERED |
| 7a | `tracks.md` rebuilt | `TestProjectImportRestoresTracksRegistry`, `TestProjectImportKeepsExistingTracksRegistry`, `TestProjectImportDryRunSkipsTracksRegistry`, `TestProjectImportTracksRegistrySymlinkEscape`, `TestProjectImportNoConfigDirSkipsTracksRegistry` | COVERED |
| 8 | Skip unless `--force` | `TestProjectImportDocumentConflictSkipsUnlessForce` | COVERED |
| 9 | Stored slug wins | `TestProjectImportExistingTrackDifferentSlug` | COVERED |
| 10 | Old files import | `TestProjectImportOldFormat` | COVERED |
| 11 | Paths and names rejected up front | `TestProjectImportRejectsEscapingDocumentPaths`, `TestProjectImportRejectsHostileTrackDirNames`, `TestProjectDocumentsLegacySlugRoundTrips` | COVERED |
| 12 | Symlink escapes skipped | `TestProjectImportDoesNotWriteThroughSymlinks` | COVERED |
| 13 | Dry run writes nothing | `TestProjectDryRunWritesNothing` | COVERED |
| 14 | Export carries the project config | `TestProjectExportCarriesProjectConfig`, `TestProjectExportJSONCarriesProjectConfig`, `TestProjectExportWithoutProjectConfigHasNoConfigKey`, `TestProjectExportKeepsEveryConfigKey` | COVERED |
| 15 | `init --from-export` applies only the allowlist | `TestInitFromExportWritesTheSourceConfig`, `TestInitFromExportExplicitFlagsWinOverTheFile`, `TestInitFromExportFileValuesBeatDefaults`, `TestInitFromExportAppliesOnlyTheAllowlist`, `TestInitSeedAllowlistIsPinned` | COVERED |
| 16 | Bad file or value is a usage error, nothing written | `TestInitFromExportBadFilesAreUsageErrorsAndWriteNothing`, `TestInitFromExportInvalidValuesAreUsageErrors` | COVERED |
| 16b | Unsafe `storage.db_path` needs `--db-path` | `TestInitFromExportDBPathMustBeLocalOrFlagged` | COVERED |
| 17 | Recovery round trip | `TestProjectConfigRoundTripRecovery` | COVERED |
| 18 | Import warns on config mismatch | `TestProjectImportConfigWarnings` | COVERED |
| 19 | Import refuses another project id, nothing written | `TestProjectImportRefusesOtherProjectID`, `TestProjectImportSameProjectIDStillImports` | COVERED |
