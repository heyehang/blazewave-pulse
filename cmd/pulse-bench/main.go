//go:build load

// Command pulse-bench drives blazewave-pulse fan-out benchmarks with the
// server and clients in separate processes, optionally on separate hosts.
//
//	pulse-bench server -addr :8080 -ctl :8081 -procs 4
//	pulse-bench run -ctl http://srv:8081 -url ws://srv:8080/ -conns 10000 -clients 4 -rates 20,50,100
//
// run starts clients locally, or through -remote command prefixes such as
// "ssh -T host2 /usr/local/bin/pulse-bench", asks the server to broadcast at
// a fixed rate, and prints one baseline row per rate. client and churn are the
// worker modes run starts; they can also be started by hand. report folds
// the JSON lines written by run -out into min / median / max tables.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "server":
		err = runServer(os.Args[2:])
	case "client":
		err = runClient(os.Args[2:])
	case "churn":
		err = runChurn(os.Args[2:])
	case "run":
		err = runCoordinator(os.Args[2:])
	case "report":
		err = runReport(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pulse-bench:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: pulse-bench server|client|churn|run|report [flags]; -h on a mode lists its flags")
	os.Exit(2)
}
