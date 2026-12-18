// This file verifies process sampling and recording behavior without depending on external processes.
package cmd

import (
	"context"
	"encoding/csv"
	"os"
	"strings"
	"testing"
	"time"
)

func TestExtractCPUTimeAndMemoryFromProcess(t *testing.T) {
	cpuTime, processCount, memory, err := extractCPUTimeAndMemoryFromProcess(os.Getpid(), false)
	if err != nil {
		t.Fatalf("extractCPUTimeAndMemoryFromProcess returned an unexpected error: %v", err)
	}
	if cpuTime < 0 || processCount != 1 || memory == 0 {
		t.Fatalf("unexpected process metrics: cpu=%v processes=%d memory=%d", cpuTime, processCount, memory)
	}

	if _, _, _, err := extractCPUTimeAndMemoryFromProcess(-1, false); err == nil {
		t.Fatal("extractCPUTimeAndMemoryFromProcess accepted an invalid PID")
	}
}

func TestFloatToString(t *testing.T) {
	tests := map[float64]string{
		1:          "1",
		1.23:       "1.23",
		0:          "0",
		-5.5:       "-5.5",
		1.23456789: "1.23456789",
		0.00001:    "0.00001",
	}
	for input, want := range tests {
		if got := floatToString(input); got != want {
			t.Errorf("floatToString(%v) = %q, want %q", input, got, want)
		}
	}
}

func TestRunRecordWithCommand(t *testing.T) {
	path := t.TempDir() + "/records.csv"
	err := runRecord(context.Background(), recordConfig{
		ExecString: "sleep 0.15",
		Interval:   5 * time.Millisecond,
		IncludeIO:  true,
		LogFile:    path,
	})
	if err != nil {
		t.Fatalf("runRecord returned an unexpected error: %v", err)
	}

	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(file).ReadAll()
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) < 2 || len(records[0]) != 9 || len(records[1]) != 9 {
		t.Fatalf("recorded CSV has unexpected shape: %#v", records)
	}
	if records[0][0] != "elapsed_time" || records[0][5] != "read_count" {
		t.Fatalf("recorded CSV has unexpected header: %v", records[0])
	}
}

func TestRunRecordDuration(t *testing.T) {
	path := t.TempDir() + "/records.csv"
	started := time.Now()
	err := runRecord(context.Background(), recordConfig{
		PID:      os.Getpid(),
		Duration: 30 * time.Millisecond,
		Interval: 5 * time.Millisecond,
		LogFile:  path,
	})
	if err != nil {
		t.Fatalf("runRecord returned an unexpected error: %v", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("duration-limited recording took too long: %v", elapsed)
	}

	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(contents), "elapsed_time,nproc,cpu,mem_real,mem_virtual\n") {
		t.Fatalf("recorded CSV has unexpected header: %q", contents)
	}
}

func TestValidateRecordConfig(t *testing.T) {
	if err := validateRecordConfig(recordConfig{LogFile: "out.csv"}); err == nil {
		t.Fatal("validateRecordConfig accepted a config without a target")
	}
	if err := validateRecordConfig(recordConfig{PID: 1, Interval: -time.Second, LogFile: "out.csv"}); err == nil {
		t.Fatal("validateRecordConfig accepted a negative interval")
	}
	if err := validateRecordConfig(recordConfig{ExecString: "true", FramingTime: time.Second, LogFile: "out.csv"}); err == nil {
		t.Fatal("validateRecordConfig accepted framing-time without a watched PID")
	}
}
