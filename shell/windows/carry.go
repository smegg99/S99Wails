// shell/windows/carry.go

package windows

import (
	"context"
	"encoding/json"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// maxCarryPayload bounds what a page may carry: an item's description, never a document.
const maxCarryPayload = 256 << 10

// CarryDrop is a carried item released over another window of the app; only that window gets it. X, Y are the
// pointer in its webview, in CSS pixels, so its page can find the element there. Payload is the source page's
// JSON, passed on untouched and never logged.
type CarryDrop struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Kind    string `json:"kind"`
	Payload string `json:"payload"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
}

// CarryEnd tells the source window where its carry went, once the release is decided: Target is the window that got
// carry:drop, "" when none did (a release over the source, another program or nothing, a lost release, a cancel from
// Go, the deadline). The source page lands the item only when Target is empty.
type CarryEnd struct {
	ID     string `json:"id"`
	Target string `json:"target"`
}

// carried is what a carry takes out of its window: the page's kind and payload.
type carried struct {
	kind, payload string
	// pageCancelled is set, under Service.mu, when the source page itself ended the carry: it needs no carry:end.
	pageCancelled bool
}

func init() {
	application.RegisterEvent[CarryDrop](eventCarryDrop)
	application.RegisterEvent[CarryEnd](eventCarryEnd)
}

// Carry follows a page item (a lesson, a tree row) dragged out of the calling window; its page keeps its own drag
// inside the window. Go watches the press in that window's webview on X11 and Wayland and, at the release, sends
// carry:drop to the ready window of the app under the pointer, other than the source. A release over anything else,
// a lost release, CancelCarry and the one-minute deadline send no drop. The source window gets carry:end once
// the carry is over, naming the window that got the drop or "", except after its own CancelCarry. False leaves the item to the page alone:
// Windows, macOS, a touch drag, a button already up. Payload is JSON of at most 256 KiB.
func (s *Service) Carry(ctx context.Context, owner, id, kind, payload string) (bool, error) {
	return s.carry(CallingName(ctx), owner, id, kind, payload, s.nativeCarrier)
}

// carry holds the carry, as a drag, and runs the follower find returns; nil leaves Go nothing to hold.
func (s *Service) carry(source, owner, id, kind, payload string, find func(*application.WebviewWindow, *nativeDrag) func()) (bool, error) {
	if len(payload) > maxCarryPayload || !json.Valid([]byte(payload)) {
		return false, ErrTransfer
	}
	d := &nativeDrag{id: id, source: source, carry: &carried{kind: kind, payload: payload}, cancel: make(chan struct{})}
	win, err := s.hold(owner, d)
	if err != nil {
		return false, err
	}
	follow := find(win, d)
	if follow == nil {
		s.clearDrag(d)
		return false, nil
	}
	go follow()
	return true, nil
}

// nativeCarrier watches the press in the source webview, on X11 or Wayland, while its button is still held.
func (s *Service) nativeCarrier(win *application.WebviewWindow, d *nativeDrag) func() {
	if win == nil {
		return nil
	}
	grab := newGrabState()
	var watch *pointerGrab
	application.InvokeSync(func() { watch = watchGrab(win.NativeWindow(), grab, true) })
	if watch == nil {
		return nil
	}
	return func() { s.followCarry(d, grab, func() { application.InvokeSync(watch.stop) }) }
}

// followCarry waits for the release in the source webview, then asks which window the pointer is over; stop ends
// the grab's watch.
func (s *Service) followCarry(d *nativeDrag, g *grabState, stop func()) {
	target := ""
	defer func() {
		stop()
		s.clearDrag(d)
		s.mu.Lock()
		pageKnows := d.carry.pageCancelled
		s.mu.Unlock()
		if !pageKnows {
			s.registry.Emit(d.source, eventCarryEnd, CarryEnd{ID: d.id, Target: target})
		}
	}()
	if kind, _, _, ended := awaitGrab(d, g, func(Track) {}); !ended || kind != grabUp {
		return
	}
	found, x, y, ok := s.windowAt(releaseWait)
	if !ok || found == d.source {
		return
	}
	// A cancel, an account change, a quit or the target's close while Go looked: the item lands nowhere.
	s.mu.Lock()
	open := s.drag == d && !s.quitting && s.closeToken[found] == ""
	s.mu.Unlock()
	if open {
		target = found
		s.registry.Emit(found, eventCarryDrop, CarryDrop{ID: d.id, Source: d.source, Kind: d.carry.kind, Payload: d.carry.payload, X: x, Y: y})
	}
}

// CancelCarry ends the calling window's carry with id; nothing is dropped.
func (s *Service) CancelCarry(ctx context.Context, id string) {
	s.cancelCarry(CallingName(ctx), id)
}

func (s *Service) cancelCarry(source, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.drag; d != nil && d.carry != nil && d.source == source && d.id == id {
		d.carry.pageCancelled = true
		close(d.cancel)
		s.drag = nil
	}
}
