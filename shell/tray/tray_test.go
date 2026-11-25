// shell/tray/tray_test.go

package tray

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeTray records what the Manager pushes to the platform tray.
type fakeTray struct {
	mu        sync.Mutex
	icon      []byte
	icons     int
	themePath string
	iconName  string
	tooltip   string
	items     []Item
	closed    bool
}

func (f *fakeTray) setIcon(icon []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.icon = icon
	f.icons++
	return nil
}

func (f *fakeTray) setThemedIcon(themePath, name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.themePath, f.iconName = themePath, name
}

func (f *fakeTray) setTooltip(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tooltip = text
}

func (f *fakeTray) setMenu(items []Item) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = items
}

func (f *fakeTray) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = true
}

func (f *fakeTray) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeTray) lastIcon() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.icon
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal(what)
}

func TestSetIconsSwapsAndReapplies(t *testing.T) {
	first := IconsFunc(func(dark bool) ([]byte, error) { return []byte{1}, nil })
	second := IconsFunc(func(dark bool) ([]byte, error) { return []byte{2}, nil })
	tray := &fakeTray{}
	m := start(tray, Options{Icons: first})
	defer m.Close()
	eventually(t, "first icon not applied", func() bool { return string(tray.lastIcon()) == "\x01" })

	m.SetIcons(second)
	eventually(t, "icons not swapped", func() bool { return string(tray.lastIcon()) == "\x02" })
}

func TestSameIconIsNotPushedTwice(t *testing.T) {
	tray := &fakeTray{}
	m := &Manager{tray: tray, icons: IconsFunc(func(bool) ([]byte, error) { return []byte{1}, nil })}
	m.apply()
	m.apply()
	if tray.icons != 1 {
		t.Fatalf("icon pushed %d times", tray.icons)
	}
}

func TestCloseIsIdempotentAndClosesTheTray(t *testing.T) {
	tray := &fakeTray{}
	m := start(tray, Options{})
	m.Close()
	m.Close()                                                             // must not panic
	m.SetIcons(IconsFunc(func(bool) ([]byte, error) { return nil, nil })) // after Close: no panic
	eventually(t, "tray not closed", tray.isClosed)
}

func TestMenuAndTooltipAreRebuilt(t *testing.T) {
	var mu sync.Mutex
	label := "Show"
	get := func() string { mu.Lock(); defer mu.Unlock(); return label }
	tray := &fakeTray{}
	m := start(tray, Options{Tooltip: func() string { return get() + " tip" }})
	defer m.Close()

	m.SetMenu(func() []Item { return []Item{{Label: get()}, {Separator: true}} })
	mu.Lock()
	label = "Pokaz"
	mu.Unlock()
	m.RebuildMenu()

	eventually(t, "menu and tooltip not rebuilt", func() bool {
		tray.mu.Lock()
		defer tray.mu.Unlock()
		return len(tray.items) == 2 && tray.items[0].Label == "Pokaz" && tray.items[1].Separator && tray.tooltip == "Pokaz tip"
	})
}

func TestStartPushesTheTooltip(t *testing.T) {
	tray := &fakeTray{}
	m := start(tray, Options{Tooltip: func() string { return "tip" }})
	defer m.Close()
	eventually(t, "tooltip not applied", func() bool {
		tray.mu.Lock()
		defer tray.mu.Unlock()
		return tray.tooltip == "tip"
	})
}

// stuckMenuTray blocks setMenu until release closes, as an InvokeSync does once the main loop stopped.
type stuckMenuTray struct {
	fakeTray
	release chan struct{}
	entered chan struct{}
}

func (s *stuckMenuTray) setMenu(items []Item) {
	select {
	case s.entered <- struct{}{}:
	default:
	}
	<-s.release
	s.fakeTray.setMenu(items)
}

func returnsQuickly(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(200 * time.Millisecond):
		t.Fatalf("%s waited on the backend", what)
	}
}

func TestMenuRequestsNeverWaitOnTheBackend(t *testing.T) {
	tray := &stuckMenuTray{release: make(chan struct{}), entered: make(chan struct{}, 1)}
	m := start(tray, Options{})
	defer m.Close()

	returnsQuickly(t, "SetMenu", func() { m.SetMenu(func() []Item { return []Item{{Label: "one"}} }) })
	<-tray.entered // the loop is now stuck inside setMenu
	returnsQuickly(t, "second SetMenu", func() { m.SetMenu(func() []Item { return []Item{{Label: "two"}} }) })
	returnsQuickly(t, "RebuildMenu", m.RebuildMenu)

	close(tray.release)
	eventually(t, "latest menu not applied", func() bool {
		tray.mu.Lock()
		defer tray.mu.Unlock()
		return len(tray.items) == 1 && tray.items[0].Label == "two"
	})
}

func TestMenuRequestAfterCloseNeverReachesTheBackend(t *testing.T) {
	tray := &fakeTray{}
	m := start(tray, Options{})
	m.Close()
	built := false
	m.SetMenu(func() []Item { built = true; return []Item{{Label: "late"}} })
	m.RebuildMenu()
	time.Sleep(20 * time.Millisecond)
	tray.mu.Lock()
	defer tray.mu.Unlock()
	if built || tray.items != nil {
		t.Fatalf("menu pushed after Close: built=%v items=%+v", built, tray.items)
	}
}

func TestMenuBuilderPanicIsReported(t *testing.T) {
	errs := make(chan error, 1)
	tray := &fakeTray{}
	m := start(tray, Options{OnError: func(err error) { errs <- err }})
	defer m.Close()
	m.SetMenu(func() []Item { panic("boom") })
	select {
	case err := <-errs:
		t.Log(err)
	case <-time.After(time.Second):
		t.Fatal("panic not reported")
	}
	m.SetMenu(func() []Item { return []Item{{Label: "ok"}} })
	eventually(t, "loop died after a panic", func() bool {
		tray.mu.Lock()
		defer tray.mu.Unlock()
		return len(tray.items) == 1
	})
}

// stuckTray blocks setIcon until release closes, as an InvokeSync does once the main loop stopped.
type stuckTray struct {
	fakeTray
	release chan struct{}
	entered chan struct{}
}

func (s *stuckTray) setIcon(icon []byte) error {
	if s.entered != nil {
		select {
		case s.entered <- struct{}{}:
		default:
		}
	}
	<-s.release
	return s.fakeTray.setIcon(icon)
}

// An icon requested before Close must not reach a tray whose main loop may be gone.
func TestCloseSkipsAnIconRequestedBeforeIt(t *testing.T) {
	tray := &stuckTray{release: make(chan struct{}), entered: make(chan struct{}, 1)}
	icons := IconsFunc(func(bool) ([]byte, error) { return []byte{1}, nil })
	m := start(tray, Options{Icons: icons})
	<-tray.entered
	m.requestApply()
	done := make(chan struct{})
	go func() { m.Close(); close(done) }()
	eventually(t, "Close did not mark the manager closed", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.closed
	})
	close(tray.release)
	<-done
	tray.mu.Lock()
	defer tray.mu.Unlock()
	if tray.icons != 1 {
		t.Fatalf("icons applied = %d, want only the one in flight", tray.icons)
	}
}

// A tray stuck in a main-thread call cannot hold Close forever.
func TestCloseGivesUpOnAStuckTray(t *testing.T) {
	defer func(d time.Duration) { closeWait = d }(closeWait)
	closeWait = 50 * time.Millisecond
	tray := &stuckTray{release: make(chan struct{})}
	defer close(tray.release)
	m := start(tray, Options{Icons: IconsFunc(func(bool) ([]byte, error) { return []byte{1}, nil })})
	done := make(chan struct{})
	go func() { m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Close waited on a stuck tray")
	}
}

// With no OnError a recovered panic is raised again, so the crash watcher sees it.
func TestARecoveredPanicWithNoHandlerPanicsAgain(t *testing.T) {
	var got error
	Options{OnError: func(err error) { got = err }}.reportPanic("boom")
	if got == nil {
		t.Fatal("OnError did not get the panic")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("the panic was swallowed")
		}
	}()
	Options{}.reportPanic("boom")
}

// OnError that rebuilds the menu, as USAGE.md allows, must not turn a failing icon into a hot loop.
func TestFailingIconWithRebuildingOnErrorDoesNotLoop(t *testing.T) {
	var errs atomic.Int32
	var m *Manager
	ready := make(chan struct{})
	tray := &fakeTray{}
	m = start(tray, Options{
		Icons: IconsFunc(func(bool) ([]byte, error) { return nil, errors.New("icon") }),
		OnError: func(error) {
			errs.Add(1)
			<-ready
			m.RebuildMenu()
		},
	})
	defer m.Close()
	close(ready)
	m.SetMenu(func() []Item { return []Item{{Label: "x"}} })
	time.Sleep(100 * time.Millisecond)
	if n := errs.Load(); n > 2 {
		t.Fatalf("OnError ran %d times", n)
	}
}

func TestPanickingBuilderWithRebuildingOnErrorDoesNotLoop(t *testing.T) {
	var errs atomic.Int32
	var m *Manager
	ready := make(chan struct{})
	m = start(&fakeTray{}, Options{OnError: func(error) {
		errs.Add(1)
		<-ready
		m.RebuildMenu()
	}})
	defer m.Close()
	close(ready)
	m.SetMenu(func() []Item { panic("boom") })
	time.Sleep(100 * time.Millisecond)
	if n := errs.Load(); n != 1 {
		t.Fatalf("OnError ran %d times", n)
	}
}
