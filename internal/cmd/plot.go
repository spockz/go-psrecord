// This file parses recording CSV files and renders CPU and memory charts in graphical or terminal form.

package cmd

import (
	"encoding/csv"
	"fmt"
	"image/color"
	"io"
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
	"gonum.org/v1/plot/vg/draw"
	"gonum.org/v1/plot/vg/vgimg"
	"gonum.org/v1/plot/vg/vgsvg"
)

var (
	inputFiles     []string
	plotPNG        bool
	plotSVG        bool
	plotConsole    bool
	outputBaseName string
	plotLayout     string
)

const (
	layoutCombined = "combined"
	layoutSeparate = "separate"
)

func init() {
	rootCmd.AddCommand(plotCmd)

	plotCmd.Flags().BoolVarP(&plotPNG, "png", "p", false, "write PNG charts")
	plotCmd.Flags().BoolVarP(&plotSVG, "svg", "s", false, "write SVG charts")
	plotCmd.Flags().BoolVarP(&plotConsole, "console", "c", false, "write ASCII charts to the terminal")
	plotCmd.Flags().StringVarP(&outputBaseName, "output", "o", "points", "output base name")
	plotCmd.Flags().StringVar(&plotLayout, "layout", layoutCombined, "image layout: combined (stacked panels in one image) or separate (one file per metric)")
	plotCmd.Flags().StringArrayVarP(&inputFiles, "input", "i", nil, "input CSV as [name:]path; repeat for multiple series")
}

// Plot groups one or more parsed recording series to render together.
type Plot struct {
	plots []PlotData
}

// PlotData holds the display name and samples for a single CSV recording.
type PlotData struct {
	Name      string
	HasIO     bool
	HasIowait bool
	Records   []PlotRecord
}

// PlotRecord represents one sampled row from a psrecord CSV file.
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
	Iowait            float64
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
		if err := validatePlotLayout(plotLayout); err != nil {
			return err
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
	parsed, hasIO, hasIowait, err := parseRecordsWithIO(records)
	if err != nil {
		return PlotData{Name: name}, err
	}
	return PlotData{Name: name, HasIO: hasIO, HasIowait: hasIowait, Records: parsed}, nil
}

func parseCSVRecordsFromFile(path string) ([][]string, error) {
	file, err := os.Open(path) //nolint:gosec // user explicitly supplies CSV input paths via --input
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	reader := csv.NewReader(file)
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1
	return reader.ReadAll()
}

func parseRecords(records [][]string) ([]PlotRecord, error) {
	parsed, _, _, err := parseRecordsWithIO(records)
	return parsed, err
}

func parseRecordsWithIO(records [][]string) ([]PlotRecord, bool, bool, error) {
	parsed := make([]PlotRecord, 0, len(records))
	hasIO := false
	hasIowait := false
	for row, record := range records {
		if row == 0 && len(record) > 0 && strings.TrimPrefix(record[0], "\ufeff") == "elapsed_time" {
			if len(record) >= 9 {
				hasIO = true
			}
			if len(record) == 10 {
				hasIowait = true
			}
			continue
		}
		parsedRecord, err := parseRecord(record)
		if err != nil {
			return parsed, hasIO, hasIowait, fmt.Errorf("record %d: %w", row+1, err)
		}
		if len(record) >= 9 {
			hasIO = true
		}
		if len(record) == 10 {
			hasIowait = true
		}
		parsed = append(parsed, parsedRecord)
	}
	return parsed, hasIO, hasIowait, nil
}

func parseRecord(record []string) (PlotRecord, error) {
	if len(record) != 5 && len(record) != 9 && len(record) != 10 {
		return PlotRecord{}, fmt.Errorf("record has %d fields, expected 5, 9, or 10", len(record))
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
	if len(record) >= 9 {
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
	if len(record) == 10 {
		if plotRecord.Iowait, err = strconv.ParseFloat(record[9], 64); err != nil {
			return PlotRecord{}, fmt.Errorf("iowait: %w", err)
		}
	}
	return plotRecord, nil
}

func validatePlotLayout(layout string) error {
	if layout != layoutCombined && layout != layoutSeparate {
		return fmt.Errorf("invalid --layout %q: expected %q or %q", layout, layoutCombined, layoutSeparate)
	}
	return nil
}

func plotMetricsForData(data Plot) []plotMetric {
	metrics := []plotMetric{cpuMetric, memoryMetric}
	hasIO := false
	hasIowait := false
	for _, plotData := range data.plots {
		if plotData.HasIO {
			hasIO = true
		}
		if plotData.HasIowait {
			hasIowait = true
		}
	}
	if hasIO {
		metrics = append(metrics, ioMetric)
	}
	if hasIowait {
		metrics = append(metrics, iowaitMetric)
	}
	return metrics
}

func doPlotToFile(data Plot) error {
	if err := validatePlotLayout(plotLayout); err != nil {
		return err
	}
	base := normalizeOutputBase(outputBaseName)
	for _, ext := range enabledExtensions() {
		var err error
		if plotLayout == layoutCombined {
			err = saveCombinedPlot(data, base+ext, ext)
		} else {
			err = saveMetricPlots(data, base, ext)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func enabledExtensions() []string {
	var extensions []string
	if plotPNG {
		extensions = append(extensions, ".png")
	}
	if plotSVG {
		extensions = append(extensions, ".svg")
	}
	return extensions
}

func saveCombinedPlot(data Plot, path, extension string) error {
	metrics := plotMetricsForData(data)
	rows := make([][]*plot.Plot, 0, len(metrics))
	var xMin, xMax float64
	hasRange := false

	for i, metric := range metrics {
		chart, err := newMetricPlot(data, metric)
		if err != nil {
			return err
		}
		if i < len(metrics)-1 {
			chart.X.Label.Text = ""
		}
		if !hasRange {
			xMin, xMax = chart.X.Min, chart.X.Max
			hasRange = true
		} else {
			xMin = min(xMin, chart.X.Min)
			xMax = max(xMax, chart.X.Max)
		}
		rows = append(rows, []*plot.Plot{chart})
	}
	for _, row := range rows {
		row[0].X.Min = xMin
		row[0].X.Max = xMax
	}

	width := 16 * vg.Inch
	height := vg.Length(4*len(rows)+1) * vg.Inch
	canvas, writerTo, err := newVectorCanvas(extension, width, height)
	if err != nil {
		return err
	}
	canvas.SetColor(color.White)
	canvas.Fill(vg.Path{
		{Type: vg.MoveComp, Pos: vg.Point{X: canvas.Min.X, Y: canvas.Min.Y}},
		{Type: vg.LineComp, Pos: vg.Point{X: canvas.Max.X, Y: canvas.Min.Y}},
		{Type: vg.LineComp, Pos: vg.Point{X: canvas.Max.X, Y: canvas.Max.Y}},
		{Type: vg.LineComp, Pos: vg.Point{X: canvas.Min.X, Y: canvas.Max.Y}},
		{Type: vg.CloseComp},
	})

	tiles := draw.Tiles{
		Rows:      len(rows),
		Cols:      1,
		PadTop:    vg.Points(12),
		PadBottom: vg.Points(12),
		PadLeft:   vg.Points(12),
		PadRight:  vg.Points(12),
		PadY:      vg.Points(18),
	}
	canvases := plot.Align(rows, tiles, canvas)
	for i, row := range rows {
		row[0].Draw(canvases[i][0])
	}

	file, err := os.Create(path) //nolint:gosec // user explicitly supplies chart output path via --output
	if err != nil {
		return fmt.Errorf("create combined chart %q: %w", path, err)
	}
	if _, err := writerTo.WriteTo(file); err != nil {
		_ = file.Close()
		return fmt.Errorf("write combined chart %q: %w", path, err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close combined chart %q: %w", path, err)
	}
	return nil
}

func newVectorCanvas(extension string, width, height vg.Length) (draw.Canvas, io.WriterTo, error) {
	switch extension {
	case ".png":
		img := vgimg.New(width, height)
		return draw.New(img), vgimg.PngCanvas{Canvas: img}, nil
	case ".svg":
		svg := vgsvg.New(width, height)
		return draw.New(svg), svg, nil
	default:
		return draw.Canvas{}, nil, fmt.Errorf("unsupported chart format %q", extension)
	}
}

func saveMetricPlots(data Plot, base, extension string) error {
	for _, metric := range plotMetricsForData(data) {
		chart, err := newMetricPlot(data, metric)
		if err != nil {
			return err
		}
		path := base + metricFileSuffix(metric) + extension
		if err := chart.Save(16*vg.Inch, 8*vg.Inch, path); err != nil {
			return fmt.Errorf("save %s chart %q: %w", metric, path, err)
		}
	}
	return nil
}

func metricFileSuffix(metric plotMetric) string {
	switch metric {
	case memoryMetric:
		return "-memory"
	case ioMetric:
		return "-io"
	case iowaitMetric:
		return "-iowait"
	default:
		return ""
	}
}

type plotMetric string

const (
	cpuMetric    plotMetric = "CPU"
	memoryMetric plotMetric = "Memory"
	ioMetric     plotMetric = "I/O"
	iowaitMetric plotMetric = "I/O Wait"
)

func newMetricPlot(data Plot, metric plotMetric) (*plot.Plot, error) {
	chart := plot.New()
	chart.Title.Text = string(metric) + " Usage"
	chart.X.Label.Text = "time (s)"
	switch metric {
	case cpuMetric:
		chart.Y.Label.Text = "CPU (%)"
	case memoryMetric:
		chart.Y.Label.Text = "Memory (MB)"
	case ioMetric:
		chart.Y.Label.Text = "I/O (MB)"
	case iowaitMetric:
		chart.Y.Label.Text = "I/O Wait (%)"
		chart.Title.Text = string(metric)
	}

	series := make([]any, 0, len(data.plots)*2)
	for _, plotData := range data.plots {
		if metric == ioMetric {
			if !plotData.HasIO {
				continue
			}
			reads := make(plotter.XYs, 0, len(plotData.Records))
			writes := make(plotter.XYs, 0, len(plotData.Records))
			for _, record := range plotData.Records {
				reads = append(reads, plotter.XY{X: record.ElapsedTime, Y: bytesToMegabytes(record.ReadBytes)})
				writes = append(writes, plotter.XY{X: record.ElapsedTime, Y: bytesToMegabytes(record.WriteBytes)})
			}
			series = append(series, plotData.Name+" read", reads, plotData.Name+" write", writes)
			continue
		}
		if metric == iowaitMetric && !plotData.HasIowait {
			continue
		}

		values := make(plotter.XYs, 0, len(plotData.Records))
		for _, record := range plotData.Records {
			var value float64
			switch metric {
			case memoryMetric:
				value = record.CurrentMemReal
			case iowaitMetric:
				value = record.Iowait
			default:
				value = record.CurrentCPU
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

func metricRecordValue(record PlotRecord, metric plotMetric) float64 {
	switch metric {
	case memoryMetric:
		return record.CurrentMemReal
	case iowaitMetric:
		return record.Iowait
	default:
		return record.CurrentCPU
	}
}

func consoleSeriesForMetric(data Plot, metric plotMetric) ([][]float64, []string) {
	values := make([][]float64, 0, len(data.plots))
	legends := make([]string, 0, len(data.plots))
	for _, plotData := range data.plots {
		if metric == ioMetric {
			if !plotData.HasIO {
				continue
			}
			reads := make([]float64, 0, len(plotData.Records))
			writes := make([]float64, 0, len(plotData.Records))
			for _, record := range plotData.Records {
				reads = append(reads, bytesToMegabytes(record.ReadBytes))
				writes = append(writes, bytesToMegabytes(record.WriteBytes))
			}
			values = append(values, reads, writes)
			legends = append(legends, plotData.Name+" read", plotData.Name+" write")
			continue
		}
		if metric == iowaitMetric && !plotData.HasIowait {
			continue
		}
		series := make([]float64, 0, len(plotData.Records))
		for _, record := range plotData.Records {
			series = append(series, metricRecordValue(record, metric))
		}
		values = append(values, series)
		legends = append(legends, plotData.Name)
	}
	return values, legends
}

func doPlotConsole(data Plot) error {
	width, height := tryGetConsoleSize()
	for _, metric := range plotMetricsForData(data) {
		values, legends := consoleSeriesForMetric(data, metric)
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
