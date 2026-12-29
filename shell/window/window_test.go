// shell/window/window_test.go

package window

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestTheTitleBarFollowsTheAppTheme(t *testing.T) {
	for theme, want := range map[string]application.Theme{"dark": application.Dark, "light": application.Light, "auto": application.SystemDefault} {
		if got := TitleBarTheme(theme); got != want {
			t.Errorf("%s: title bar %v, want %v", theme, got, want)
		}
	}
}
