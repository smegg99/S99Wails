//go:build !linux || !cgo || !gtk3

// shell/windows/float_other.go

package windows

func floatImage([]byte, int, int, int) bool { return false }
func floatAt(bool, int, int)                {}
func floatClear()                           {}
