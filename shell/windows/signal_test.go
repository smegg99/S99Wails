// shell/windows/signal_test.go

package windows

import (
	"errors"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestQuitOnSignals(t *testing.T) {
	run := func(grace time.Duration, signals ...os.Signal) (bool, int, time.Duration) {
		quit := make(chan struct{})
		s := &Service{registry: New(), keep: func() error { return nil }, quit: func() { close(quit) }}
		ch := make(chan os.Signal, len(signals))
		for _, sig := range signals {
			ch <- sig
		}
		code := make(chan int, 1)
		start := time.Now()
		go s.quitOnSignals(ch, grace, func(c int) { code <- c })
		got := <-code
		select {
		case <-quit:
			return true, got, time.Since(start)
		case <-time.After(time.Second):
			return false, got, time.Since(start)
		}
	}
	if quit, code, took := run(50*time.Millisecond, syscall.SIGTERM); !quit || code != 1 || took < 50*time.Millisecond {
		t.Fatalf("one signal: quit=%v code=%d after %v; want a quit, then exit 1 after grace", quit, code, took)
	}
	if quit, code, took := run(time.Hour, os.Interrupt, os.Interrupt); !quit || code != 1 || took > 10*time.Second {
		t.Fatalf("two signals: quit=%v code=%d after %v; want a quit, then exit 1 at once", quit, code, took)
	}
}

// A terminal's Ctrl+C and a session's SIGTERM reach the whole process group, WebKit's processes too: no page answers.
func TestASignalQuitsWithoutWaitingForThePages(t *testing.T) {
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		r, main, other := registry(t)
		kept := false
		passed := false
		quit := make(chan struct{})
		s := &Service{
			registry: r, closeToken: map[string]string{}, closeEpoch: map[string]uint64{},
			keep: func() error { kept = true; return nil },
		}
		s.quit = func() {
			// Wails asks the ShouldQuit gate before it quits.
			passed = RequestQuit(s)
			close(quit)
		}
		signals := make(chan os.Signal, 1)
		signals <- sig
		go s.quitOnSignals(signals, time.Hour, func(int) {})
		select {
		case <-quit:
		case <-time.After(time.Second):
			t.Fatalf("%v: no quit", sig)
		}
		if !kept || !passed {
			t.Fatalf("%v: kept=%v gate passed=%v; want the state kept and the quit let through", sig, kept, passed)
		}
		main.mu.Lock()
		other.mu.Lock()
		if len(main.events) != 0 || len(other.events) != 0 {
			t.Fatalf("%v: asked the pages %v %v, which the signal has already ended", sig, main.events, other.events)
		}
		main.mu.Unlock()
		other.mu.Unlock()
	}
}

func TestASignalWhoseKeepFailsLeavesTheExitToTheGrace(t *testing.T) {
	var quit atomic.Bool
	s := &Service{registry: New(), keep: func() error { return errors.New("disk full") }, quit: func() { quit.Store(true) }}
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	code := make(chan int, 1)
	go s.quitOnSignals(signals, 50*time.Millisecond, func(c int) { code <- c })
	if got := <-code; got != 1 || quit.Load() {
		t.Fatalf("exit %d, quit=%v; want no quit and exit 1 after grace", got, quit.Load())
	}
}
