// Package cmd implements the psrecord CLI root, record, and plot commands.
package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:           "psrecord",
	Short:         "Record CPU and memory usage for a process",
	SilenceUsage:  true,
	SilenceErrors: true,
	Long: `Record and plot resource usage for one or more processes.

Use "psrecord record --help" or "psrecord plot --help" for command-specific options.`,
}

// Execute runs the root psrecord command and exits non-zero on error.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
