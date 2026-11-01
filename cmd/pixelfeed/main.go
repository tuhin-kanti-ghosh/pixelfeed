package main

import (
	"fmt"
	"os"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: pixelfeed serve|migrate up|down|status")
	os.Exit(2)
}

func main() {
	usage()
}
