package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"
	"hop.top/kit/go/console/output"
	"hop.top/tlc/internal/core"
)

var (
	trackGraphStyle        string
	trackGraphBatchesOnly  bool
	trackGraphCriticalPath bool
)

var trackGraphStyles = []string{"ascii", "mermaid"}

var trackGraphCmd = &cobra.Command{
	Use:   "graph <id>",
	Short: "Display dependency graph and execution strategy for a track",
	Long: `Render the dependency graph and computed execution strategy for a
track's linked tasks.

Default output is a text tree plus batch summary; --style mermaid prints
a Mermaid flowchart instead. Global --format json|yaml prints the
strategy as a structured document. Use --batches-only to suppress the dependency tree,
--critical-path to highlight the critical path.`,
	Annotations: map[string]string{
		"kit/side-effect": "read",
		"kit/idempotent":  "yes",
	},
	Args: cobra.ExactArgs(1),
	RunE: runTrackGraph,
}

func runTrackGraph(cmd *cobra.Command, args []string) error {
	ctx := context.Background()

	format := globalFormat()
	if err := checkGlobalFormat(format, "style", trackGraphStyles); err != nil {
		return err
	}
	if err := rejectStyleWithStructured(cmd, "style", format); err != nil {
		return err
	}
	if trackGraphStyle != "" && trackGraphStyle != "ascii" && trackGraphStyle != "mermaid" {
		return usageErr(fmt.Errorf("unknown --style %q (ascii, mermaid)", trackGraphStyle))
	}

	s, err := getStorage()
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	id, err := resolveTrackID(ctx, s, args[0])
	if err != nil {
		return err
	}

	// Load track to scope tasks by project.
	svc := core.NewTrackService(s, s)
	track, err := svc.GetTrack(ctx, id)
	if err != nil {
		return err
	}

	var trackProjectID string
	if track.ProjectID != nil {
		trackProjectID = *track.ProjectID
	}

	tasks, err := s.ListTasks(ctx, core.Query{
		Filters: []core.FieldFilter{
			{Field: "track_id", Operator: core.OpEq, Value: id},
			{Field: "project_id", Operator: core.OpEq, Value: trackProjectID},
		},
		AllProjects: true,
	})
	if err != nil {
		return fmt.Errorf("failed to list linked tasks: %w", err)
	}

	if len(tasks) == 0 {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(),
			"No tasks linked to track "+formatTrackAlias(track))
		return nil
	}

	graph, err := core.NewDepGraph(tasks)
	if err != nil {
		return fmt.Errorf("failed to build dependency graph: %w", err)
	}

	strategy, err := graph.ComputeStrategy()
	if err != nil {
		return err
	}

	w := cmd.OutOrStdout()

	if isStructuredFormat(format) {
		return output.Render(w, format, strategy) //nolint:wrapcheck // pass-through helper; kit's typed errors surface verbatim
	}

	switch trackGraphStyle {
	case "mermaid":
		_, _ = fmt.Fprint(w, core.RenderMermaid(strategy, tasks))
		return nil

	default: // table
		if !trackGraphBatchesOnly {
			tree := core.RenderDepTree(strategy, tasks)
			if tree != "" {
				_, _ = fmt.Fprintln(w, "Dependency Tree:")
				_, _ = fmt.Fprint(w, tree)
				_, _ = fmt.Fprintln(w)
			}
		}

		summary := core.RenderBatchSummary(strategy)
		if summary != "" {
			_, _ = fmt.Fprint(w, summary)
		}

		if trackGraphCriticalPath && len(strategy.CriticalPath) > 0 {
			_, _ = fmt.Fprintf(w, "\nCritical Path: %s\n",
				core.FormatCriticalPath(strategy.CriticalPath, tasks))
		}
	}

	return nil
}

func init() {
	trackGraphCmd.Flags().StringVar(
		&trackGraphStyle, "style", "",
		"Text rendering: ascii (default), mermaid",
	)
	trackGraphCmd.Flags().BoolVar(
		&trackGraphBatchesOnly, "batches-only", false,
		"Show only batch strategy, not dependency tree",
	)
	trackGraphCmd.Flags().BoolVar(
		&trackGraphCriticalPath, "critical-path", false,
		"Highlight critical path in output",
	)

	TrackCmd.AddCommand(trackGraphCmd)
}

// resetTrackGraphFlags clears track graph flag state between tests.
func resetTrackGraphFlags() {
	trackGraphStyle = ""
	trackGraphBatchesOnly = false
	trackGraphCriticalPath = false
}
