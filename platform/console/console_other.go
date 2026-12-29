//go:build !windows

// platform/console/console_other.go

package console

import (
	"io"
	"os"
)

func output() (stdout, stderr io.Writer) { return os.Stdout, os.Stderr }

func logOutput() io.Writer { return os.Stderr }
