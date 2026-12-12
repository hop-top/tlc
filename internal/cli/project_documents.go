package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"hop.top/tlc/internal/core"
)

// maxTrackDocumentBytes caps one exported document. Larger files are
// skipped with a warning rather than bloating the export.
const maxTrackDocumentBytes = 1 << 20

// trackDocsDir is where a track's files live: <config dir>/<tracks dir>/<slug>,
// the layout `track create` scaffolds and every reader of plan.md uses.
// Empty configDir means no project config dir resolved; there is nowhere
// to read from or write to.
func trackDocsDir(configDir string, track *core.Track) string {
	return filepath.Join(configDir, tracksDir(), trackScaffoldDirName(track))
}

// collectTrackDocuments returns the regular files under the track's
// directory, sorted by path. Files that are not valid UTF-8 or exceed
// maxTrackDocumentBytes are skipped with a warning naming them. A missing
// directory is not an error: not every track has one.
func collectTrackDocuments(warn io.Writer, configDir string, track *core.Track) []core.TrackDocument {
	if configDir == "" {
		return nil
	}
	if err := trackDirNameError(track); err != nil {
		_, _ = fmt.Fprintf(warn, "warning: not exporting documents of track %s: %v\n", track.ID, err)
		return nil
	}
	root := trackDocsDir(configDir, track)
	var docs []core.TrackDocument
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error { //nolint:errcheck // unreadable entries are warned about below
		if err != nil {
			if p != root {
				_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", p, err)
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: not a regular file\n", p)
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", p, relErr)
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", p, statErr)
			return nil
		}
		if info.Size() > maxTrackDocumentBytes {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: larger than 1 MiB\n", p)
			return nil
		}
		data, readErr := os.ReadFile(p) //nolint:gosec // G304: path comes from walking the track directory
		if readErr != nil {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", p, readErr)
			return nil
		}
		if !utf8.Valid(data) {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: not valid UTF-8\n", p)
			return nil
		}
		docs = append(docs, core.TrackDocument{Path: filepath.ToSlash(rel), Content: string(data)})
		return nil
	})
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	return docs
}

// trackDirNameError reports why the directory name a track would use
// (slug, else ID) is not a single local path segment. Only containment is
// checked, not the slug write rules: legacy names stay valid.
func trackDirNameError(track *core.Track) error {
	n := trackScaffoldDirName(track)
	switch {
	case n == "", n == ".", n == "..":
		return fmt.Errorf("track directory name %q is not a valid path segment", n)
	case strings.ContainsAny(n, "/\\\x00"):
		return fmt.Errorf("track directory name %q must be a single path segment", n)
	case !filepath.IsLocal(n):
		return fmt.Errorf("track directory name %q escapes the tracks directory", n)
	}
	return nil
}

// validateTrackDocumentPath rejects document paths that are empty,
// absolute, or reach outside the track directory.
func validateTrackDocumentPath(p string) error {
	if p == "" {
		return fmt.Errorf("empty document path")
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.IsAbs(p) ||
		(len(p) >= 2 && p[1] == ':') {
		return fmt.Errorf("document path %q must be relative", p)
	}
	for _, seg := range strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return fmt.Errorf("document path %q escapes the track directory", p)
		}
	}
	if !filepath.IsLocal(filepath.FromSlash(p)) {
		return fmt.Errorf("document path %q escapes the track directory", p)
	}
	return nil
}

// validateExportDocuments checks every document path in the export before
// anything is written, so a hostile file cannot half-apply.
func validateExportDocuments(tracks []*core.ExportedTrack) error {
	for _, tr := range tracks {
		if err := trackDirNameError(&tr.Track); err != nil {
			return fmt.Errorf("track %s: %w", tr.ID, err)
		}
		for _, d := range tr.Documents {
			if err := validateTrackDocumentPath(d.Path); err != nil {
				return fmt.Errorf("track %s: %w", tr.ID, err)
			}
		}
	}
	return nil
}

// writeTrackDocuments writes docs under the track's directory in this
// project. A file already present with identical content is left alone; one
// with different content is reported and skipped unless force is set (the
// same --force that lets import overwrite tasks). Returns counts of files
// written and skipped.
func writeTrackDocuments(
	warn io.Writer, configDir string, track *core.Track, docs []core.TrackDocument, force bool,
) (written, skipped int, err error) {
	if err := trackDirNameError(track); err != nil {
		return 0, len(docs), fmt.Errorf("track %s: %w", track.ID, err)
	}
	tracksRoot := filepath.Join(configDir, tracksDir())
	if err := os.MkdirAll(tracksRoot, 0o755); err != nil { //nolint:gosec // G301: track dirs are project-shared, same mode as the scaffold
		return 0, 0, fmt.Errorf("failed to create %s: %w", tracksRoot, err)
	}
	// Every read and write goes through the root, so a symlink in the
	// target cannot take a document outside the tracks directory.
	root, err := os.OpenRoot(tracksRoot)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to open %s: %w", tracksRoot, err)
	}
	defer func() { _ = root.Close() }()

	name := trackScaffoldDirName(track)
	for _, d := range docs {
		rel := path.Join(name, d.Path)
		shown := filepath.Join(tracksRoot, filepath.FromSlash(rel))
		existing, readErr := root.ReadFile(rel)
		switch {
		case readErr == nil:
			if bytes.Equal(existing, []byte(d.Content)) {
				continue
			}
			if !force {
				_, _ = fmt.Fprintf(warn, "warning: skipping %s: exists with different content (use --force to overwrite)\n", shown)
				skipped++
				continue
			}
		case !errors.Is(readErr, fs.ErrNotExist):
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", shown, readErr)
			skipped++
			continue
		}
		if mkErr := root.MkdirAll(path.Dir(rel), 0o755); mkErr != nil {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", shown, mkErr)
			skipped++
			continue
		}
		if wErr := root.WriteFile(rel, []byte(d.Content), 0o644); wErr != nil {
			_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", shown, wErr)
			skipped++
			continue
		}
		written++
	}
	return written, skipped, nil
}

// repointTrackPlans rewrites meta.plans entries that pointed into the
// source track directory so they point at the same file under the target
// track directory. An entry is rewritten only when it ends in
// <tracks dir>/<slug>/<doc> for a document the export carries, so plans
// kept elsewhere and files that did not travel are left exactly as they
// were.
func repointTrackPlans(track *core.Track, targetDir string, docs []core.TrackDocument) {
	if len(docs) == 0 || track.Meta == nil {
		return
	}
	raw, ok := track.Meta[core.MetaTrackPlans]
	if !ok {
		return
	}
	marker := "/" + tracksDir() + "/" + trackScaffoldDirName(track) + "/"
	have := make(map[string]bool, len(docs))
	for _, d := range docs {
		have[d.Path] = true
	}
	fix := func(p string) string {
		slashed := filepath.ToSlash(p)
		i := strings.LastIndex(slashed, marker)
		if i < 0 {
			return p
		}
		rel := slashed[i+len(marker):]
		if path.Clean(rel) != rel || !have[rel] {
			return p
		}
		return filepath.Join(targetDir, filepath.FromSlash(rel))
	}
	switch plans := raw.(type) {
	case []any:
		out := make([]any, len(plans))
		for i, v := range plans {
			if str, isStr := v.(string); isStr {
				out[i] = fix(str)
			} else {
				out[i] = v
			}
		}
		track.Meta[core.MetaTrackPlans] = out
	case []string:
		out := make([]string, len(plans))
		for i, v := range plans {
			out[i] = fix(v)
		}
		track.Meta[core.MetaTrackPlans] = out
	}
}
