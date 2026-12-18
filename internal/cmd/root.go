// This file defines the shared CLI root so record and plot expose one consistent executable.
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

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
