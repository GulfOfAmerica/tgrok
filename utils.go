package main

import (
	"fmt"
	"io"
	"os"

	"github.com/fatih/color"
)

// PrintError writes an error message in red to stderr.
func PrintError(msg string) {
	PrintErrorTo(os.Stderr, msg)
}

// PrintErrorTo writes an error message in red to w.
func PrintErrorTo(w io.Writer, msg string) {
	red := color.New(color.FgRed)
	fmt.Fprintln(w, red.Sprint("Error:"), msg)
}
