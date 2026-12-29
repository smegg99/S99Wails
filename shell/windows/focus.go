// shell/windows/focus.go

package windows

import (
	"maps"
	"slices"
	"sync"
	"sync/atomic"
)

// focus is kept from the windows' focus events, because asking a window would wait for the main thread.
type focus struct {
	// mu orders the reads. Wails runs each event on its own goroutine, so they come out of order and only a fresh read
	// is true.
	mu      sync.Mutex
	windows map[string]bool
	any     atomic.Bool
}

func (f *focus) follow(name string, read func() bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.windows[name] = read()
	f.publish()
}

// forget waits for a read in progress, so it must not be called with a lock that the main thread takes.
func (f *focus) forget(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.windows, name)
	f.publish()
}

// Called with mu held.
func (f *focus) publish() {
	f.any.Store(slices.Contains(slices.Collect(maps.Values(f.windows)), true))
}
