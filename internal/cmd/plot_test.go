// This file verifies CSV parsing and chart output so CLI updates do not regress recorded data handling.
package cmd

import (
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExtractNameAndPath(t *testing.T) {
	tests := []struct {
		input string
		name  string
		path  string
	}{
		{input: "file.txt", name: "file", path: "file.txt"},
		{input: "dir/file.txt", name: "file", path: "dir/file.txt"},
		{input: "plot:file.txt", name: "plot", path: "file.txt"},
		{input: "plot:dir/file.txt", name: "plot", path: "dir/file.txt"},
	}

	for _, test := range tests {
		name, path := extractNameAndPath(test.input)
		if name != test.name || path != test.path {
			t.Errorf("extractNameAndPath(%q) = (%q, %q), want (%q, %q)", test.input, name, path, test.name, test.path)
		}
	}
}

func TestParseRecord(t *testing.T) {
	withIowait := []string{"0.0", "2", "10.5", "100.0", "50.0", "1", "2", "300", "400", "3.25"}
	withIO := []string{"0.0", "2", "10.5", "100.0", "50.0", "1", "2", "300", "400"}
	withoutIO := []string{"1.0", "1", "5.2", "110.0", "55.0"}

	record, err := parseRecord(withIowait)
	if err != nil {
		t.Fatalf("parseRecord with iowait returned an unexpected error: %v", err)
	}
	wantIowait := PlotRecord{ElapsedTime: 0, NProcesses: 2, CurrentCPU: 10.5, CurrentMemReal: 100, CurrentMemVirtual: 50, ReadCount: 1, WriteCount: 2, ReadBytes: 300, WriteBytes: 400, Iowait: 3.25}
	if !reflect.DeepEqual(record, wantIowait) {
		t.Fatalf("parseRecord(%v) = %#v, want %#v", withIowait, record, wantIowait)
	}

	record, err = parseRecord(withIO)
	if err != nil {
		t.Fatalf("parseRecord returned an unexpected error: %v", err)
	}
	want := PlotRecord{ElapsedTime: 0, NProcesses: 2, CurrentCPU: 10.5, CurrentMemReal: 100, CurrentMemVirtual: 50, ReadCount: 1, WriteCount: 2, ReadBytes: 300, WriteBytes: 400}
	if !reflect.DeepEqual(record, want) {
		t.Fatalf("parseRecord(%v) = %#v, want %#v", withIO, record, want)
	}

	record, err = parseRecord(withoutIO)
	if err != nil {
		t.Fatalf("parseRecord without I/O returned an unexpected error: %v", err)
	}
	if record.ElapsedTime != 1 || record.NProcesses != 1 || record.CurrentMemReal != 110 {
		t.Fatalf("parseRecord without I/O returned %#v", record)
	}

	if _, err := parseRecord([]string{"0", "1", "2", "3", "4", "5"}); err == nil {
		t.Fatal("parseRecord accepted a partial I/O record")
	}
	if _, err := parseRecord([]string{"0", "1", "2"}); err == nil {
		t.Fatal("parseRecord accepted a short record")
	}
}

func TestParseRecords(t *testing.T) {
	records, err := parseRecords([][]string{
		{"elapsed_time", "nproc", "cpu", "mem_real", "mem_virtual"},
		{"0.0", "1", "10.0", "2.0", "3.0"},
	})
	if err != nil {
		t.Fatalf("parseRecords returned an unexpected error: %v", err)
	}
	if len(records) != 1 || records[0].CurrentCPU != 10 {
		t.Fatalf("parseRecords returned %#v", records)
	}

	partial, err := parseRecords([][]string{
		{"0.0", "1", "10.0", "2.0", "3.0"},
		{"bad"},
	})
	if err == nil || len(partial) != 1 || !strings.Contains(err.Error(), "record 2") {
		t.Fatalf("parseRecords returned records=%#v, err=%v", partial, err)
	}
}

func TestParsePlotData(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "records.csv")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := csv.NewWriter(file)
	rows := [][]string{
		{"elapsed_time", "nproc", "cpu", "mem_real", "mem_virtual", "read_count", "write_count", "read_bytes", "write_bytes"},
		{"0", "1", "2.5", "3", "4", "5", "6", "7", "8"},
	}
	if err := writer.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	plotData, err := parsePlotData("sample:" + path)
	if err != nil {
		t.Fatalf("parsePlotData returned an unexpected error: %v", err)
	}
	if !plotData.HasIO || plotData.HasIowait || plotData.Name != "sample" || len(plotData.Records) != 1 || plotData.Records[0].ReadBytes != 7 {
		t.Fatalf("parsePlotData returned %#v", plotData)
	}

	_, err = parsePlotData("missing:" + filepath.Join(directory, "missing.csv"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("parsePlotData missing file error = %v, want os.ErrNotExist", err)
	}
}

func TestValidatePlotLayout(t *testing.T) {
	if err := validatePlotLayout(layoutCombined); err != nil {
		t.Fatalf("validatePlotLayout(%q) returned unexpected error: %v", layoutCombined, err)
	}
	if err := validatePlotLayout(layoutSeparate); err != nil {
		t.Fatalf("validatePlotLayout(%q) returned unexpected error: %v", layoutSeparate, err)
	}
	if err := validatePlotLayout("merged"); err == nil {
		t.Fatal("validatePlotLayout accepted an invalid layout")
	}
}

func TestPlotOutputNames(t *testing.T) {
	directory := t.TempDir()
	oldBase, oldPNG, oldSVG, oldLayout := outputBaseName, plotPNG, plotSVG, plotLayout
	t.Cleanup(func() {
		outputBaseName, plotPNG, plotSVG, plotLayout = oldBase, oldPNG, oldSVG, oldLayout
	})

	data := Plot{plots: []PlotData{{
		Name:      "sample",
		HasIO:     true,
		HasIowait: true,
		Records:   []PlotRecord{{ElapsedTime: 0, CurrentCPU: 1, CurrentMemReal: 2, ReadBytes: 1024, WriteBytes: 2048, Iowait: 1.5}},
	}}}

	t.Run("combined", func(t *testing.T) {
		outputBaseName = filepath.Join(directory, "combined")
		plotPNG = true
		plotSVG = true
		plotLayout = layoutCombined
		if err := doPlotToFile(data); err != nil {
			t.Fatalf("doPlotToFile returned an unexpected error: %v", err)
		}
		for _, path := range []string{
			filepath.Join(directory, "combined.png"),
			filepath.Join(directory, "combined.svg"),
		} {
			if info, err := os.Stat(path); err != nil || info.Size() == 0 {
				t.Errorf("output %q is missing or empty: %v", path, err)
			}
		}
		for _, path := range []string{
			filepath.Join(directory, "combined-memory.png"),
			filepath.Join(directory, "combined-io.png"),
		} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("unexpected separate output %q in combined layout: %v", path, err)
			}
		}
	})

	t.Run("separate", func(t *testing.T) {
		outputBaseName = filepath.Join(directory, "usage")
		plotPNG = true
		plotSVG = true
		plotLayout = layoutSeparate
		if err := doPlotToFile(data); err != nil {
			t.Fatalf("doPlotToFile returned an unexpected error: %v", err)
		}
		for _, path := range []string{
			filepath.Join(directory, "usage.png"),
			filepath.Join(directory, "usage-memory.png"),
			filepath.Join(directory, "usage-io.png"),
			filepath.Join(directory, "usage-iowait.png"),
			filepath.Join(directory, "usage.svg"),
			filepath.Join(directory, "usage-memory.svg"),
			filepath.Join(directory, "usage-io.svg"),
			filepath.Join(directory, "usage-iowait.svg"),
		} {
			if info, err := os.Stat(path); err != nil || info.Size() == 0 {
				t.Errorf("output %q is missing or empty: %v", path, err)
			}
		}
	})
}
