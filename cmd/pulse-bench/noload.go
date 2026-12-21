//go:build !load

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "pulse-bench needs server-side timing: build with -tags load")
	os.Exit(2)
}
