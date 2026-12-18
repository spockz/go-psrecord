<!-- This file explains how to install and use the current Go implementation. -->
# go-psrecord

`go-psrecord` records CPU, memory, and optional I/O usage for a process or a
command, then plots one or more CSV recordings as PNG, SVG, or terminal ASCII.

## Requirements

- Go 1.27.4 or newer
- A Unix-like operating system for command execution and process signals

## Installation

Install the latest version from the repository:

```sh
go install github.com/spockz/go-psrecord/cmd/psrecord@latest
```

To build the checkout instead:

```sh
go build -o psrecord ./cmd/psrecord
```

The resulting binary has no runtime dependency on Go or Python.

## Usage

### Record and plot a command

Record a command until it exits, then render CPU and memory charts:

```sh
psrecord record --exec 'myexpensiveprogram.sh' --interval 1s --log-file run.csv
psrecord plot --input run.csv --png --svg --console --output run
```

This writes `run.png` and `run.svg` for CPU usage, plus
`run-memory.png` and `run-memory.svg` for resident memory in MB.

### Watch an existing process during a benchmark

Record one process while a separate benchmark runs. `--framing-time` records
the watched process before and after the benchmark:

```sh
start-server &
server_pid=$!
psrecord record \
  --pid "$server_pid" \
  --exec 'my-benchmark-command' \
  --framing-time 1s \
  --include-children \
  --include-io \
  --log-file baseline.csv
```

### Compare multiple recordings

Use `name:path` to control the legend label. The `--input` flag can be
repeated:

```sh
psrecord plot \
  --input baseline:baseline.csv \
  --input candidate:candidate.csv \
  --png --svg --console --output comparison
```

### Record an existing process for a fixed duration

```sh
psrecord record --pid "$server_pid" --duration 30s --interval 500ms --log-file server.csv
```

The CSV always contains elapsed time, process count, CPU percentage, resident
memory in MB, and virtual memory in MB. `--include-io` adds read/write counts
and byte totals.

## Example Outputs

Generated from the sample recordings in [docs/examples/](docs/examples/):

```sh
psrecord plot \
  --input baseline:docs/examples/baseline.csv \
  --input candidate:docs/examples/candidate.csv \
  --png --svg --output docs/examples/comparison
```

### PNG

CPU usage (`docs/examples/comparison.png`):

![CPU usage comparison (PNG)](docs/examples/comparison.png)

Memory usage (`docs/examples/comparison-memory.png`):

![Memory usage comparison (PNG)](docs/examples/comparison-memory.png)

### SVG

CPU usage (`docs/examples/comparison.svg`):

![CPU usage comparison (SVG)](docs/examples/comparison.svg)

Memory usage (`docs/examples/comparison-memory.svg`):

![Memory usage comparison (SVG)](docs/examples/comparison-memory.svg)

## Development

Use the repository's pinned toolchain and temporary caches when needed:

```sh
go test ./...
go vet ./...
go fix ./...
```
