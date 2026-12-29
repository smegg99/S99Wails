// platform/env/webview.go

package env

import (
	"os"
	"path/filepath"
	"runtime"
)

// SetDialogLanguage sets the language of GTK's file dialogs, which follow LANGUAGE. GTK reads it once, so a change
// applies from the next start. Other systems draw the dialogs in their own language.
func SetDialogLanguage(code string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	return os.Setenv("LANGUAGE", code)
}

// WebviewData creates and returns WebView2's profile folder in data, the app's local data folder, for
// WindowsOptions.WebviewUserDataPath: by default Wails puts it in the roaming profile. It is empty when it cannot be
// created, and off Windows, where the option means nothing.
func WebviewData(data string) string {
	if runtime.GOOS != "windows" {
		return ""
	}
	dir := filepath.Join(data, "webview")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	return dir
}
