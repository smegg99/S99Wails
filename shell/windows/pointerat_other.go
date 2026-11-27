//go:build !linux || !cgo || !gtk3

// shell/windows/pointerat_other.go

package windows

import "unsafe"

// pointerWindow needs GTK; elsewhere no window is found under the pointer.
func pointerWindow([]unsafe.Pointer) (index, x, y int) { return -1, 0, 0 }
