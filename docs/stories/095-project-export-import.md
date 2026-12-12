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
   reports tasks, tracks and logs.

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

6. **Given** counters already higher than the file's, **When** I import,
   **Then** counters are only raised, never lowered.

7. **Given** documents in the file, **When** I import, **Then** they are
   written under the tracks directory (directories created as needed) and
   `meta.plans` entries that pointed into the source track directory point
   at the same file in the target.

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

## Tests

### E2E
- `internal/cli/project_export_tracks_test.go` - round trip (YAML and JSON), counters, old-format file, dry run
- `internal/cli/project_export_documents_test.go` - document round trip, skipped files, path escapes, conflicts
- `internal/cli/project_export_safety_test.go` - hostile directory names, symlink escapes, non-regular entries, legacy slugs, stored-slug precedence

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
| 6 | Counters never lowered | `TestProjectImportCountersNeverLowered` | COVERED |
| 7 | Documents and plan paths | `TestProjectExportImportTrackDocuments` | COVERED |
| 8 | Skip unless `--force` | `TestProjectImportDocumentConflictSkipsUnlessForce` | COVERED |
| 9 | Stored slug wins | `TestProjectImportExistingTrackDifferentSlug` | COVERED |
| 10 | Old files import | `TestProjectImportOldFormat` | COVERED |
| 11 | Paths and names rejected up front | `TestProjectImportRejectsEscapingDocumentPaths`, `TestProjectImportRejectsHostileTrackDirNames`, `TestProjectDocumentsLegacySlugRoundTrips` | COVERED |
| 12 | Symlink escapes skipped | `TestProjectImportDoesNotWriteThroughSymlinks` | COVERED |
| 13 | Dry run writes nothing | `TestProjectDryRunWritesNothing` | COVERED |
