package cmd

import (
	"context"
	"encoding/csv"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/shirou/gopsutil/process"
	"github.com/spf13/cobra"
)

var pid int
var execString string
var logDuration time.Duration
var logInterval time.Duration
var framingTime time.Duration // We really need a better name for this
var includeChildren bool
var logFile string

var recordCmd = &cobra.Command{
	Use:   "record",
	Short: "Record a process",
	Run: func(cmd *cobra.Command, args []string) {
		// 1. See whether we need to attach to a process or spawn a new one
		// 2. If we need to spawn a new process, start it and set the process ID to `pid`.
		//
		//
		// setup writer
		//
		ctx, cancel := context.WithCancel(context.Background())
		//
		csvOut, err := os.Create(logFile)
		if err != nil {
			log.Fatal("Unable to open output")
		}
		w := csv.NewWriter(csvOut)
		defer csvOut.Close()
		w.Write([]string{"elapsed_time", "nproc", "cpu", "mem_real", "mem_virtual"})

		flushBuffersOnFirstStop(w)

		var wg sync.WaitGroup

		if execString != "" && pid == 0 {
			// Launch the exec command
			cmd := exec.Command("sh", "-c", execString)
			if err := cmd.Start(); err != nil {
				log.Fatal(err)
			}
			wg.Go(func() {
				measure(ctx, w, cmd.Process.Pid)
			})
			wg.Go(func() {
				cmd.Wait()
				// After the command is ready stop measuring
				cancel()
			})
		} else if execString != "" && pid != 0 {
			// We got a command to launch and process to measure
			// So we start measuring immediately and optionally delay the command execution
			wg.Go(func() {
				measure(ctx,w, pid)
			})
			// Wait the framing time before launching the exec command
			time.Sleep(framingTime)
			// Launch the exec command
			cmd := exec.Command("sh", "-c", execString)
			if err := cmd.Start(); err != nil {
				log.Fatal(err)
			}

			wg.Go(func() {
				cmd.Wait()
				time.Sleep(framingTime)
				cancel()
			})
		} else {
			// We do need to execute a command so just measure the provided PID. The cobra lib is configured to require either PID or exec
			// to be provided.
			//
			wg.Go(func() {
				measure(ctx, w, pid)
			})
		}


		wg.Wait()

		//
		// 3. Record the process metrics
		// 4. Stop the process and clean up
		// 5. If duration was specified, wait for it to expire and stop the process if we launched it otherwise do nothing
	},
}

func init() {
	recordCmd.Flags().IntVarP(&pid, "pid", "p", 0, "Process ID to attach to")
	recordCmd.Flags().StringVarP(&execString, "exec", "e", "", "Command to execute and, if there is no pid (--pid) specified, also record")
	recordCmd.Flags().DurationVarP(&framingTime, "framing-time", "f", time.Duration(0), "Duration to wait before executing the `exec` command after starting recording and how long to continue recording after the `exec` command has finished. E.g. 5s")
	recordCmd.Flags().DurationVarP(&logDuration, "duration", "d", time.Duration(0), "Duration to record in seconds, 0 for indefinite. E.g. 30s, 1h, etc.")
	recordCmd.Flags().DurationVarP(&logInterval, "interval", "i", 1*time.Second, "Interval between each measurement (attempted upper bound), e.g. 1s, 5s, etc.")
	recordCmd.Flags().BoolVarP(&includeChildren, "include-children", "c", false, "Include child processes in the CPU and memory usage recording")
	recordCmd.Flags().StringVarP(&logFile, "log-file", "l", "output.csv", "File to write the log to")
	recordCmd.MarkFlagsOneRequired("pid", "exec")
	rootCmd.AddCommand(recordCmd)
}

func measure(ctx context.Context, w *csv.Writer, watchPid int) {
	//virtualMem is not supported yet
	virtualMem := float64(0)

	var monitoringStart = time.Now()
	var prevCPU float64 = -1

	for {
		select {
		case <-ctx.Done():
			w.Flush()
			return
		default:
			measurementMonitoringStart := time.Now()
			if logDuration != 0 && time.Since(monitoringStart) > logDuration {
				break
			}
			cpuTotal, childrenCount, memRss, err := extractCPUTimeAndMemoryFromProcess(watchPid, includeChildren)
			timeSinceStart := time.Since(monitoringStart)
			if err != nil {
				panic(err)
			}

			var cpuNow float64 = 0
			if prevCPU != -1 {
				cpuNow = (cpuTotal - prevCPU)
				prevCPU = cpuTotal
			} else {
				prevCPU = (cpuTotal)
			}

			w.Write([]string{floatToString((timeSinceStart.Seconds())), strconv.Itoa(childrenCount), floatToString(cpuNow), strconv.FormatUint(memRss, 10), floatToString(virtualMem)})
			// w.Flush()

			fmt.Printf("Elapsed Time: %s, CPU Total: %f, CPU Now: %f, childrenCount: %d, Mem: %d\n", timeSinceStart, cpuTotal, cpuNow, childrenCount, memRss)
			measurementExpiredTime := time.Since(measurementMonitoringStart)
			delayTime := logInterval - measurementExpiredTime
			time.Sleep(delayTime)
			fmt.Printf("Measuring took %s, delaying for %s\r\n", measurementExpiredTime, delayTime)
		}

	}
}

func extractCPUTimeAndMemoryFromProcess(pid int, includeChildren bool) (float64, int, uint64, error) {
	processes, err := process.Processes()
	if err != nil {
		panic(err)
	}

	var watchedProcess *process.Process
	for _, p := range processes {
		if p.Pid == int32(pid) {
			watchedProcess = p
			break
		}
	}

	if watchedProcess == nil {
		return 0, 0, 0, fmt.Errorf("Process with PID %d not found\r\n", pid)
	}

	children, err := watchedProcess.Children()
	if err != nil {
		children = []*process.Process{}
	}
	childrenCPU := 0.0
	childrenCount := len(children)
	childrenMemory := uint64(0)
	if includeChildren {
		for _, child := range children {
			fmt.Printf("child: %v\n", child)
			childCPU, childCount, childMemory, err := extractCPUTimeAndMemoryFromProcess(int(child.Pid), includeChildren)
			if err != nil {
				return 0, 0, 0, err
			}
			childrenCPU += childCPU
			childrenCount += childCount
			childrenMemory += childMemory
		}
	}

	cpuTimes, err := watchedProcess.Times()
	if err != nil {
		return 0, 0, 0, err
	}
	memInfo, err := watchedProcess.MemoryInfo()
	if err != nil {
		return 0, 0, 0, err
	}

	return cpuTimes.Total() + childrenCPU, childrenCount, memInfo.RSS + childrenMemory, nil
}

func floatToString(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func flushBuffersOnFirstStop(w *csv.Writer) {
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		for sig := range sigs {
			fmt.Printf("Received %s, gracefully flushing buffers before closing\r\n", sig)
			// todo, should this also manually close the executed script?
			w.Flush()
			signal.Stop(sigs)
			os.Exit(0)
		}
	}()

}
