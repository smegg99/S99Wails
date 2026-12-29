// platform/console/console.go

// Package console finds where a windowed program can write: on Windows such a build has no console of its own.
package console

import "io"

// Output is stdout and stderr, for help and refusals. A Windows build without them writes to the console of the
// program that started it, or nowhere when that has none.
func Output() (stdout, stderr io.Writer) { return output() }

// LogOutput is stderr. A Windows build without one gets a writer that drops the lines, so they reach only a log file.
func LogOutput() io.Writer { return logOutput() }
