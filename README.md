# go-psrecord


## About
Record and plot resource utilisation (CPU + memory for now) for a single process or multiple processes. 
Supports rendering plots to SVG, PNG, and the console. 


Use cases:
  1. Spawn and record and plot a single process to observe its resource usage, and plot into a single graph.
  2. Spawn a benchmarking process and watch a running process (by PID) to observe the running process' resource usage under the benchmark, and plot into a single graph.
  3. Run multiple benchmarks against multiple running instances and plot the recorded data from into a single graph allowing for easier comparison of differences.

Inspired by the excellent `psrecord` of https://github.com/astrofrog/psrecord.

Main differences:

1. Split the recording of measurements and the plotting to allow for re-plotting at a later stage and for combining multiple recordings into a single graph;
2. Available as a single dependency-free binary, through a port to go

## Installation

// todo: blurp on go get

## Usage


### Spawn and record and plot a single process to observe its resource usage, and plot into a single graph.
```sh
> psrecord record --exec "myexpensiveprogram.sh" --duration 40s && psrecord --input myProgram:output.csv --png --svg --console
```


### Spawn a benchmarking process and watch a running process (by PID) to observe the running process' resource usage under the benchmark, and plot into a single graph.

```sh
> start-server &
> serverPID=$!
> psrecord record --exec "my-benchmark-command" --framing-time 1s --pid ${serverPID} && psrecord --input myProgram:output.csv --png --svg --console
```

### Run multiple benchmarks against multiple running instances and plot the recorded data from into a single graph allowing for easier comparison of differences.

We will first run a bunch of benchmarks against some different implementations.
The measuring of the server PID will start 1 second before starting the benchmark and continue for 1s after the benchmark command is finished.

```sh
> start-server &
> serverPID=$!
> psrecord record --exec "my-benchmark-command" --framing-time 1s --pid ${serverPID} --log-file baseline.csv
```

Let's start the second server and benchmark it with the same command. (Assuming the server is running on the same port, etc.)
```sh
> start-server2 &
> serverPID2=$!
> psrecord record --exec "my-benchmark-command" --framing-time 1s --pid ${serverPID2} --log-file candidate.csv
```

Finally plot the results of the two runs into a single, easily to interpret graph:
```sh
> psrecord plot --input baseline:baseline.csv --input candidate:candidate.csv --png --svg --console
```
