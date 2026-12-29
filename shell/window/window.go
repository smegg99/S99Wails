// shell/window/window.go

// Package window holds helpers for Wails v3 webview window options.
package window

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/smegg99/s99wails/v2/platform/env"
)

// Limits are resize constraints; a zero field is unset.
type Limits struct {
	MinWidth  int
	MinHeight int
	MaxWidth  int
	MaxHeight int
}

// Apply writes the non-zero limits onto opts. Call before app.Window.NewWithOptions.
func Apply(opts *application.WebviewWindowOptions, l Limits) {
	if l.MinWidth > 0 {
		opts.MinWidth = l.MinWidth
	}
	if l.MinHeight > 0 {
		opts.MinHeight = l.MinHeight
	}
	if l.MaxWidth > 0 {
		opts.MaxWidth = l.MaxWidth
	}
	if l.MaxHeight > 0 {
		opts.MaxHeight = l.MaxHeight
	}
}

// GPUPolicy is LinuxWindow.WebviewGpuPolicy for this computer. Without a GPU device llvmpipe would redraw the whole
// window on every frame, so compositing is turned off.
func GPUPolicy() application.WebviewGpuPolicy {
	if env.HasGPU() {
		return application.WebviewGpuPolicyAlways
	}
	return application.WebviewGpuPolicyNever
}

// TitleBarTheme is WindowsWindow.Theme for a theme named "dark" or "light"; any other name follows the system. Wails
// cannot change it later, so a theme picked meanwhile reaches only the next window.
func TitleBarTheme(theme string) application.Theme {
	switch theme {
	case "dark":
		return application.Dark
	case "light":
		return application.Light
	}
	return application.SystemDefault
}
