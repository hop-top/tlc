package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// innerGitignoreEntries are the lines init keeps in <config dir>/.gitignore:
// projected task files, the project database with its WAL sidecars, and
// the pre-migration backups.
var innerGitignoreEntries = []string{"tasks/", "*.sqlite", "*.sqlite-wal", "*.sqlite-shm", "*.sqlite-journal", ".dbs/"}

// missingGitignoreEntries returns the entries of innerGitignoreEntries
// that no line of content spells exactly.
func missingGitignoreEntries(content string) []string {
	have := map[string]bool{}
	for _, l := range strings.Split(content, "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var missing []string
	for _, e := range innerGitignoreEntries {
		if !have[e] {
			missing = append(missing, e)
		}
	}
	return missing
}

// appendGitignoreEntries adds entries to the file at path, creating it,
// after the existing content (which may lack a trailing newline).
func appendGitignoreEntries(path, existing string, entries []string) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	text := strings.Join(entries, "\n") + "\n"
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		text = "\n" + text
	}
	if _, err := f.WriteString(text); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// checkSeedDBPathInside refuses a database path that, once symlinks are
// followed, lands outside the invocation directory: the deepest existing
// ancestor is resolved, and the final component must not itself be a
// symlink. The lexical check on the export's value cannot see either.
func checkSeedDBPathInside(cwd, rel string) error {
	root, err := filepath.EvalSymlinks(cwd)
	if err != nil {
		return fmt.Errorf("cannot resolve %s: %w", cwd, err)
	}
	full := filepath.Join(cwd, rel)
	if fi, err := os.Lstat(full); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%q is a symbolic link", rel)
	}
	anc := filepath.Dir(full)
	for {
		if _, err := os.Lstat(anc); err == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		anc = parent
	}
	resolved, err := filepath.EvalSymlinks(anc)
	if err != nil {
		return fmt.Errorf("cannot resolve %q: %w", rel, err)
	}
	if r, err := filepath.Rel(root, resolved); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%q resolves outside the project through a symbolic link", rel)
	}
	return nil
}
