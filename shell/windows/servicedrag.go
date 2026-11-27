// shell/windows/servicedrag.go

package windows

import (
	"context"
	"encoding/base64"
	"maps"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// nativeDrag is the one drag Go follows at a time: a tab's, or a carry when carry is set.
type nativeDrag struct {
	id, source, tab string
	// face is the page's opaque tab description, passed on with every hover.
	face   string
	carry  *carried
	cancel chan struct{}
	// image is the page's picture of the dragged tab, kept for the X11
	// follower; version counts its arrivals, so it applies each one once.
	// paint shows a picture at once at the pointer, inside the window too
	// (Wayland), and nothing is kept then. All three under Service.mu.
	image   *dragImage
	version int
	paint   func(*dragImage) bool
}

// dragImage is a PNG at scale device pixels per logical pixel, held at X, Y from its top left.
type dragImage struct {
	png   []byte
	scale int
	x, y  int
}

// Track tells the source window whether the pointer is outside or back over it at X, Y in its own coordinates.
type Track struct {
	Inside bool `json:"inside"`
	X      int  `json:"x"`
	Y      int  `json:"y"`
}

func init() {
	application.RegisterEvent[Drop](eventTabDrop)
	application.RegisterEvent[*Drop](eventTabHover)
	application.RegisterEvent[Track](eventTabTrack)
}

// DragImage hands the followed drag its picture: a base64 PNG at scale, held at x, y. True when Go now shows it at
// the pointer everywhere, inside the source window too (Wayland), so the page hides its own; false when Go shows it
// only outside the window (X11) or not at all.
func (s *Service) DragImage(ctx context.Context, id, png string, scale, x, y int) (bool, error) {
	return s.dragImage(CallingName(ctx), id, png, scale, x, y)
}

func (s *Service) dragImage(source, id, png string, scale, x, y int) (bool, error) {
	data, err := base64.StdEncoding.DecodeString(png)
	if err != nil || len(data) == 0 {
		return false, ErrTransfer
	}
	s.mu.Lock()
	d := s.drag
	if d == nil || d.id != id || d.source != source || d.carry != nil {
		s.mu.Unlock()
		return false, nil
	}
	image := &dragImage{png: data, scale: max(scale, 1), x: x, y: y}
	paint := d.paint
	if paint == nil {
		d.image = image
		d.version++
	}
	s.mu.Unlock()
	return paint != nil && paint(image), nil
}

// pendingImage returns the drag's picture when it changed since version seen.
func (s *Service) pendingImage(d *nativeDrag, seen int) (*dragImage, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.version == seen {
		return nil, seen
	}
	return d.image, d.version
}

// Strip records client-relative rectangles, not native screen coordinates.
func (s *Service) Strip(ctx context.Context, strip Strip) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.strips == nil {
		s.strips = map[string]Strip{}
	}
	s.strips[CallingName(ctx)] = strip
}

// BeginDrag follows the drag in Go, which then decides it: across windows through X11's global pointer, or on
// Wayland through the source window's pointer grab. False leaves the drag to the page (Windows, macOS, touch).
func (s *Service) BeginDrag(ctx context.Context, owner, id, tab, face string) (bool, error) {
	return s.startDrag(CallingName(ctx), owner, id, tab, face, s.nativeFollower)
}

// followBy is who follows a drag and decides it.
type followBy int

const (
	followPage followBy = iota
	followPointer
	followWindowGrab
)

// startDrag holds the drag and runs the follower that find picks; the page leaves Go nothing to hold.
func (s *Service) startDrag(source, owner, id, tab, face string, find func(*application.WebviewWindow, *nativeDrag) (followBy, func())) (bool, error) {
	drag := &nativeDrag{id: id, source: source, tab: tab, face: face, cancel: make(chan struct{})}
	win, err := s.hold(owner, drag)
	if err != nil {
		return false, err
	}
	by, follow := find(win, drag)
	if by == followPage {
		s.clearDrag(drag)
		return false, nil
	}
	go follow()
	return true, nil
}

// hold makes d the one drag Go follows and returns its source window. It refuses another owner, and a drag or a
// carry already running, a quit or a close of the source window (ErrBusy).
func (s *Service) hold(owner string, d *nativeDrag) (*application.WebviewWindow, error) {
	if err := s.owns(owner); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.owner != owner || s.drag != nil || s.quitting || s.closeToken[d.source] != "" {
		return nil, ErrBusy
	}
	s.drag = d
	return s.native[d.source], nil
}

// nativeFollower asks GTK, on its thread, whether X11's global pointer or the source window's grab can follow the
// drag. The grab also shows the drag's picture at the pointer, as its cursor.
func (s *Service) nativeFollower(win *application.WebviewWindow, d *nativeDrag) (followBy, func()) {
	grab := newGrabState()
	var watch *pointerGrab
	probe := func() (global, grabbed bool) {
		application.InvokeSync(func() {
			if _, _, _, global = Pointer(); !global && win != nil {
				watch = watchGrab(win.NativeWindow(), grab, false)
			}
		})
		return global, watch != nil
	}
	picture := func(image *dragImage) (shown bool) {
		application.InvokeSync(func() { shown = watch.picture(image) })
		return shown
	}
	return s.follower(d, grab, probe, func() { application.InvokeSync(watch.stop) }, picture)
}

// follower picks who follows the drag: X11's global pointer, else the source window's pointer grab, which only
// Wayland offers and only while the button that started the drag is held, else the page (Windows, macOS, a touch
// drag, a button already up). stop ends the grab's watch; picture shows the drag's picture through the grab.
func (s *Service) follower(d *nativeDrag, grab *grabState, probe func() (global, grabbed bool), stop func(), picture func(*dragImage) bool) (followBy, func()) {
	switch global, grabbed := probe(); {
	case global:
		return followPointer, func() { s.followDrag(d) }
	case grabbed:
		s.mu.Lock()
		d.paint = picture
		s.mu.Unlock()
		return followWindowGrab, func() { s.followGrab(d, grab, stop) }
	}
	return followPage, nil
}

func (s *Service) clearDrag(d *nativeDrag) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drag == d {
		s.drag = nil
	}
}

func (s *Service) CancelDrag(ctx context.Context, id string) {
	s.cancelDrag(CallingName(ctx), id)
}
func (s *Service) cancelDrag(source, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.drag; d != nil && (source == "" || source == d.source) && (id == "" || id == d.id) {
		close(d.cancel)
		s.drag = nil
	}
}

func (s *Service) followDrag(d *nativeDrag) {
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(time.Minute)
	defer deadline.Stop()
	lastTarget := ""
	seen := 0
	// The page follows the pointer over its own window; past it the floating
	// picture does, and the page is told to hide its own.
	overSource := true
	defer func() {
		application.InvokeSync(floatClear)
		if lastTarget != "" {
			s.registry.Emit(lastTarget, eventTabHover, nil)
		}
		s.clearDrag(d)
	}()
	for {
		select {
		case <-d.cancel:
			return
		case <-deadline.C:
			s.registry.Emit(d.source, eventTabDragEnd, d.id)
			return
		case <-ticker.C:
		}
		s.mu.Lock()
		native := make(map[string]*application.WebviewWindow, len(s.native))
		strips := make(map[string]Strip, len(s.strips))
		for name, win := range s.native {
			native[name] = win
			strips[name] = s.strips[name]
		}
		s.mu.Unlock()
		drop := Drop{ID: d.id, Tab: d.tab, Slot: -1, Positioned: true}
		held, supported, over := false, false, false
		var origin [2]int
		image, version := s.pendingImage(d, seen)
		application.InvokeSync(func() {
			if version != seen && image != nil {
				floatImage(image.png, image.scale, image.x, image.y)
			}
			drop.X, drop.Y, held, supported = Pointer()
			if !supported {
				return
			}
			if win := native[d.source]; win != nil {
				origin[0], origin[1], over = Under(win.NativeWindow())
			}
			floatAt(held && !over, drop.X, drop.Y)
			for name, win := range native {
				x, y, under := Under(win.NativeWindow())
				if !under {
					continue
				}
				source := ""
				if name == d.source {
					source = d.tab
				}
				if slot := strips[name].dropSlot(drop.X-x, drop.Y-y, source); slot >= 0 {
					drop.Target, drop.Slot = name, slot
				}
				break
			}
		})
		select {
		case <-d.cancel:
			return
		default:
		}
		seen = version
		if !supported {
			return
		}
		if held && over != overSource {
			overSource = over
			s.registry.Emit(d.source, eventTabTrack, Track{Inside: over, X: drop.X - origin[0], Y: drop.Y - origin[1]})
		}
		if drop.Target != lastTarget && lastTarget != "" {
			s.registry.Emit(lastTarget, eventTabHover, nil)
		}
		lastTarget = drop.Target
		if !held {
			s.registry.Emit(d.source, eventTabDrop, drop)
			return
		}
		if drop.Target != "" && drop.Target != d.source {
			drop.Face = d.face
			s.registry.Emit(drop.Target, eventTabHover, drop)
		}
	}
}

// followGrab follows a Wayland drag through the source window's pointer grab: the compositor keeps the pressed
// button's pointer on that window wherever it goes, and GTK reports the release there. The release decides, as on
// X11: on the window's own strip it moves the tab to that slot, over another window of the app it moves it there,
// anywhere else it tears the tab off. A release that never reaches the window (classify tells) leaves the tab in
// place.
// No compositor drag runs, so other programs under the pointer neither take focus nor rise.
func (s *Service) followGrab(d *nativeDrag, g *grabState, stop func()) {
	defer func() {
		stop()
		s.clearDrag(d)
	}()
	kind, x, y, ended := awaitGrab(d, g, func(track Track) { s.registry.Emit(d.source, eventTabTrack, track) })
	switch {
	case !ended:
	case kind == grabLost:
		s.registry.Emit(d.source, eventTabDragEnd, d.id)
	default:
		// Looking for the window under the release takes a moment; a cancel in it still wins.
		if drop := s.grabDrop(d, x, y); !cancelled(d) {
			s.registry.Emit(d.source, eventTabDrop, drop)
		}
	}
}

// awaitGrab waits for the end of the drag d whose grab g reports: the release at x, y in the source webview
// (grabUp), or a release that went elsewhere or the one-minute deadline (grabLost). ended is false when the page or
// Go cancelled the drag. crossed hears the pointer leave the webview and come back.
func awaitGrab(d *nativeDrag, g *grabState, crossed func(Track)) (kind grabKind, x, y int, ended bool) {
	deadline := time.NewTimer(time.Minute)
	defer deadline.Stop()
	inside := true
	for {
		select {
		case <-d.cancel:
			return grabLost, 0, 0, false
		case <-deadline.C:
			return grabLost, 0, 0, true
		case <-g.wake:
		}
		// A cancel from Go (a close, the quit, an account change) can arrive with the release; it wins.
		if cancelled(d) {
			return grabLost, 0, 0, false
		}
		kind, x, y := g.read()
		if kind == grabUp || kind == grabLost {
			return kind, x, y, true
		}
		if in := kind == grabIn; in != inside {
			inside = in
			crossed(Track{Inside: in, X: x, Y: y})
		}
	}
}

// cancelled reports a cancel of d by its page or by Go.
func cancelled(d *nativeDrag) bool {
	select {
	case <-d.cancel:
		return true
	default:
		return false
	}
}

// grabKind is what an event during a Wayland drag means: the pointer went in or out of the source webview, the
// button was released there, or the release went elsewhere.
type grabKind int

const (
	grabIn grabKind = iota
	grabOut
	grabUp
	grabLost
)

// grabState holds the grab's latest report: written on GTK's thread, which must never block, and read by
// awaitGrab after a wake. The pointer at X, Y is in the source webview's coordinates. A release or a loss is final.
type grabState struct {
	mu   sync.Mutex
	wake chan struct{}
	kind grabKind
	x, y int
}

func newGrabState() *grabState { return &grabState{wake: make(chan struct{}, 1)} }

// GDK's event types (GdkEventType) that classify reads; grab_gtk3.go fails to build if one differs from GDK's.
const (
	gdkDestroy       = 1
	gdkMotionNotify  = 3
	gdkButtonPress   = 4
	gdkButtonRelease = 7
	gdkEnterNotify   = 10
	gdkLeaveNotify   = 11
	gdkGrabBroken    = 35
)

// grabEvent is one GDK event the source webview got during the drag, as GTK delivered it: its type, its button,
// whether button 1 was held, and the pointer at x, y in a webview width by height, in logical pixels.
type grabEvent struct {
	typ           int
	button        int
	held          bool
	x, y          float64
	width, height int
}

// classify tells what e means for a drag whose pointer was last inside the webview or not. The release of
// button 1 ends it there. A new press of button 1, a broken grab or a destroyed webview mean the release went
// elsewhere; so does a motion or a crossing with button 1 up, because GTK clears the button only when the
// compositor moves the pointer away while it is held.
func classify(e grabEvent, inside bool) (grabKind, bool) {
	switch e.typ {
	case gdkButtonRelease:
		return grabUp, e.button == 1
	case gdkButtonPress:
		return grabLost, e.button == 1
	case gdkGrabBroken, gdkDestroy:
		return grabLost, true
	case gdkEnterNotify, gdkLeaveNotify:
		return grabLost, !e.held
	case gdkMotionNotify:
		if !e.held {
			return grabLost, true
		}
		in := e.x >= 0 && e.y >= 0 && e.x < float64(e.width) && e.y < float64(e.height)
		switch {
		case in == inside:
			return grabIn, false
		case in:
			return grabIn, true
		}
		return grabOut, true
	}
	return grabIn, false
}

// report takes an event from GTK's thread; only what changes the drag wakes awaitGrab.
func (g *grabState) report(e grabEvent) {
	g.mu.Lock()
	kind, changed := classify(e, g.kind == grabIn)
	g.mu.Unlock()
	if changed {
		g.post(kind, int(math.Floor(e.x)), int(math.Floor(e.y)))
	}
}

func (g *grabState) post(kind grabKind, x, y int) {
	g.mu.Lock()
	if g.kind != grabUp && g.kind != grabLost {
		g.kind, g.x, g.y = kind, x, y
	}
	g.mu.Unlock()
	select {
	case g.wake <- struct{}{}:
	default:
	}
}

func (g *grabState) read() (grabKind, int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.kind, g.x, g.y
}

// grabDrop is the release at x, y in the source webview: a move to the slot under it on the source strip; over
// another ready window of the app a move there, to the slot under the pointer on its strip or else to its end (-1
// when Go has no strip of it); anywhere else a tear-off without a position, since Wayland gives none.
func (s *Service) grabDrop(d *nativeDrag, x, y int) Drop {
	s.mu.Lock()
	strip := s.strips[d.source]
	s.mu.Unlock()
	drop := Drop{ID: d.id, Tab: d.tab, Slot: -1}
	if slot := strip.hit(x, y, d.tab); slot >= 0 {
		drop.Target, drop.Slot = d.source, slot
		return drop
	}
	target, x, y, ok := s.windowAt(releaseWait)
	if !ok || target == d.source {
		return drop
	}
	s.mu.Lock()
	strip = s.strips[target]
	s.mu.Unlock()
	drop.Target, drop.Slot = target, strip.dropSlot(x, y, "")
	return drop
}

// releaseWait is how long windowAt looks for the window under a release. GDK names the window the pointer entered
// at the first poll after the release on Wayland and X11 (2026-11-25 spike); a few more polls cover a slow
// compositor.
const releaseWait = 150 * time.Millisecond

// windowAt asks GTK, every 16 ms for up to wait, which app window the pointer is over and where in its webview, in
// logical pixels. It stops at the first window found, the source too. ok is false over another program or the
// desktop, and over a window whose page has not called Ready (its page could not take a drop yet; an account
// change resets every page).
func (s *Service) windowAt(wait time.Duration) (name string, x, y int, ok bool) {
	s.mu.Lock()
	windows := maps.Clone(s.native)
	s.mu.Unlock()
	poll := time.NewTicker(16 * time.Millisecond)
	defer poll.Stop()
	deadline := time.After(wait)
	for {
		if name, x, y, found := s.locate(windows); found {
			if !s.registry.ready(name) {
				return "", 0, 0, false
			}
			return name, x, y, true
		}
		select {
		case <-deadline:
			return "", 0, 0, false
		case <-poll.C:
		}
	}
}

// locatePointer is Service.locate outside tests: it asks GTK, on its thread, which of windows the pointer is over.
func locatePointer(windows map[string]*application.WebviewWindow) (name string, x, y int, found bool) {
	names := make([]string, 0, len(windows))
	natives := make([]unsafe.Pointer, 0, len(windows))
	index := -1
	application.InvokeSync(func() {
		for name, win := range windows {
			names = append(names, name)
			natives = append(natives, win.NativeWindow())
		}
		index, x, y = pointerWindow(natives)
	})
	if index < 0 {
		return "", 0, 0, false
	}
	return names[index], x, y, true
}

// TearOff opens the tab in a new window: at x, y on the screen when positioned (an X11 drop), else where the window manager puts it.
func (s *Service) TearOff(ctx context.Context, owner, tab, payload string, x, y int, positioned bool) (Offer, error) {
	var geometry *Geometry
	if positioned {
		geometry = &Geometry{X: x - 100, Y: y - 20, Width: s.options.Width, Height: s.options.Height}
		for _, screen := range application.Get().Screen.GetAll() {
			area := screen.WorkArea
			if x >= area.X && y >= area.Y && x < area.X+area.Width && y < area.Y+area.Height {
				geometry.Monitor = screen.ID
				break
			}
		}
	}
	return s.move(ctx, owner, "", tab, -1, payload, geometry)
}
