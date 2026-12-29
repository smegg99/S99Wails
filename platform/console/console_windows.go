// platform/console/console_windows.go

package console

import (
	"io"
	"os"
	"sync"

	"golang.org/x/sys/windows"
)

// attachParentProcess is AttachConsole's ATTACH_PARENT_PROCESS, (DWORD)-1.
const attachParentProcess = ^uint32(0)

func output() (stdout, stderr io.Writer) {
	if _, err := os.Stdout.Stat(); err == nil {
		return os.Stdout, os.Stderr
	}
	console := &parentConsole{}
	return console, console
}

// parentConsole attaches at the first write, so a program that prints nothing leaves its parent's console alone.
type parentConsole struct {
	once sync.Once
	out  io.Writer
}

func (c *parentConsole) Write(p []byte) (int, error) {
	c.once.Do(func() {
		c.out = io.Discard
		attach := windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")
		if attached, _, _ := attach.Call(uintptr(attachParentProcess)); attached == 0 {
			return
		}
		if console, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			c.out = console
		}
	})
	return c.out.Write(p)
}

func logOutput() io.Writer {
	if _, err := os.Stderr.Stat(); err == nil {
		return os.Stderr
	}
	return io.Discard
}
