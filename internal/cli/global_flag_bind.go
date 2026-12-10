package cli

import (
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// bindGlobalFlag mirrors a kit root global flag (--dry-run, --output,
// --quiet) into a package-level variable just before cmd runs. Commands
// must not declare a flag of the same name: a local flag shadows the
// inherited global and breaks kit's binding for it. The variable is only
// written when the flag was passed, so tests that set it directly and
// commands that never see the flag keep their value.
func bindGlobalFlag(cmd *cobra.Command, name string, set func(*pflag.Flag)) {
	prevE, prev := cmd.PreRunE, cmd.PreRun
	cmd.PreRun = nil
	cmd.PreRunE = func(c *cobra.Command, args []string) error {
		if f := c.Flags().Lookup(name); f != nil && f.Changed {
			set(f)
		}
		if prevE != nil {
			return prevE(c, args)
		}
		if prev != nil {
			prev(c, args)
		}
		return nil
	}
}

func bindGlobalBool(cmd *cobra.Command, name string, dst *bool) {
	bindGlobalFlag(cmd, name, func(f *pflag.Flag) { *dst = f.Value.String() == "true" })
}

func bindGlobalString(cmd *cobra.Command, name string, dst *string) {
	bindGlobalFlag(cmd, name, func(f *pflag.Flag) { *dst = f.Value.String() })
}
