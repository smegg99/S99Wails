// shell/windows/servicedrag_test.go

package windows

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func dragService(t *testing.T) (*Service, *[]*Geometry) {
	t.Helper()
	s := &Service{registry: New(), owner: "me", closeToken: map[string]string{}, options: Options{Owner: func() string { return "me" }, Denied: errors.New("denied")}}
	if err := s.registry.Add(&closeSurface{name: "main"}); err != nil {
		t.Fatal(err)
	}
	created := []*Geometry{}
	s.create = func(name string, geometry *Geometry) *application.WebviewWindow {
		created = append(created, geometry)
		if err := s.registry.Add(&closeSurface{name: name}); err != nil {
			t.Fatal(err)
		}
		return nil
	}
	return s, &created
}

// emitted is one event a test surface received, with its payload.
type emitted struct {
	event string
	data  any
}

type emitSurface struct {
	closeSurface
	mu     sync.Mutex
	events []emitted
}

func (s *emitSurface) Emit(event string, data any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, emitted{event, data})
}

func (s *emitSurface) seen() []emitted {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]emitted(nil), s.events...)
}

// grabService has a main window with tabs a, b and c on a strip 600 wide and 30 high, and a's drag held.
func grabService(t *testing.T) (*Service, *emitSurface, *nativeDrag) {
	t.Helper()
	s := &Service{registry: New(), locate: nowhere, strips: map[string]Strip{"main": {
		Bounds: Rect{X: 0, Y: 0, Width: 600, Height: 30},
		Tabs:   []TabRect{{ID: "a", X: 0, Width: 100}, {ID: "b", X: 100, Width: 100}, {ID: "c", X: 200, Width: 100}},
	}}}
	main := &emitSurface{closeSurface: closeSurface{name: "main"}}
	if err := s.registry.Add(main); err != nil {
		t.Fatal(err)
	}
	d := &nativeDrag{id: "d", source: "main", tab: "a", cancel: make(chan struct{})}
	s.drag = d
	return s, main, d
}

// nowhere is a pointer over no window of the app: another program or the desktop.
func nowhere(map[string]*application.WebviewWindow) (string, int, int, bool) { return "", 0, 0, false }

// pointerOver puts the pointer at x, y in name's webview once after polls have found nothing, as GDK learns of the
// window the pointer entered only after the release.
func pointerOver(name string, x, y, after int) func(map[string]*application.WebviewWindow) (string, int, int, bool) {
	polls := 0
	return func(map[string]*application.WebviewWindow) (string, int, int, bool) {
		if polls++; polls <= after {
			return "", 0, 0, false
		}
		return name, x, y, true
	}
}

// withOther adds the window other, its page ready or not, with tabs x, y and z on a strip 600 wide and 30 high.
func withOther(t *testing.T, s *Service, ready bool) *emitSurface {
	t.Helper()
	other := &emitSurface{closeSurface: closeSurface{name: "other"}}
	if err := s.registry.Add(other); err != nil {
		t.Fatal(err)
	}
	if ready {
		if _, err := s.registry.Ready("other", "Other"); err != nil {
			t.Fatal(err)
		}
	}
	s.strips["other"] = Strip{
		Bounds: Rect{X: 0, Y: 0, Width: 600, Height: 30},
		Tabs:   []TabRect{{ID: "x", X: 0, Width: 100}, {ID: "y", X: 100, Width: 100}, {ID: "z", X: 200, Width: 100}},
	}
	return other
}

// follow runs followGrab to its end and reports whether it stopped the grab.
func follow(t *testing.T, s *Service, d *nativeDrag, g *grabState) bool {
	t.Helper()
	stopped := false
	done := make(chan struct{})
	go func() {
		s.followGrab(d, g, func() { stopped = true })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the grab follower did not end")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag != nil {
		t.Fatalf("the drag is still held: %+v", s.drag)
	}
	return stopped
}

// Without a way to follow the drag (Windows, macOS, a touch drag, a button already up) Go holds no drag and the page decides.
func TestDragGoCannotFollowIsLeftToThePage(t *testing.T) {
	s, _ := dragService(t)
	none := func(*application.WebviewWindow, *nativeDrag) (followBy, func()) { return followPage, nil }
	if followed, err := s.startDrag("main", "someone", "d", "a", "{}", none); err == nil || followed {
		t.Fatalf("another owner: followed %v, err %v", followed, err)
	}
	followed, err := s.startDrag("main", "me", "d", "a", "{}", none)
	if err != nil || followed {
		t.Fatalf("followed %v, err %v, want the page to drag", followed, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag != nil {
		t.Fatalf("a drag is held: %+v", s.drag)
	}
}

// A drag Go follows is refused while another runs, the app quits or the source window closes.
func TestDragIsRefusedWhileBusy(t *testing.T) {
	s, _ := dragService(t)
	ran := make(chan *nativeDrag, 1)
	follower := func(_ *application.WebviewWindow, d *nativeDrag) (followBy, func()) {
		return followWindowGrab, func() { ran <- d }
	}
	followed, err := s.startDrag("main", "me", "d", "a", "{}", follower)
	if err != nil || !followed {
		t.Fatalf("followed %v, err %v", followed, err)
	}
	if d := <-ran; d.id != "d" || d.source != "main" || d.tab != "a" {
		t.Fatalf("follower got %+v", d)
	}
	if _, err := s.startDrag("main", "me", "e", "b", "{}", follower); !errors.Is(err, ErrBusy) {
		t.Fatalf("second drag: %v", err)
	}
	s.cancelDrag("main", "d")
	s.quitting = true
	if _, err := s.startDrag("main", "me", "e", "b", "{}", follower); !errors.Is(err, ErrBusy) {
		t.Fatalf("while quitting: %v", err)
	}
	s.quitting = false
	s.closeToken["main"] = "token"
	if _, err := s.startDrag("main", "me", "e", "b", "{}", follower); !errors.Is(err, ErrBusy) {
		t.Fatalf("while main closes: %v", err)
	}
}

// X11's global pointer wins; else the source window's grab, which GTK offers only on Wayland with the button held;
// else the page. The grab follower runs followGrab and stops the watch when the drag ends.
func TestFollowerPicksPointerGrabOrPage(t *testing.T) {
	s, main, d := grabService(t)
	grab := newGrabState()
	stopped := false
	stop := func() { stopped = true }
	picture := func(*dragImage) bool { return true }
	for _, c := range []struct {
		global, grabbed bool
		want            followBy
	}{{true, false, followPointer}, {true, true, followPointer}, {false, true, followWindowGrab}, {false, false, followPage}} {
		d.paint = nil
		by, run := s.follower(d, grab, func() (bool, bool) { return c.global, c.grabbed }, stop, picture)
		if by != c.want || (run == nil) != (by == followPage) {
			t.Fatalf("global %v, grabbed %v: follower %v (run %v), want %v", c.global, c.grabbed, by, run != nil, c.want)
		}
		// Only the grab shows the picture itself.
		if (d.paint != nil) != (by == followWindowGrab) {
			t.Fatalf("global %v, grabbed %v: paint set %v", c.global, c.grabbed, d.paint != nil)
		}
	}
	_, run := s.follower(d, grab, func() (bool, bool) { return false, true }, stop, picture)
	grab.post(grabUp, 300, 400)
	run()
	if got := main.seen(); !stopped || len(got) != 1 || got[0].event != eventTabDrop {
		t.Fatalf("stopped %v, events %+v, want the grab follower's drop", stopped, got)
	}
}

// The X11 follower takes the page's picture at its next poll and draws it outside the window only, so the page keeps
// its own pill inside. The Wayland follower shows it at once at the pointer everywhere, keeps nothing, and the page is
// told to hide its own; when the picture cannot be shown, the page keeps its pill. A carry has no picture.
func TestDragImageGoesToTheFollowerThatShowsIt(t *testing.T) {
	for _, c := range []struct {
		name                   string
		global, grabbed, shown bool
		everywhere, kept       bool
		paints                 int
	}{
		{name: "x11", global: true, kept: true},
		{name: "wayland", grabbed: true, shown: true, everywhere: true, paints: 1},
		{name: "wayland, not shown", grabbed: true, paints: 1},
	} {
		s, _ := dragService(t)
		var painted []*dragImage
		picture := func(image *dragImage) bool {
			painted = append(painted, image)
			return c.shown
		}
		find := func(_ *application.WebviewWindow, d *nativeDrag) (followBy, func()) {
			by, _ := s.follower(d, newGrabState(), func() (bool, bool) { return c.global, c.grabbed }, func() {}, picture)
			return by, func() {}
		}
		if followed, err := s.startDrag("main", "me", "d", "a", "{}", find); err != nil || !followed {
			t.Fatalf("%s: followed %v, err %v", c.name, followed, err)
		}
		everywhere, err := s.dragImage("main", "d", "iVBORw0K", 2, 16, 12)
		if err != nil || everywhere != c.everywhere {
			t.Fatalf("%s: everywhere %v, err %v; want %v", c.name, everywhere, err, c.everywhere)
		}
		image, _ := s.pendingImage(s.drag, 0)
		if (image != nil) != c.kept || (image != nil && (image.scale != 2 || image.x != 16 || image.y != 12)) {
			t.Fatalf("%s: kept %+v, want kept %v", c.name, image, c.kept)
		}
		if len(painted) != c.paints || (c.paints == 1 && len(painted[0].png) != 6) {
			t.Fatalf("%s: painted %+v, want %d", c.name, painted, c.paints)
		}
	}
	s, _ := dragService(t)
	painted := false
	carry := func(_ *application.WebviewWindow, d *nativeDrag) func() {
		d.paint = func(*dragImage) bool { painted = true; return true }
		return func() {}
	}
	if followed, err := s.carry("main", "me", "d", "lesson", "{}", carry); err != nil || !followed {
		t.Fatalf("carry: followed %v, err %v", followed, err)
	}
	if everywhere, err := s.dragImage("main", "d", "iVBORw0K", 2, 16, 12); err != nil || everywhere || painted {
		t.Fatalf("carry: everywhere %v, painted %v, err %v; want no picture", everywhere, painted, err)
	}
}

// The page's own tear-off carries no position: the new window is created without one and the window manager places it.
func TestUnpositionedTearOffLeavesPlacementToTheWindowManager(t *testing.T) {
	s, created := dragService(t)
	offer, err := s.TearOff(context.Background(), "me", "a", `{"tab":"a"}`, 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(*created) != 1 || (*created)[0] != nil {
		t.Fatalf("created %v, want one window without a geometry", *created)
	}
	if offer.Source != "main" || offer.Target == "" || offer.Target == "main" || offer.Tab != "a" {
		t.Fatalf("offer %+v", offer)
	}
}

// A release over the source strip moves the tab to the slot there, as the X11 drop does.
func TestGrabReleaseOnTheStripMovesTheTab(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	g.post(grabUp, 250, 10)
	if !follow(t, s, d, g) {
		t.Fatal("the grab was not stopped")
	}
	want := Drop{ID: "d", Tab: "a", Target: "main", Slot: 2}
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
		t.Fatalf("events %+v, want one %s %+v", got, eventTabDrop, want)
	}
}

// A release anywhere off the strip, inside the window or outside it, tears the tab off where the window manager puts it.
func TestGrabReleaseOffTheStripTearsOff(t *testing.T) {
	for _, at := range [][2]int{{300, 400}, {-50, 900}, {2000, 5}} {
		s, main, d := grabService(t)
		g := newGrabState()
		g.post(grabUp, at[0], at[1])
		follow(t, s, d, g)
		want := Drop{ID: "d", Tab: "a", Slot: -1}
		if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
			t.Fatalf("release at %v: events %+v, want one unpositioned tear-off %+v", at, got, want)
		}
	}
}

// A release over another ready window's strip moves the tab there, to the slot under the pointer; GDK names that
// window a poll after the release. The source's bridge makes the move, so the target hears nothing from the drag.
func TestGrabReleaseOverAnotherWindowMovesThere(t *testing.T) {
	s, main, d := grabService(t)
	other := withOther(t, s, true)
	s.locate = pointerOver("other", 120, 10, 1)
	g := newGrabState()
	g.post(grabUp, 900, 300)
	if !follow(t, s, d, g) {
		t.Fatal("the grab was not stopped")
	}
	want := Drop{ID: "d", Tab: "a", Target: "other", Slot: 1}
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
		t.Fatalf("events %+v, want one %s %+v", got, eventTabDrop, want)
	}
	if got := other.seen(); len(got) != 0 {
		t.Fatalf("the target got %+v", got)
	}
}

// Anywhere else in another ready window the tab goes to the end of its strip, or to the end the page knows when Go
// has no strip of that window.
func TestGrabReleaseOverAnotherWindowsPageAppends(t *testing.T) {
	for _, c := range []struct {
		name  string
		strip bool
		slot  int
	}{{"strip known", true, 3}, {"strip unknown", false, -1}} {
		s, main, d := grabService(t)
		withOther(t, s, true)
		if !c.strip {
			delete(s.strips, "other")
		}
		s.locate = pointerOver("other", 300, 400, 0)
		g := newGrabState()
		g.post(grabUp, 900, 300)
		follow(t, s, d, g)
		want := Drop{ID: "d", Tab: "a", Target: "other", Slot: c.slot}
		if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
			t.Fatalf("%s: events %+v, want one %s %+v", c.name, got, eventTabDrop, want)
		}
	}
}

// Released over another program, the desktop or its own window off the strip, the tab tears off as before.
func TestGrabReleaseOverNothingTearsOff(t *testing.T) {
	for _, c := range []struct {
		name   string
		locate func(map[string]*application.WebviewWindow) (string, int, int, bool)
	}{{"another program or the desktop", nowhere}, {"its own window", pointerOver("main", 300, 400, 0)}} {
		s, main, d := grabService(t)
		withOther(t, s, true)
		s.locate = c.locate
		g := newGrabState()
		g.post(grabUp, 300, 400)
		follow(t, s, d, g)
		want := Drop{ID: "d", Tab: "a", Slot: -1}
		if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
			t.Fatalf("%s: events %+v, want one unpositioned tear-off %+v", c.name, got, want)
		}
	}
}

// A window whose page has not called Ready cannot take the tab; it tears off.
func TestGrabReleaseOverAnUnreadyWindowTearsOff(t *testing.T) {
	s, main, d := grabService(t)
	other := withOther(t, s, false)
	s.locate = pointerOver("other", 120, 10, 0)
	g := newGrabState()
	g.post(grabUp, 900, 300)
	follow(t, s, d, g)
	want := Drop{ID: "d", Tab: "a", Slot: -1}
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop || got[0].data != want {
		t.Fatalf("events %+v, want one unpositioned tear-off %+v", got, want)
	}
	if got := other.seen(); len(got) != 0 {
		t.Fatalf("the unready window got %+v", got)
	}
}

// A cancel that comes while Go looks for the window under the release still wins.
func TestCancelWhileGoLooksForTheWindowSendsNothing(t *testing.T) {
	s, main, d := grabService(t)
	withOther(t, s, true)
	found := pointerOver("other", 120, 10, 0)
	s.locate = func(windows map[string]*application.WebviewWindow) (string, int, int, bool) {
		s.cancelDrag("main", "")
		return found(windows)
	}
	g := newGrabState()
	g.post(grabUp, 900, 300)
	follow(t, s, d, g)
	if got := main.seen(); len(got) != 0 {
		t.Fatalf("events %+v after a cancel", got)
	}
}

// A grab that ends without the release (the compositor took the pointer) ends the drag with the tab in place.
func TestGrabLostWithoutAReleaseCancels(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	g.post(grabLost, 0, 0)
	g.post(grabUp, 300, 400)
	if !follow(t, s, d, g) {
		t.Fatal("the grab was not stopped")
	}
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDragEnd || got[0].data != "d" {
		t.Fatalf("events %+v, want only %s", got, eventTabDragEnd)
	}
}

// The first end counts: a lost grab reported after the release does not undo the drop.
func TestGrabKeepsTheFirstEnd(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	g.post(grabUp, 300, 400)
	g.post(grabLost, 0, 0)
	follow(t, s, d, g)
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDrop {
		t.Fatalf("events %+v, want the drop", got)
	}
}

// Escape in the page cancels: the follower stops the grab and sends nothing.
func TestCancelledGrabSendsNothing(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	s.cancelDrag("main", "d")
	if !follow(t, s, d, g) {
		t.Fatal("the grab was not stopped")
	}
	if got := main.seen(); len(got) != 0 {
		t.Fatalf("events %+v after a cancel", got)
	}
}

// A cancel from Go (a window closing, the app quitting, the account changing) that arrives with the release wins:
// the drag must not reorder or tear off in a window that is already flushing.
func TestCancelBeatsAReleaseReportedAtTheSameTime(t *testing.T) {
	for range 20 {
		s, main, d := grabService(t)
		g := newGrabState()
		g.post(grabUp, 300, 400)
		s.cancelDrag("main", "")
		follow(t, s, d, g)
		if got := main.seen(); len(got) != 0 {
			t.Fatalf("events %+v after a cancel", got)
		}
	}
}

// Every GDK event the source webview gets during the drag, and what it means. Button 1 shows as up before the
// release only when the compositor moved the pointer away (GTK clears it on that leave and enter).
func TestGrabClassifiesEveryEvent(t *testing.T) {
	type want struct {
		kind     grabKind
		reported bool
	}
	at := func(typ, button int, held bool, x, y float64) grabEvent {
		return grabEvent{typ: typ, button: button, held: held, x: x, y: y, width: 800, height: 600}
	}
	for _, c := range []struct {
		name   string
		event  grabEvent
		inside bool
		want   want
	}{
		{"motion held inside, was inside", at(gdkMotionNotify, 0, true, 10, 10), true, want{}},
		{"motion held outside, was inside", at(gdkMotionNotify, 0, true, -5, 10), true, want{grabOut, true}},
		{"motion held past the right edge", at(gdkMotionNotify, 0, true, 800, 10), true, want{grabOut, true}},
		{"motion held inside, was outside", at(gdkMotionNotify, 0, true, 10, 10), false, want{grabIn, true}},
		{"motion held outside, was outside", at(gdkMotionNotify, 0, true, 900, 700), false, want{}},
		{"motion without the button", at(gdkMotionNotify, 0, false, 10, 10), true, want{grabLost, true}},
		{"leave without the button", at(gdkLeaveNotify, 0, false, 512, 324), true, want{grabLost, true}},
		{"enter without the button", at(gdkEnterNotify, 0, false, 512, 324), false, want{grabLost, true}},
		{"leave with the button held", at(gdkLeaveNotify, 0, true, 1026, 127), true, want{}},
		{"enter with the button held", at(gdkEnterNotify, 0, true, 10, 10), false, want{}},
		{"press of button 1", at(gdkButtonPress, 1, true, 10, 10), true, want{grabLost, true}},
		{"press of button 3", at(gdkButtonPress, 3, true, 10, 10), true, want{}},
		{"release of button 1", at(gdkButtonRelease, 1, true, 1200, 164), false, want{grabUp, true}},
		{"release of button 3", at(gdkButtonRelease, 3, true, 10, 10), true, want{}},
		{"grab broken", at(gdkGrabBroken, 0, false, 0, 0), true, want{grabLost, true}},
		{"webview destroyed", at(gdkDestroy, 0, false, 0, 0), true, want{grabLost, true}},
		{"key press", at(8, 0, true, 0, 0), true, want{}},
	} {
		kind, reported := classify(c.event, c.inside)
		if reported != c.want.reported || (reported && kind != c.want.kind) {
			t.Errorf("%s: %v %v, want %v %v", c.name, kind, reported, c.want.kind, c.want.reported)
		}
	}
}

// A lost release ends the drag at the compositor's leave, before the pointer comes back over the window.
func TestGrabEndsAtTheLeaveThatShowsTheButtonUp(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	g.report(grabEvent{typ: gdkMotionNotify, held: true, x: -40, y: 300, width: 800, height: 600})
	g.report(grabEvent{typ: gdkLeaveNotify, held: false, x: 512, y: 324, width: 800, height: 600})
	g.report(grabEvent{typ: gdkButtonRelease, button: 1, held: true, x: 300, y: 400, width: 800, height: 600})
	follow(t, s, d, g)
	if got := main.seen(); len(got) != 1 || got[0].event != eventTabDragEnd {
		t.Fatalf("events %+v, want only %s", got, eventTabDragEnd)
	}
}

// The source page learns when the pointer leaves its window and where it comes back, as from the X11 follower.
func TestGrabTracksThePointerLeavingAndComingBack(t *testing.T) {
	s, main, d := grabService(t)
	g := newGrabState()
	done := make(chan struct{})
	go func() {
		s.followGrab(d, g, func() {})
		close(done)
	}()
	waitFor := func(n int) []emitted {
		t.Helper()
		for range 500 {
			if got := main.seen(); len(got) >= n {
				return got
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("events %+v, want %d", main.seen(), n)
		return nil
	}
	g.post(grabOut, -10, 50)
	if got := waitFor(1); got[0].event != eventTabTrack || got[0].data != (Track{Inside: false, X: -10, Y: 50}) {
		t.Fatalf("leaving: %+v", got)
	}
	g.post(grabIn, 20, 30)
	if got := waitFor(2); got[1].event != eventTabTrack || got[1].data != (Track{Inside: true, X: 20, Y: 30}) {
		t.Fatalf("coming back: %+v", got)
	}
	g.post(grabUp, 20, 10)
	<-done
	if got := main.seen(); len(got) != 3 || got[2].event != eventTabDrop {
		t.Fatalf("events %+v", got)
	}
}
