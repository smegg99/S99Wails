//go:build linux && cgo && gtk3

// shell/windows/pointerat_gtk3.go

package windows

/*
#cgo pkg-config: gtk+-3.0
#include "pointerat_gtk3.h"
*/
import "C"

import (
	"math"
	"unsafe"
)

// pointerWindow runs on GTK's GUI thread: the index in natives of the window the pointer is over and the pointer in
// its webview, in logical pixels; -1 when it is over none of them. natives are GtkWindows, C memory.
func pointerWindow(natives []unsafe.Pointer) (index, x, y int) {
	if len(natives) == 0 {
		return -1, 0, 0
	}
	var px, py C.double
	i := C.s99PointerWindow(&natives[0], C.int(len(natives)), &px, &py)
	return int(i), int(math.Floor(float64(px))), int(math.Floor(float64(py)))
}
