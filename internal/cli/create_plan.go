package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	kitcli "hop.top/kit/go/console/cli"
	"hop.top/tlc/internal/core"
)

// renderCreatePlan writes a create's dry run as kit's plan document.
// --json and --jq imply json (resolveRecordOpts), which the plan renderer
// only learns from the format flag, so the flag follows the resolved
// format; csv and --template have no plan form and print kit's plan table.
func renderCreatePlan(cmd *cobra.Command, ro recordOpts, p kitcli.Plan) error {
	if ro.format == formatJSON || ro.format == formatYAML {
		if f := cmd.Flags().Lookup("format"); f != nil && f.Value.String() != ro.format {
			_ = f.Value.Set(ro.format) //nolint:errcheck // json and yaml are always accepted
		}
	}
	if err := kitcli.RenderPlan(cmd, p); err != nil {
		return fmt.Errorf("render plan: %w", err)
	}
	return nil
}

// kv appends " key=value" to b when value is set.
func kv(b *strings.Builder, key, value string) {
	if value != "" {
		fmt.Fprintf(b, " %s=%s", key, value)
	}
}

// taskCreateEffect is the row a real create inserts. seq and the alias are
// allocated by storage on insert, so the plan names the durable id only.
func taskCreateEffect(task *core.Task) kitcli.Effect {
	var b strings.Builder
	fmt.Fprintf(&b, "title=%q status=%s", task.Title, task.Status)
	if task.ProjectID != nil {
		kv(&b, "project", *task.ProjectID)
	}
	if len(task.Tags) > 0 {
		kv(&b, "tags", strings.Join(task.Tags, ","))
	}
	kv(&b, "priority", string(task.Priority))
	kv(&b, "effort", string(task.Effort))
	if task.AssignedTo != nil {
		kv(&b, "assignee", *task.AssignedTo)
	}
	if task.TrackID != nil {
		kv(&b, "track", *task.TrackID)
	}
	return kitcli.Effect{Kind: "create", Target: "task:" + task.ID, Reversible: true, Detail: b.String()}
}

// trackCreateEffect is the row a real track create inserts.
func trackCreateEffect(track *core.Track) kitcli.Effect {
	var b strings.Builder
	fmt.Fprintf(&b, "title=%q type=%s", track.Title, track.Type)
	if track.AssignedTo != nil {
		kv(&b, "assignee", *track.AssignedTo)
	}
	if track.DueAt != nil {
		kv(&b, "due", track.DueAt.Format("2006-01-02"))
	}
	name := trackScaffoldDirName(track)
	return kitcli.Effect{Kind: "create", Target: "track:" + name, Reversible: true, Detail: b.String()}
}

// trackScaffoldEffects are the files a real track create scaffolds, as
// project-relative paths like the structured create record lists them.
// plan.md is left alone when it exists, so it is planned only when new.
func trackScaffoldEffects(track *core.Track, configDir string) []kitcli.Effect {
	rel := configDirRelResolved(configDir)
	paths := trackScaffoldPaths(track)
	out := make([]kitcli.Effect, 0, len(paths))
	for _, f := range paths {
		_, err := os.Stat(filepath.Join(configDir, f))
		exists := err == nil
		kind := "create"
		switch {
		case filepath.Base(f) == "plan.md" && exists:
			continue
		case exists:
			kind = "update"
		}
		out = append(out, kitcli.Effect{
			Kind: kind, Target: "file:" + filepath.Join(rel, f), Reversible: true,
		})
	}
	return out
}
