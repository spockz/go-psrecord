// This file owns process sampling and CSV recording so the CLI can monitor an existing process or a command it starts.
package cmd

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"github.com/spf13/cobra"
)

var (
	pid             int
	execString      string
	logDuration     time.Duration
	logInterval     time.Duration
	framingTime     time.Duration
	includeChildren bool
	includeIO       bool
	logFile         string
)

type recordConfig struct {
	PID             int
	ExecString      string
	Duration        time.Duration
	Interval        time.Duration
	FramingTime     time.Duration
	IncludeChildren bool
	IncludeIO       bool
	LogFile         string
}

type pidTimes struct {
	CPUTime    float64
	IowaitTime float64
}

type processStats struct {
	CPUTime       float64
	IowaitTime    float64
	NProcesses    int
	MemoryRSS     uint64
	MemoryVirtual uint64
	ReadCount     uint64
	WriteCount    uint64
	ReadBytes     uint64
	WriteBytes    uint64
	PerPID        map[int32]pidTimes
}

var errProcessNotFound = errors.New("process not found")

var recordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record a process",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runRecord(cmd.Context(), recordConfig{
			PID:             pid,
			ExecString:      execString,
			Duration:        logDuration,
			Interval:        logInterval,
			FramingTime:     framingTime,
			IncludeChildren: includeChildren,
			IncludeIO:       includeIO,
			LogFile:         logFile,
		})
	},
}

func init() {
	recordCmd.Flags().IntVarP(&pid, "pid", "p", 0, "Process ID to attach to")
	recordCmd.Flags().StringVarP(&execString, "exec", "e", "", "Command to execute and, if there is no pid (--pid) specified, also record")
	recordCmd.Flags().DurationVarP(&framingTime, "framing-time", "f", 0, "Time to record before starting and after finishing --exec when --pid is also set")
	recordCmd.Flags().DurationVarP(&logDuration, "duration", "d", 0, "Maximum recording duration; 0 records until the process exits")
	recordCmd.Flags().DurationVarP(&logInterval, "interval", "i", time.Second, "Interval between measurements")
	recordCmd.Flags().BoolVarP(&includeChildren, "include-children", "c", false, "Include child processes in CPU, memory, and I/O measurements")
	recordCmd.Flags().BoolVar(&includeIO, "include-io", false, "Include I/O counters in the CSV output")
	recordCmd.Flags().StringVarP(&logFile, "log-file", "l", "output.csv", "File to write the CSV log to")
	recordCmd.MarkFlagsOneRequired("pid", "exec")
	rootCmd.AddCommand(recordCmd)
}

func runRecord(parent context.Context, config recordConfig) error {
	if err := validateRecordConfig(config); err != nil {
		return err
	}

	output, err := os.Create(config.LogFile)
	if err != nil {
		return fmt.Errorf("create log file %q: %w", config.LogFile, err)
	}
	defer output.Close()

	writer := csv.NewWriter(output)
	if err := writeCSVHeader(writer, config.IncludeIO); err != nil {
		return err
	}

	signalContext, stopSignals := signal.NotifyContext(parent, syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	recordContext, cancel := context.WithCancel(signalContext)
	defer cancel()
	if config.Duration > 0 {
		var stopDuration context.CancelFunc
		recordContext, stopDuration = context.WithTimeout(recordContext, config.Duration)
		defer stopDuration()
	}

	if config.ExecString == "" {
		return finishRecording(measure(recordContext, writer, config, config.PID))
	}

	if config.PID == 0 {
		command := exec.CommandContext(recordContext, "sh", "-c", config.ExecString)
		if err := command.Start(); err != nil {
			return fmt.Errorf("start command: %w", err)
		}

		measurementErrors := make(chan error, 1)
		go func() { measurementErrors <- measure(recordContext, writer, config, command.Process.Pid) }()
		commandErr := command.Wait()
		if err := commandError(commandErr, recordContext); err != nil {
			cancel()
			<-measurementErrors
			return err
		}
		cancel()
		measurementErr := <-measurementErrors
		if errors.Is(measurementErr, errProcessNotFound) {
			return nil
		}
		return finishRecording(measurementErr)
	}

	measurementErrors := make(chan error, 1)
	go func() { measurementErrors <- measure(recordContext, writer, config, config.PID) }()

	if err := waitFor(recordContext, config.FramingTime); err != nil {
		cancel()
		<-measurementErrors
		return finishRecording(err)
	}

	command := exec.CommandContext(recordContext, "sh", "-c", config.ExecString)
	if err := command.Start(); err != nil {
		cancel()
		<-measurementErrors
		return fmt.Errorf("start command: %w", err)
	}
	commandErr := command.Wait()
	if err := commandError(commandErr, recordContext); err != nil {
		cancel()
		<-measurementErrors
		return err
	}

	if err := waitFor(recordContext, config.FramingTime); err != nil && !isContextStop(err) {
		cancel()
		<-measurementErrors
		return finishRecording(err)
	}
	cancel()
	return finishRecording(<-measurementErrors)
}

func validateRecordConfig(config recordConfig) error {
	if config.PID == 0 && config.ExecString == "" {
		return errors.New("one of --pid or --exec is required")
	}
	if config.PID < 0 {
		return fmt.Errorf("pid must be positive, got %d", config.PID)
	}
	if config.Duration < 0 || config.Interval < 0 || config.FramingTime < 0 {
		return errors.New("duration, interval, and framing-time must not be negative")
	}
	if config.LogFile == "" {
		return errors.New("log-file must not be empty")
	}
	if config.PID == 0 && config.FramingTime != 0 {
		return errors.New("framing-time requires --pid")
	}
	return nil
}

func writeCSVHeader(writer *csv.Writer, includeIO bool) error {
	header := []string{"elapsed_time", "nproc", "cpu", "mem_real", "mem_virtual"}
	if includeIO {
		header = append(header, "read_count", "write_count", "read_bytes", "write_bytes", "iowait")
	}
	if err := writer.Write(header); err != nil {
		return fmt.Errorf("write CSV header: %w", err)
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return fmt.Errorf("flush CSV header: %w", err)
	}
	return nil
}

func measure(ctx context.Context, writer *csv.Writer, config recordConfig, watchPID int) error {
	start := time.Now()
	var previousByPID map[int32]pidTimes
	previousAt := time.Time{}
	sampleCount := 0

	for {
		if err := ctx.Err(); err != nil {
			writer.Flush()
			return nil
		}

		sampleStarted := time.Now()
		stats, err := collectProcessStats(watchPID, config.IncludeChildren, config.IncludeIO)
		if err != nil {
			if sampleCount > 0 && errors.Is(err, errProcessNotFound) {
				writer.Flush()
				return nil
			}
			return err
		}

		cpuPercent := 0.0
		iowaitPercent := 0.0
		if !previousAt.IsZero() {
			cpuPercent, iowaitPercent = computeUsagePercents(previousByPID, stats.PerPID, sampleStarted.Sub(previousAt).Seconds())
		}
		previousByPID = stats.PerPID
		previousAt = sampleStarted

		row := []string{
			floatToString(time.Since(start).Seconds()),
			strconv.Itoa(stats.NProcesses),
			floatToString(cpuPercent),
			floatToString(bytesToMegabytes(stats.MemoryRSS)),
			floatToString(bytesToMegabytes(stats.MemoryVirtual)),
		}
		if config.IncludeIO {
			row = append(row,
				strconv.FormatUint(stats.ReadCount, 10),
				strconv.FormatUint(stats.WriteCount, 10),
				strconv.FormatUint(stats.ReadBytes, 10),
				strconv.FormatUint(stats.WriteBytes, 10),
				floatToString(iowaitPercent),
			)
		}
		if err := writer.Write(row); err != nil {
			return fmt.Errorf("write measurement: %w", err)
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return fmt.Errorf("flush measurement: %w", err)
		}
		sampleCount++

		if err := waitFor(ctx, config.Interval-time.Since(sampleStarted)); err != nil {
			if isContextStop(err) {
				return nil
			}
			return err
		}
	}
}

func collectProcessStats(pid int, includeChildren, includeIO bool) (processStats, error) {
	pr, err := process.NewProcess(int32(pid))
	if err != nil {
		return processStats{}, fmt.Errorf("%w: create process handle for %d: %v", errProcessNotFound, pid, err)
	}
	return collectProcessStatsFor(pr, includeChildren, includeIO, make(map[int32]struct{}))
}

func collectProcessStatsFor(pr *process.Process, includeChildren, includeIO bool, seen map[int32]struct{}) (processStats, error) {
	if _, exists := seen[pr.Pid]; exists {
		return processStats{}, nil
	}
	seen[pr.Pid] = struct{}{}

	cpuTimes, err := pr.Times()
	if err != nil {
		return processStats{}, fmt.Errorf("%w: read CPU time for process %d: %v", errProcessNotFound, pr.Pid, err)
	}
	memory, err := pr.MemoryInfo()
	if err != nil {
		return processStats{}, fmt.Errorf("%w: read memory for process %d: %v", errProcessNotFound, pr.Pid, err)
	}

	stats := processStats{
		CPUTime:       cpuTimes.Total(),
		IowaitTime:    cpuTimes.Iowait,
		NProcesses:    1,
		MemoryRSS:     memory.RSS,
		MemoryVirtual: memory.VMS,
		PerPID: map[int32]pidTimes{
			pr.Pid: {CPUTime: cpuTimes.Total(), IowaitTime: cpuTimes.Iowait},
		},
	}
	if includeIO {
		ioCounters, err := pr.IOCounters()
		if err != nil {
			return processStats{}, fmt.Errorf("read I/O counters for process %d: %w", pr.Pid, err)
		}
		stats.ReadCount = ioCounters.ReadCount
		stats.WriteCount = ioCounters.WriteCount
		stats.ReadBytes = ioCounters.ReadBytes
		stats.WriteBytes = ioCounters.WriteBytes
	}

	if !includeChildren {
		return stats, nil
	}
	children, err := pr.Children()
	if err != nil {
		return stats, nil
	}
	for _, child := range children {
		childStats, err := collectProcessStatsFor(child, true, includeIO, seen)
		if err != nil {
			continue
		}
		stats.CPUTime += childStats.CPUTime
		stats.IowaitTime += childStats.IowaitTime
		stats.NProcesses += childStats.NProcesses
		stats.MemoryRSS += childStats.MemoryRSS
		stats.MemoryVirtual += childStats.MemoryVirtual
		stats.ReadCount += childStats.ReadCount
		stats.WriteCount += childStats.WriteCount
		stats.ReadBytes += childStats.ReadBytes
		stats.WriteBytes += childStats.WriteBytes
		maps.Copy(stats.PerPID, childStats.PerPID)
		for childPID, times := range childStats.PerPID {
			stats.PerPID[childPID] = times
		}
	}
	return stats, nil
}

func computeUsagePercents(previous, current map[int32]pidTimes, elapsedSeconds float64) (float64, float64) {
	if elapsedSeconds <= 0 {
		return 0, 0
	}
	var cpuDelta, iowaitDelta float64
	for pid, cur := range current {
		prev, existed := previous[pid]
		if !existed {
			cpuDelta += cur.CPUTime
			iowaitDelta += cur.IowaitTime
			continue
		}
		cpuDelta += cur.CPUTime - prev.CPUTime
		iowaitDelta += cur.IowaitTime - prev.IowaitTime
	}
	return cpuDelta / elapsedSeconds * 100, iowaitDelta / elapsedSeconds * 100
}

func extractCPUTimeAndMemoryFromProcess(pid int, includeChildren bool) (float64, int, uint64, error) {
	stats, err := collectProcessStats(pid, includeChildren, false)
	if err != nil {
		return 0, 0, 0, err
	}
	return stats.CPUTime, stats.NProcesses, stats.MemoryRSS, nil
}

func bytesToMegabytes(value uint64) float64 {
	return float64(value) / (1024 * 1024)
}

func floatToString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func waitFor(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}

	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func commandError(err error, ctx context.Context) error {
	if err == nil || isContextStop(err) || isContextStop(ctx.Err()) {
		return nil
	}
	return fmt.Errorf("command failed: %w", err)
}

func finishRecording(err error) error {
	if isContextStop(err) {
		return nil
	}
	return err
}

func isContextStop(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
