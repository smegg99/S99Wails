// shell/windows/carry_test.go

package windows

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// carryService has the ready windows main and other and the window tab-c, whose page is not ready; nothing of the
// app is under the pointer.
func carryService(t *testing.T) (*Service, map[string]*emitSurface) {
	t.Helper()
	s := &Service{registry: New(), owner: "me", closeToken: map[string]string{}, locate: nowhere,
		options: Options{Owner: func() string { return "me" }, Denied: errors.New("denied")}}
	surfaces := map[string]*emitSurface{}
	for _, name := range []string{"main", "other", "tab-c"} {
		surfaces[name] = &emitSurface{closeSurface: closeSurface{name: name}}
		if err := s.registry.Add(surfaces[name]); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"main", "other"} {
		if _, err := s.registry.Ready(name, name); err != nil {
			t.Fatal(err)
		}
	}
	return s, surfaces
}

// followedCarry is a carry the test follows: release and loss go to grab; done closes when the follower ends.
type followedCarry struct {
	grab    *grabState
	done    chan struct{}
	stopped bool
}

// carrying starts the carry c1 of lesson 7 from main, followed through a grab the test reports on.
func carrying(t *testing.T, s *Service) *followedCarry {
	t.Helper()
	c := &followedCarry{grab: newGrabState(), done: make(chan struct{})}
	find := func(_ *application.WebviewWindow, d *nativeDrag) func() {
		return func() {
			defer close(c.done)
			s.followCarry(d, c.grab, func() { c.stopped = true })
		}
	}
	followed, err := s.carry("main", "me", "c1", "lesson", `{"lesson":7}`, find)
	if err != nil || !followed {
		t.Fatalf("carry: followed %v, err %v", followed, err)
	}
	return c
}

// ended waits for the carry's follower and checks that it stopped the grab and let the carry go.
func (c *followedCarry) ended(t *testing.T, s *Service) {
	t.Helper()
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the carry follower did not end")
	}
	if !c.stopped {
		t.Fatal("the grab was not stopped")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag != nil {
		t.Fatalf("the carry is still held: %+v", s.drag)
	}
}

// never is a follower a refused carry must not reach.
func never(t *testing.T) func(*application.WebviewWindow, *nativeDrag) func() {
	return func(*application.WebviewWindow, *nativeDrag) func() {
		t.Error("a refused carry was followed")
		return nil
	}
}

// told checks that the source window main heard exactly one carry:end of c1 naming target, and that no other window
// heard anything but the drop the caller already checked.
func told(t *testing.T, name string, surfaces map[string]*emitSurface, target string) {
	t.Helper()
	want := CarryEnd{ID: "c1", Target: target}
	if got := surfaces["main"].seen(); len(got) != 1 || got[0].event != eventCarryEnd || got[0].data != want {
		t.Errorf("%s: main got %+v, want one %s %+v", name, got, eventCarryEnd, want)
	}
	for window, surface := range surfaces {
		if window == "main" || (window == target && target != "") {
			continue
		}
		if got := surface.seen(); len(got) != 0 {
			t.Errorf("%s: %s got %+v, want nothing", name, window, got)
		}
	}
}

// A carried item released over another ready window goes to that window only, with the pointer in its webview.
// GDK names the window a poll or two after the release, so Go keeps asking for a moment.
func TestCarryDropsOnTheWindowUnderTheRelease(t *testing.T) {
	s, surfaces := carryService(t)
	s.locate = pointerOver("other", 120, 340, 2)
	c := carrying(t, s)
	c.grab.post(grabUp, 900, 300)
	c.ended(t, s)
	want := CarryDrop{ID: "c1", Source: "main", Kind: "lesson", Payload: `{"lesson":7}`, X: 120, Y: 340}
	if got := surfaces["other"].seen(); len(got) != 1 || got[0].event != eventCarryDrop || got[0].data != want {
		t.Fatalf("other got %+v, want one %s %+v", got, eventCarryDrop, want)
	}
	told(t, "the drop", surfaces, "other")
}

// Released over another program, the desktop, a window whose page is not ready or one that is closing, the item
// lands nowhere.
func TestCarryOverNothingDropsNowhere(t *testing.T) {
	for _, c := range []struct {
		name, under string
		closing     bool
	}{
		{"another program or the desktop", "", false},
		{"a window whose page is not ready", "tab-c", false},
		{"a window that is closing", "other", true},
	} {
		s, surfaces := carryService(t)
		if c.under != "" {
			s.locate = pointerOver(c.under, 50, 50, 0)
		}
		if c.closing {
			s.closeToken[c.under] = "token"
		}
		carry := carrying(t, s)
		carry.grab.post(grabUp, 900, 300)
		carry.ended(t, s)
		told(t, c.name, surfaces, "")
	}
}

// Released over its own window, the item is the page's to handle; Go sends nothing.
func TestCarryOverTheSourceDropsNowhere(t *testing.T) {
	s, surfaces := carryService(t)
	s.locate = pointerOver("main", 40, 60, 0)
	c := carrying(t, s)
	c.grab.post(grabUp, 40, 60)
	c.ended(t, s)
	told(t, "over the source", surfaces, "")
}

// A release that never reaches the source window, its close, or a cancel or an account change while Go looks for the window under the release: the item lands nowhere.
func TestCarryLostOrCancelledDropsNowhere(t *testing.T) {
	release := func(_ *Service, g *grabState) { g.post(grabUp, 900, 300) }
	for _, c := range []struct {
		name string
		end  func(*Service, *grabState)
		poll func(*Service)
	}{
		{"lost release", func(_ *Service, g *grabState) { g.post(grabLost, 0, 0); g.post(grabUp, 900, 300) }, nil},
		{"its window closes", func(s *Service, g *grabState) { s.cancelDrag("main", ""); release(s, g) }, nil},
		{"cancelled from Go while Go looks for the window", release, func(s *Service) { s.cancelDrag("", "") }},
		{"the account changes while Go looks for the window", release, func(s *Service) { SetOwner(s, "you") }},
	} {
		s, surfaces := carryService(t)
		s.locate = pointerOver("other", 120, 340, 0)
		if c.poll != nil {
			found := s.locate
			s.locate = func(windows map[string]*application.WebviewWindow) (string, int, int, bool) {
				c.poll(s)
				return found(windows)
			}
		}
		carry := carrying(t, s)
		c.end(s, carry.grab)
		carry.ended(t, s)
		told(t, c.name, surfaces, "")
	}

	// Only the calling window's carry with that id ends.
	s, surfaces := carryService(t)
	s.locate = pointerOver("other", 120, 340, 0)
	carry := carrying(t, s)
	s.cancelCarry("other", "c1")
	s.cancelCarry("main", "c2")
	carry.grab.post(grabUp, 900, 300)
	carry.ended(t, s)
	if got := surfaces["other"].seen(); len(got) != 1 || got[0].event != eventCarryDrop {
		t.Fatalf("after cancels of another window and another id: other got %+v, want the drop", got)
	}
}

// A carry is refused for another account and while a tab drag or another carry runs, the app quits or the source
// window closes; a tab drag is refused while a carry runs.
func TestCarryRefusesAnotherOwnerAndABusyService(t *testing.T) {
	s, _ := carryService(t)
	if followed, err := s.carry("main", "someone", "c1", "lesson", "{}", never(t)); !errors.Is(err, s.options.Denied) || followed {
		t.Fatalf("another owner: followed %v, err %v", followed, err)
	}
	held := func(*application.WebviewWindow, *nativeDrag) (followBy, func()) { return followWindowGrab, func() {} }
	if followed, err := s.startDrag("main", "me", "d", "a", "{}", held); err != nil || !followed {
		t.Fatalf("tab drag: followed %v, err %v", followed, err)
	}
	if _, err := s.carry("main", "me", "c1", "lesson", "{}", never(t)); !errors.Is(err, ErrBusy) {
		t.Fatalf("during a tab drag: %v", err)
	}
	s.cancelDrag("main", "d")
	c := carrying(t, s)
	if _, err := s.carry("other", "me", "c2", "lesson", "{}", never(t)); !errors.Is(err, ErrBusy) {
		t.Fatalf("during another carry: %v", err)
	}
	if _, err := s.startDrag("main", "me", "d", "a", "{}", held); !errors.Is(err, ErrBusy) {
		t.Fatalf("tab drag during a carry: %v", err)
	}
	s.cancelCarry("main", "c1")
	c.ended(t, s)
	s.quitting = true
	if _, err := s.carry("main", "me", "c1", "lesson", "{}", never(t)); !errors.Is(err, ErrBusy) {
		t.Fatalf("while quitting: %v", err)
	}
	s.quitting = false
	s.closeToken["main"] = "token"
	if _, err := s.carry("main", "me", "c1", "lesson", "{}", never(t)); !errors.Is(err, ErrBusy) {
		t.Fatalf("while main closes: %v", err)
	}
}

// Without a held button to follow (Windows, macOS, a touch drag, a button already up) Go holds nothing.
func TestCarryGoCannotFollowIsLeftToThePage(t *testing.T) {
	s, _ := carryService(t)
	unfollowed := func(*application.WebviewWindow, *nativeDrag) func() { return nil }
	if followed, err := s.carry("main", "me", "c1", "lesson", "{}", unfollowed); err != nil || followed {
		t.Fatalf("followed %v, err %v, want the page to carry", followed, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag != nil {
		t.Fatalf("a carry is held: %+v", s.drag)
	}
}

// The payload is the page's JSON, at most 256 KiB; anything else is refused before Go holds the carry.
func TestCarryPayloadMustBeJSON(t *testing.T) {
	s, _ := carryService(t)
	quote := func(n int) string { return `"` + strings.Repeat("x", n-2) + `"` }
	for _, payload := range []string{"", "{", "lesson 7", quote(256<<10 + 1)} {
		if followed, err := s.carry("main", "me", "c1", "lesson", payload, never(t)); !errors.Is(err, ErrTransfer) || followed {
			t.Fatalf("payload of %d bytes: followed %v, err %v, want %v", len(payload), followed, err, ErrTransfer)
		}
	}
	s.mu.Lock()
	held := s.drag
	s.mu.Unlock()
	if held != nil {
		t.Fatalf("a refused carry is held: %+v", held)
	}
	unfollowed := func(*application.WebviewWindow, *nativeDrag) func() { return nil }
	if _, err := s.carry("main", "me", "c1", "lesson", quote(256<<10), unfollowed); err != nil {
		t.Fatalf("payload of 256 KiB: %v", err)
	}
}

// carry:end goes to the source window once, whatever ended the carry: the target that got the drop, none, a lost
// release or a cancel from Go. A cancel by the page itself, which already knows, sends none, and a cancel during the
// search for the target still wins.
func TestCarryEndTellsTheSourceWhereItWent(t *testing.T) {
	s, surfaces := carryService(t)
	s.locate = pointerOver("other", 120, 340, 0)
	c := carrying(t, s)
	c.grab.post(grabUp, 900, 300)
	c.ended(t, s)
	told(t, "target", surfaces, "other")

	s, surfaces = carryService(t)
	c = carrying(t, s)
	c.grab.post(grabUp, 900, 300)
	c.ended(t, s)
	told(t, "none", surfaces, "")

	s, surfaces = carryService(t)
	c = carrying(t, s)
	c.grab.post(grabLost, 0, 0)
	c.ended(t, s)
	told(t, "lost", surfaces, "")

	s, surfaces = carryService(t)
	c = carrying(t, s)
	s.cancelDrag("main", "")
	c.ended(t, s)
	told(t, "go cancel", surfaces, "")

	s, surfaces = carryService(t)
	s.locate = pointerOver("other", 120, 340, 0)
	found := s.locate
	s.locate = func(w map[string]*application.WebviewWindow) (string, int, int, bool) {
		s.cancelDrag("", "")
		return found(w)
	}
	c = carrying(t, s)
	c.grab.post(grabUp, 900, 300)
	c.ended(t, s)
	told(t, "go cancel while looking", surfaces, "")

	s, surfaces = carryService(t)
	c = carrying(t, s)
	s.cancelCarry("main", "c1")
	c.ended(t, s)
	for window, surface := range surfaces {
		if got := surface.seen(); len(got) != 0 {
			t.Errorf("page cancel: %s got %+v, want nothing", window, got)
		}
	}
}
