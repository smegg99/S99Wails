//go:build !linux || !cgo || !gtk3

// shell/windows/grab_other.go

package windows

import "unsafe"

// pointerGrab exists only with GTK; elsewhere no window reports its pointer grab and the page decides the drag or carry.
type pointerGrab struct{}

func watchGrab(unsafe.Pointer, *grabState, bool) *pointerGrab { return nil }
func (*pointerGrab) picture(*dragImage) bool                  { return false }
func (*pointerGrab) stop()                                    {}
