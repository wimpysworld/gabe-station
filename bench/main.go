// Command gabe-bench records private console tests on operator-controlled storage.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "gabe-bench:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] != "capture" {
		return errors.New("usage: gabe-bench capture -h")
	}
	return capture(args[1:])
}
