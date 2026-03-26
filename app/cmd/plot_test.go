package cmd

import (
	"fmt"
	"reflect"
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

	for _, tt := range tests {
		name, path := extractNameAndPath(tt.input)
		if name != tt.name || path != tt.path {
			t.Errorf("extractNameAndPath(%q) = (%q, %q), want (%q, %q)", tt.input, name, path, tt.name, tt.path)
		}
	}
}

func TestParseRecord(t *testing.T) {
	tests := []struct {
		input  []string
		record PlotRecord
		err    error
	}{
		{
			input: []string{"0.0", "1", "0.0", "0.0", "0.0", "1", "1", "1", "1"},
			record: PlotRecord{
				ElapsedTime:       0.0,
				NProcesses:        1,
				CurrentCPU:        0.0,
				CurrentMemReal:    0.0,
				CurrentMemVirtual: 0.0,
				ReadCount:         1,
				WriteCount:        1,
				ReadBytes:         1,
				WriteBytes:        1,
			},
		},
		{
			input: []string{"0.0", "4", "0.0", "0.0", "0.0"},
			record: PlotRecord{
				ElapsedTime:       0.0,
				NProcesses:        4,
				CurrentCPU:        0.0,
				CurrentMemReal:    0.0,
				CurrentMemVirtual: 0.0,
			},
		},
		{
			input: []string{"0.0", "0.0", "0.0"},
			err:   fmt.Errorf("record has 3 fields, expected at least 5"),
		},
	}

	for _, tt := range tests {
		record, err := parseRecord(tt.input)
		if !reflect.DeepEqual(record, tt.record) || !reflect.DeepEqual(err, tt.err) {
			t.Errorf("parseRecord(%v) = (%v, %v), want (%v, %v)", tt.input, record, err, tt.record, tt.err)
		}
	}
}

func TestParseRecords(t *testing.T) {
	tests := []struct {
		input   [][]string
		records []PlotRecord
		err     error
	}{
		{
			input: [][]string{{"0.0", "1", "0.0", "0.0", "0.0", "1", "1", "1", "1"}, {"0.0", "1", "0.0", "0.0", "0.0", "1", "1", "1", "1"}},
			records: []PlotRecord{
				{
					ElapsedTime:       0.0,
					NProcesses:        1,
					CurrentCPU:        0.0,
					CurrentMemReal:    0.0,
					CurrentMemVirtual: 0.0,
					ReadCount:         1,
					WriteCount:        1,
					ReadBytes:         1,
					WriteBytes:        1,
				},
				{
					ElapsedTime:       0.0,
					NProcesses:        1,
					CurrentCPU:        0.0,
					CurrentMemReal:    0.0,
					CurrentMemVirtual: 0.0,
					ReadCount:         1,
					WriteCount:        1,
					ReadBytes:         1,
					WriteBytes:        1,
				},
			},
		},
		{
			input:   [][]string{{"0.0", "5", "0.0", "0.0"}},
			records: []PlotRecord{},
			err:     fmt.Errorf("record has 4 fields, expected at least 5"),
		},
		{
			input: [][]string{{"elapsed_time", "nproc", "cpu", "mem_real", "mem_virtual"},
				{"0.0", "2", "54.0", "0.0", "0.0", "0.0"}},
			records: []PlotRecord{PlotRecord{NProcesses: 2, CurrentCPU: 54.0}},
		},
	}

	for _, tt := range tests {
		records, err := parseRecords(tt.input)
		if !reflect.DeepEqual(records, tt.records) || !reflect.DeepEqual(err, tt.err) {
			t.Errorf("parseRecords(%v) = (%v, %v), want (%v, %v)", tt.input, records, err, tt.records, tt.err)
		}
	}
}
