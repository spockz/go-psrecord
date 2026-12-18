// This file parses recording CSV files and renders CPU and memory charts in graphical or terminal form.
package cmd

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/guptarohit/asciigraph"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"gonum.org/v1/plot"
	"gonum.org/v1/plot/plotter"
	"gonum.org/v1/plot/plotutil"
	"gonum.org/v1/plot/vg"
)

var (
	inputFiles     []string
	plotPNG        bool
	plotSVG        bool
	plotConsole    bool
	outputBaseName string
)

func init() {
	rootCmd.AddCommand(plotCmd)

	plotCmd.Flags().BoolVarP(&plotPNG, "png", "p", false, "write PNG charts")
	plotCmd.Flags().BoolVarP(&plotSVG, "svg", "s", false, "write SVG charts")
	plotCmd.Flags().BoolVarP(&plotConsole, "console", "c", false, "write ASCII charts to the terminal")
	plotCmd.Flags().StringVarP(&outputBaseName, "output", "o", "points", "output base name")
	plotCmd.Flags().StringArrayVarP(&inputFiles, "input", "i", nil, "input CSV as [name:]path; repeat for multiple series")
}

type Plot struct {
	plots []PlotData
}

type PlotData struct {
	Name    string
	Records []PlotRecord
}

type PlotRecord struct {
	ElapsedTime       float64
	NProcesses        int
	CurrentCPU        float64
	CurrentMemReal    float64
	CurrentMemVirtual float64
	ReadCount         uint64
	WriteCount        uint64
	ReadBytes         uint64
	WriteBytes        uint64
}

var plotCmd = &cobra.Command{
	Use:   "plot",
	Short: "Plot recorded CSV files as PNG, SVG, or terminal ASCII",
	RunE: func(_ *cobra.Command, _ []string) error {
		if len(inputFiles) == 0 {
			return fmt.Errorf("at least one --input is required")
		}
		if !plotPNG && !plotSVG && !plotConsole {
			return fmt.Errorf("at least one output format is required (--png, --svg, or --console)")
		}

		data, err := parseInputs(inputFiles)
		if err != nil {
			return err
		}
		if plotPNG || plotSVG {
			if err := doPlotToFile(data); err != nil {
				return err
			}
		}
		if plotConsole {
			return doPlotConsole(data)
		}
		return nil
	},
}

func parseInputs(inputs []string) (Plot, error) {
	plots := make([]PlotData, 0, len(inputs))
	for _, input := range inputs {
		plotData, err := parsePlotData(input)
		if err != nil {
			return Plot{}, fmt.Errorf("parse input %q: %w", input, err)
		}
		plots = append(plots, plotData)
	}
	return Plot{plots: plots}, nil
}

func parsePlotData(input string) (PlotData, error) {
	name, path := extractNameAndPath(input)
	if path == "" {
		return PlotData{Name: name}, fmt.Errorf("input path is empty")
	}
	records, err := parseCSVRecordsFromFile(path)
	if err != nil {
		return PlotData{Name: name}, err
	}
	parsed, err := parseRecords(records)
	if err != nil {
		return PlotData{Name: name}, err
	}
	return PlotData{Name: name, Records: parsed}, nil
}

func parseCSVRecordsFromFile(path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1
	return reader.ReadAll()
}

func parseRecords(records [][]string) ([]PlotRecord, error) {
	parsed := make([]PlotRecord, 0, len(records))
	for row, record := range records {
		if row == 0 && len(record) > 0 && strings.TrimPrefix(record[0], "\ufeff") == "elapsed_time" {
			continue
		}
		parsedRecord, err := parseRecord(record)
		if err != nil {
			return parsed, fmt.Errorf("record %d: %w", row+1, err)
		}
		parsed = append(parsed, parsedRecord)
	}
	return parsed, nil
}

func parseRecord(record []string) (PlotRecord, error) {
	if len(record) != 5 && len(record) != 9 {
		return PlotRecord{}, fmt.Errorf("record has %d fields, expected 5 or 9", len(record))
	}

	plotRecord := PlotRecord{}
	var err error
	if plotRecord.ElapsedTime, err = strconv.ParseFloat(record[0], 64); err != nil {
		return PlotRecord{}, fmt.Errorf("elapsed_time: %w", err)
	}
	if plotRecord.NProcesses, err = strconv.Atoi(record[1]); err != nil {
		return PlotRecord{}, fmt.Errorf("nproc: %w", err)
	}
	if plotRecord.CurrentCPU, err = strconv.ParseFloat(record[2], 64); err != nil {
		return PlotRecord{}, fmt.Errorf("cpu: %w", err)
	}
	if plotRecord.CurrentMemReal, err = strconv.ParseFloat(record[3], 64); err != nil {
		return PlotRecord{}, fmt.Errorf("mem_real: %w", err)
	}
	if plotRecord.CurrentMemVirtual, err = strconv.ParseFloat(record[4], 64); err != nil {
		return PlotRecord{}, fmt.Errorf("mem_virtual: %w", err)
	}
	if len(record) == 9 {
		if plotRecord.ReadCount, err = strconv.ParseUint(record[5], 10, 64); err != nil {
			return PlotRecord{}, fmt.Errorf("read_count: %w", err)
		}
		if plotRecord.WriteCount, err = strconv.ParseUint(record[6], 10, 64); err != nil {
			return PlotRecord{}, fmt.Errorf("write_count: %w", err)
		}
		if plotRecord.ReadBytes, err = strconv.ParseUint(record[7], 10, 64); err != nil {
			return PlotRecord{}, fmt.Errorf("read_bytes: %w", err)
		}
		if plotRecord.WriteBytes, err = strconv.ParseUint(record[8], 10, 64); err != nil {
			return PlotRecord{}, fmt.Errorf("write_bytes: %w", err)
		}
	}
	return plotRecord, nil
}

func doPlotToFile(data Plot) error {
	base := normalizeOutputBase(outputBaseName)
	if plotPNG {
		if err := saveMetricPlots(data, base, ".png"); err != nil {
			return err
		}
	}
	if plotSVG {
		if err := saveMetricPlots(data, base, ".svg"); err != nil {
			return err
		}
	}
	return nil
}

func saveMetricPlots(data Plot, base, extension string) error {
	for _, metric := range []plotMetric{cpuMetric, memoryMetric} {
		chart, err := newMetricPlot(data, metric)
		if err != nil {
			return err
		}
		suffix := ""
		if metric == memoryMetric {
			suffix = "-memory"
		}
		path := base + suffix + extension
		if err := chart.Save(16*vg.Inch, 8*vg.Inch, path); err != nil {
			return fmt.Errorf("save %s chart %q: %w", metric, path, err)
		}
	}
	return nil
}

type plotMetric string

const (
	cpuMetric    plotMetric = "CPU"
	memoryMetric plotMetric = "memory"
)

func newMetricPlot(data Plot, metric plotMetric) (*plot.Plot, error) {
	chart := plot.New()
	chart.Title.Text = string(metric) + " Usage"
	chart.X.Label.Text = "time (s)"
	if metric == cpuMetric {
		chart.Y.Label.Text = "CPU (%)"
	} else {
		chart.Y.Label.Text = "Memory (MB)"
	}

	series := make([]any, 0, len(data.plots)*2)
	for _, plotData := range data.plots {
		values := make(plotter.XYs, 0, len(plotData.Records))
		for _, record := range plotData.Records {
			value := record.CurrentCPU
			if metric == memoryMetric {
				value = record.CurrentMemReal
			}
			values = append(values, plotter.XY{X: record.ElapsedTime, Y: value})
		}
		series = append(series, plotData.Name, values)
	}
	if err := plotutil.AddLinePoints(chart, series...); err != nil {
		return nil, err
	}
	return chart, nil
}

func doPlotConsole(data Plot) error {
	width, height := tryGetConsoleSize()
	for _, metric := range []plotMetric{cpuMetric, memoryMetric} {
		values := make([][]float64, 0, len(data.plots))
		legends := make([]string, 0, len(data.plots))
		for _, plotData := range data.plots {
			series := make([]float64, 0, len(plotData.Records))
			for _, record := range plotData.Records {
				value := record.CurrentCPU
				if metric == memoryMetric {
					value = record.CurrentMemReal
				}
				series = append(series, value)
			}
			values = append(values, series)
			legends = append(legends, plotData.Name)
		}
		graph := asciigraph.PlotMany(values,
			asciigraph.Precision(2),
			asciigraph.SeriesColors(asciiGraphColors...),
			asciigraph.SeriesLegends(legends...),
			asciigraph.Caption(string(metric)+" Usage"),
			asciigraph.LowerBound(0),
			asciigraph.Width(max(20, width-8)),
			asciigraph.Height(max(5, height-8)),
		)
		fmt.Println(graph)
	}
	return nil
}

func extractNameAndPath(input string) (string, string) {
	if name, path, found := strings.Cut(input, ":"); found {
		return name, path
	}
	base := filepath.Base(input)
	return strings.TrimSuffix(base, filepath.Ext(base)), input
}

func normalizeOutputBase(base string) string {
	if base == "" {
		return "points"
	}
	extension := strings.ToLower(filepath.Ext(base))
	if extension == ".png" || extension == ".svg" {
		return strings.TrimSuffix(base, filepath.Ext(base))
	}
	return base
}

func tryGetConsoleSize() (int, int) {
	if !term.IsTerminal(0) {
		return 80, 24
	}
	width, height, err := term.GetSize(0)
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}
	return width, height
}

var asciiGraphColors = []asciigraph.AnsiColor{
	asciigraph.Red,
	asciigraph.Blue,
	asciigraph.Green,
	asciigraph.Yellow,
	asciigraph.Cyan,
	asciigraph.Magenta,
}
