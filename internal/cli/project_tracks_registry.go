package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"hop.top/tlc/internal/core"
	"hop.top/tlc/internal/storage"
)

const tracksRegistryName = "tracks.md"

// restoreTracksRegistry brings tracks/tracks.md in line with the track rows
// the project now holds. A missing file is created with the header and one
// row per track (display-sequence order, current status). An existing file
// only gains rows for tracks whose directory link it does not mention yet;
// its lines are never rewritten, reordered or removed. Every access goes
// through a root on the tracks directory, so a tracks.md that is a symlink
// out of it is skipped with a warning instead of followed.
func restoreTracksRegistry(ctx context.Context, warn io.Writer, s *storage.SQLiteStorage, configDir string) error {
	tracks, err := s.ListTracks(ctx, core.TrackQuery{})
	if err != nil {
		return fmt.Errorf("failed to list tracks: %w", err)
	}
	if len(tracks) == 0 {
		return nil
	}
	sort.SliceStable(tracks, func(i, j int) bool { return tracks[i].Seq < tracks[j].Seq })

	tracksRoot := filepath.Join(configDir, tracksDir())
	shown := filepath.Join(tracksRoot, tracksRegistryName)
	skip := func(err error) error {
		_, _ = fmt.Fprintf(warn, "warning: skipping %s: %v\n", shown, err)
		return nil
	}
	if err := os.MkdirAll(tracksRoot, 0o755); err != nil { //nolint:gosec // G301: track dirs are project-shared, same mode as the scaffold
		return skip(err)
	}
	root, err := os.OpenRoot(tracksRoot)
	if err != nil {
		return skip(err)
	}
	defer func() { _ = root.Close() }()

	existing, readErr := root.ReadFile(tracksRegistryName)
	missing := errors.Is(readErr, fs.ErrNotExist)
	if readErr != nil && !missing {
		return skip(readErr)
	}

	var rows strings.Builder
	for _, tr := range tracks {
		if trackDirNameError(tr) != nil {
			continue
		}
		if !missing && strings.Contains(string(existing), tracksRegistryLink(tr)) {
			continue
		}
		rows.WriteString(tracksRegistryRow(tr))
	}
	if rows.Len() == 0 {
		return nil
	}

	if missing {
		if err := root.WriteFile(tracksRegistryName, []byte(tracksRegistryHeader+rows.String()), 0o644); err != nil {
			return skip(err)
		}
		return nil
	}
	f, err := root.OpenFile(tracksRegistryName, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return skip(err)
	}
	defer func() { _ = f.Close() }()
	add := rows.String()
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		add = "\n" + add
	}
	if _, err := f.WriteString(add); err != nil {
		return skip(err)
	}
	return nil
}
