package uri

import (
	"fmt"
	"strings"

	"hop.top/kit/go/console/output"
)

// ErrTaskNotFound is returned when a task ID cannot be resolved.
// Provides the agent with actionable next steps.
type ErrTaskNotFound struct {
	ID        string
	ProjectID string // non-empty when a specific project was searched

	// Checked lists every database searched, in order, for a task in a
	// registered project.
	Checked []string
	// RowDBPath is the registry row's database when it holds no tasks
	// for ProjectID (RowDBEmpty) or does not exist (RowDBMissing).
	RowDBPath    string
	RowDBEmpty   bool
	RowDBMissing bool
}

func (e *ErrTaskNotFound) Error() string {
	if e.ProjectID != "" {
		msg := fmt.Sprintf(
			"task %q not found in project %q; run 'tlc task list' to see available tasks",
			e.ID, e.ProjectID,
		)
		switch {
		case e.RowDBMissing:
			msg += fmt.Sprintf("; the registry row for %q points at %s, which does not exist; run 'tlc project repair'",
				e.ProjectID, e.RowDBPath)
		case e.RowDBEmpty:
			msg += fmt.Sprintf("; the registry row for %q points at %s, which holds no tasks for that project; run 'tlc project repair'",
				e.ProjectID, e.RowDBPath)
		}
		if len(e.Checked) > 0 {
			msg += "; databases checked: " + strings.Join(e.Checked, ", ")
		}
		return msg
	}
	return fmt.Sprintf(
		"task %s not found; run 'tlc task list' to see available tasks",
		e.ID,
	)
}

// AsCLIError returns the kit output envelope so the cli middleware
// classifies this error as NOT_FOUND (exit 3).
func (e *ErrTaskNotFound) AsCLIError() *output.Error {
	return output.NotFoundError(e.Error())
}

// ErrProjectNotFound is returned when a project ID is not in the registry.
// Provides the agent with actionable next steps.
type ErrProjectNotFound struct {
	ProjectID string
}

func (e *ErrProjectNotFound) Error() string {
	return fmt.Sprintf(
		"project %q is not in the global registry; see 'tlc project list' or register it with 'tlc project register'",
		e.ProjectID,
	)
}

// AsCLIError returns the kit output envelope so the cli middleware
// classifies this error as NOT_FOUND (exit 3).
func (e *ErrProjectNotFound) AsCLIError() *output.Error {
	return output.NotFoundError(e.Error())
}
