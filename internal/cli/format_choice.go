package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// globalFormat returns the effective global --format value ("" when unset).
func globalFormat() string {
	return strings.ToLower(strings.TrimSpace(viper.GetString("output.format")))
}

// isStructuredFormat reports whether f selects a machine-readable document.
func isStructuredFormat(f string) bool {
	return f == formatJSON || f == formatYAML
}

// checkGlobalFormat rejects values the global --format cannot take on
// commands whose rendering choice lives in a separate flag. A value that was
// an option of that flag before it moved (e.g. `--format dot`) gets an error
// naming the new flag instead of a silent fallback.
//
// extra lists additional --format values the command accepts.
func checkGlobalFormat(format, flag string, choices []string, extra ...string) error {
	switch format {
	case "", formatTable, "text", formatJSON, formatYAML:
		return nil
	}
	for _, e := range extra {
		if format == e {
			return nil
		}
	}
	for _, c := range choices {
		if format == c {
			return usageErr(fmt.Errorf(
				"--format %s is not an output format (table, json, yaml); use --%s %s",
				format, flag, format))
		}
	}
	return usageErr(fmt.Errorf(
		"unsupported --format %q (table, json, yaml); rendering choices (%s) are set with --%s",
		format, strings.Join(choices, ", "), flag))
}

// rejectStyleWithStructured refuses an explicit rendering-choice flag next to
// a structured --format, where the flag would be ignored.
func rejectStyleWithStructured(cmd *cobra.Command, flag, format string) error {
	if isStructuredFormat(format) && cmd.Flags().Changed(flag) {
		return usageErr(fmt.Errorf(
			"--%s selects a text rendering and cannot be combined with --format %s",
			flag, format))
	}
	return nil
}
