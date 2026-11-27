//go:build linux && cgo && gtk3

// shell/windows/grab_gtk3.go

package windows

/*
#cgo pkg-config: gtk+-3.0 xcursor
#cgo LDFLAGS: -lm
#include "grab_gtk3.h"
*/
import "C"

import (
	"runtime/cgo"
	"unsafe"
)

// classify reads GDK's event types by value; each index below is out of range, and the build fails, if a value differs.
var (
	_ = [1]struct{}{}[gdkDestroy-C.GDK_DESTROY]
	_ = [1]struct{}{}[gdkMotionNotify-C.GDK_MOTION_NOTIFY]
	_ = [1]struct{}{}[gdkButtonPress-C.GDK_BUTTON_PRESS]
	_ = [1]struct{}{}[gdkButtonRelease-C.GDK_BUTTON_RELEASE]
	_ = [1]struct{}{}[gdkEnterNotify-C.GDK_ENTER_NOTIFY]
	_ = [1]struct{}{}[gdkLeaveNotify-C.GDK_LEAVE_NOTIFY]
	_ = [1]struct{}{}[gdkGrabBroken-C.GDK_GRAB_BROKEN]
)

// pointerGrab watches a source window's pointer grab; it starts, shows its picture and stops on GTK's GUI thread
// only.
type pointerGrab struct {
	grab    *C.S99Grab
	handle  cgo.Handle
	stopped bool
}

// watchGrab passes the drag's events in native's webview to state; nil when the button that started the drag is
// already up, or for a tab drag (carry false) when the window is not on Wayland. For a tab drag it also hands WebKit
// the release the compositor kept.
func watchGrab(native unsafe.Pointer, state *grabState, carry bool) *pointerGrab {
	handle := cgo.NewHandle(state)
	carried := C.int(0)
	if carry {
		carried = 1
	}
	grab := C.s99GrabStart(native, C.uintptr_t(handle), carried)
	if grab == nil {
		handle.Delete()
		return nil
	}
	return &pointerGrab{grab: grab, handle: handle}
}

// picture makes the drag's picture ride the pointer as its cursor until the release: inside the window and
// outside it, over other windows and screens. False when it cannot (not Wayland, the button already up, a PNG GTK
// cannot read) or the watch has stopped.
func (g *pointerGrab) picture(image *dragImage) bool {
	if g.stopped || len(image.png) == 0 {
		return false
	}
	return C.s99GrabPicture(g.grab, unsafe.Pointer(&image.png[0]), C.int(len(image.png)), C.int(image.scale), C.int(image.x), C.int(image.y)) != 0
}

// stop gives the pointer its cursor back and disconnects the handlers first, so no report can arrive with the
// deleted handle.
func (g *pointerGrab) stop() {
	g.stopped = true
	C.s99GrabStop(g.grab)
	g.handle.Delete()
}

//export s99wailsGrab
func s99wailsGrab(handle C.uintptr_t, typ, button, held C.int, x, y C.double, width, height C.int) {
	cgo.Handle(handle).Value().(*grabState).report(grabEvent{
		typ: int(typ), button: int(button), held: held != 0,
		x: float64(x), y: float64(y), width: int(width), height: int(height),
	})
}
