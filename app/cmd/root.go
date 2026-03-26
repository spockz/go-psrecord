package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "psrecord",
	Short: "Record CPU and memory usage for a process",
	Long: `Record and plot for a single or multiple processes. Supports SVG, PNG. Inspired by the excellent psrecord of https://github.com/astrofrog/psrecord.

Use cases:
  1. Spawn and record and plot a single process to observe its resource usage, and plot into a single graph.
  2. Spawn a benchmark process and watch a running process (by PID) to observe the running process' resource usage, and plot into a single graph.
  3. Plot recorded data from previous runs into a single graph`,
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("Hello, World!")
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
