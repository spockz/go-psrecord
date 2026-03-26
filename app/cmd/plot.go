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

var inputFiles []string
var plotPNG bool
var plotSVG bool
var plotConsole bool
var outputBaseName string

func init() {
	rootCmd.AddCommand(plotCmd)

	plotCmd.Flags().BoolVarP(&plotPNG, "png", "p", false, "output as PNG")
	plotCmd.Flags().BoolVarP(&plotSVG, "svg", "s", false, "output as SVG")
	plotCmd.Flags().BoolVarP(&plotConsole, "console", "c", false, "output as console ASCII")
	plotCmd.Flags().StringVarP(&outputBaseName, "output", "o", "", "output base name (without extension)")

	plotCmd.Flags().StringArrayVarP(&inputFiles, "input", "i", []string{}, "input files (can be repeated)")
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
	ReadCount         int
	WriteCount        int
	ReadBytes         int
	WriteBytes        int
}

var plotCmd = &cobra.Command{
	Use:   "plot",
	Short: "Plot recorded log files to PNG, SVG, or ASCII for the terminal",

	Run: func(cmd *cobra.Command, args []string) {
		if len(inputFiles) == 0 {
			fmt.Println("No input files provided")
			return
		}

		plot, error := parseInputs(inputFiles)
		if error != nil {
			fmt.Println(error)
			return
		}

		if plotPNG || plotSVG {
			doPlotToFile(plot)
		}
		if plotConsole {
			doPlotConsole(plot)
		}

	},
}

func parseInputs(inputs []string) (Plot, error) {
	plots := make([]PlotData, 0, len(inputs))

	var err error
	for _, input := range inputs {
		var pd PlotData
		pd, err = parsePlotData(input)
		plots = append(plots, pd)
		if err != nil {
			break
		}
	}
	return Plot{plots: plots}, err
}

func parsePlotData(input string) (PlotData, error) {
	// if input contains a colon split into name and path.
	// use the name as the plot title and the path as the input file.
	name, path := extractNameAndPath(input)
	records, err := parseCSVRecordsFromFile(path)
	if err != nil {
		return PlotData{}, err
	}

	parsed, err := parseRecords(records)
	if err != nil {
		return PlotData{}, err
	}

	// golang parse csv from file
	return PlotData{Name: name, Records: parsed}, nil
}

func parseCSVRecordsFromFile(path string) ([][]string, error) {
	file, err := os.Open(path)
	if err != nil {
		return [][]string{}, err
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.TrimLeadingSpace = true
	return reader.ReadAll()
}

// Parses records as far as it could and returns the latest error in parsing
func parseRecords(records [][]string) ([]PlotRecord, error) {
	parsed := make([]PlotRecord, 0, len(records))
	for i, record := range records {

		if i == 0 && len(record) >= 1 && record[0] == "elapsed_time" {
			continue
		}
		parsedRecord, err := parseRecord(record)
		if err != nil {
			return parsed, err
		}
		parsed = append(parsed, parsedRecord)
	}
	return parsed, nil
}

// Parse a single record into a PlotRecord. Returns an error if the record is malformed.
func parseRecord(record []string) (PlotRecord, error) {
	if len(record) < 5 {
		return PlotRecord{}, fmt.Errorf("record has %d fields, expected at least 5", len(record))
	}

	plotRecord := PlotRecord{}

	elapsedTime, err := strconv.ParseFloat(record[0], 64)
	if err != nil {
		return plotRecord, err
	}
	plotRecord.ElapsedTime = elapsedTime

	nProcesses, err := strconv.Atoi(record[1])
	if err != nil {
		return PlotRecord{}, err
	}
	plotRecord.NProcesses = nProcesses

	currentCPU, err := strconv.ParseFloat(record[2], 64)
	if err != nil {
		return plotRecord, err
	}
	plotRecord.CurrentCPU = currentCPU

	currentMemReal, err := strconv.ParseFloat(record[3], 64)
	if err != nil {
		return plotRecord, err
	}
	plotRecord.CurrentMemReal = currentMemReal

	currentMemVirtual, err := strconv.ParseFloat(record[4], 64)
	if err != nil {
		return plotRecord, err
	}
	plotRecord.CurrentMemVirtual = currentMemVirtual

	if len(record) >= 8 {
		readCount, err := strconv.Atoi(record[5])
		if err != nil {
			return plotRecord, err
		}
		plotRecord.ReadCount = readCount
		writeCount, err := strconv.Atoi(record[6])
		if err != nil {
			return plotRecord, err
		}
		plotRecord.WriteCount = writeCount

		readBytes, err := strconv.Atoi(record[7])
		if err != nil {
			return plotRecord, err
		}
		plotRecord.ReadBytes = readBytes
		writeBytes, err := strconv.Atoi(record[8])
		if err != nil {
			return plotRecord, err
		}
		plotRecord.WriteBytes = writeBytes
	}

	return plotRecord, nil
}

func doPlotToFile(data Plot) {
	p := plot.New()

	// TODO wire the output file name
	// TODO wire the memory usage as well

	p.Title.Text = "CPU Usage"
	p.X.Label.Text = "time (s)"
	p.Y.Label.Text = "CPU (cores)"

	some := []any{}
	for _, plotData := range data.plots {
		cpuUsageSeries := make(plotter.XYs, 0, len(plotData.Records))
		for _, record := range plotData.Records {
			cpuUsageSeries = append(cpuUsageSeries, plotter.XY{X: record.ElapsedTime, Y: record.CurrentCPU})
		}
		some = append(some, plotData.Name, cpuUsageSeries)
	}

	err := plotutil.AddLinePoints(p, some...)

	if err != nil {
		panic(err)
	}

	// Save the plot to a PNG file.
	if plotPNG {
		if err := p.Save(16*vg.Inch, 8*vg.Inch, "points.png"); err != nil {
			panic(err)
		}
	}
	if plotSVG {
		if err := p.Save(16*vg.Inch, 8*vg.Inch, "points.svg"); err != nil {
			panic(err)
		}
	}
}

func doPlotSvg(plot Plot) {

}

func doPlotConsole(plot Plot) {
	legends := make([]string, 0, len(plot.plots))
	cpuData := make([][]float64, 0, len(plot.plots))
	for _, plotData := range plot.plots {
		legends = append(legends, plotData.Name)

		cpuUsageSeries := make([]float64, 0, len(plotData.Records))
		for _, record := range plotData.Records {
			cpuUsageSeries = append(cpuUsageSeries, record.CurrentCPU)
		}
		cpuData = append(cpuData, cpuUsageSeries)
	}
	width, height := tryGetConsoleSize()
	// AsciiGraph only uses the above value to determine the exact dimenions of the cpuGraph
	// and then tacks on the x and y axis labels and legend. So ideally we should subtract
	// the height of the legend (kind of fixed) and the widhh of the y values which is dynamic
	// based on the biggest value in the data set.
	graphWidth := width - 8
	graphHeight := height - 5 - 3 // Subtract 5 for the height of the legend, and 3 for the new terminal line+padding at bottom and top
	cpuGraph := asciigraph.PlotMany(cpuData,
		asciigraph.Precision(2),
		asciigraph.SeriesColors(assciiGraphColors...),
		asciigraph.SeriesLegends(legends...),
		asciigraph.Caption("CPU Usage"),
		asciigraph.LowerBound(0),
		asciigraph.Width(graphWidth),
		asciigraph.Height(graphHeight),
	)
	fmt.Println(cpuGraph)
}

func extractNameAndPath(input string) (string, string) {
	if !strings.Contains(input, ":") {
		// if input contains a colon split into name and path
		base := filepath.Base(input)
		name := strings.TrimSuffix(base, filepath.Ext(base))
		return name, input
	} else {
		parts := strings.SplitN(input, ":", 2)
		return parts[0], parts[1]
	}
}

// Gets the size of the console or defaults to the values for asciigraph to figure it out
func tryGetConsoleSize() (int, int) {
	if !term.IsTerminal(0) {
		return 0, 0
	} else {
		width, height, err := term.GetSize(0)
		if err != nil {
			return 0, 0
		}
		return width, height
	}
}

var assciiGraphColors = []asciigraph.AnsiColor{
	asciigraph.IndianRed,
	asciigraph.MintCream,
	asciigraph.MistyRose,
	asciigraph.Moccasin,
	asciigraph.NavajoWhite,
	asciigraph.Navy,
	asciigraph.OldLace,
	asciigraph.Olive,
	asciigraph.OliveDrab,
	asciigraph.Orange,
	asciigraph.OrangeRed,
	asciigraph.Orchid,
	asciigraph.PaleGoldenrod,
	asciigraph.PaleGreen,
	asciigraph.PaleTurquoise,
	asciigraph.PaleVioletRed,
	asciigraph.PapayaWhip,
	asciigraph.PeachPuff,
	asciigraph.Peru,
	asciigraph.Pink,
	asciigraph.Plum,
	asciigraph.PowderBlue,
	asciigraph.Purple,
	asciigraph.Red,
	asciigraph.RosyBrown,
	asciigraph.RoyalBlue,
	asciigraph.SaddleBrown,
	asciigraph.Salmon,
	asciigraph.SandyBrown,
	asciigraph.SeaGreen,
	asciigraph.SeaShell,
	asciigraph.Sienna,
	asciigraph.Silver,
	asciigraph.SkyBlue,
	asciigraph.SlateBlue,
	asciigraph.SlateGray,
	asciigraph.Snow,
	asciigraph.SpringGreen,
	asciigraph.SteelBlue,
	asciigraph.Tan,
	asciigraph.Teal,
	asciigraph.Thistle,
	asciigraph.Tomato,
	asciigraph.Turquoise,
	asciigraph.Violet,
	asciigraph.Wheat,
	asciigraph.White,
	asciigraph.WhiteSmoke,
	asciigraph.Yellow,
	asciigraph.YellowGreen,
}
