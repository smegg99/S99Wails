//go:build linux && cgo && gtk3

// shell/windows/float_gtk3.go

package windows

/*
#cgo pkg-config: gtk+-3.0
#include "float_gtk3.h"
*/
import "C"

import "unsafe"

// The functions below run on GTK's GUI thread only.

// floatImage takes the page's PNG of the dragged tab, held at x, y logical pixels.
func floatImage(png []byte, scale, x, y int) bool {
	if len(png) == 0 {
		return false
	}
	return C.s99FloatImage(unsafe.Pointer(&png[0]), C.int(len(png)), C.int(scale), C.int(x), C.int(y)) != 0
}

func floatAt(show bool, x, y int) {
	shown := C.int(0)
	if show {
		shown = 1
	}
	C.s99FloatAt(shown, C.int(x), C.int(y))
}

func floatClear() { C.s99FloatClear() }
