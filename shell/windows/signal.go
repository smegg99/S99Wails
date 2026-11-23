// shell/windows/signal.go

package windows

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/smegg99/s99wails/v2/shell/crash"
)

// QuitOnSignal keeps the app's state and quits on SIGINT or SIGTERM without the pages' handshake; after grace or on a second signal it exits with code 1, which the crash watcher does not report; set DisableDefaultSignalHandler.
func QuitOnSignal(s *Service, grace time.Duration) {
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go s.quitOnSignals(signals, grace, exitDeliberately)
}

// exitDeliberately tells the crash watcher the exit is expected, then ends the process; crash.Done does nothing without crash.Watch.
func exitDeliberately(code int) {
	crash.Done()
	os.Exit(code)
}

func (s *Service) quitOnSignals(signals <-chan os.Signal, grace time.Duration, exit func(int)) {
	<-signals
	go s.quitWithoutPages()
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-signals:
	case <-timer.C:
	}
	exit(1)
}

// quitWithoutPages lets the ShouldQuit gate through once the state is kept; a failed keep leaves the exit to the grace.
func (s *Service) quitWithoutPages() {
	// A terminal's Ctrl+C and a session's SIGTERM reach the whole process group: WebKit's processes end with the app's, so no page is left to answer.
	if s.keep() != nil {
		return
	}
	s.mu.Lock()
	s.quitReady = true
	s.mu.Unlock()
	s.quit()
}
