// platform/env/webview_test.go

package env

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestOnlyGTKTakesTheDialogLanguage(t *testing.T) {
	t.Setenv("LANGUAGE", "de")
	if err := SetDialogLanguage("pl"); err != nil {
		t.Fatal(err)
	}
	want := "de"
	if runtime.GOOS == "linux" {
		want = "pl"
	}
	if got := os.Getenv("LANGUAGE"); got != want {
		t.Errorf("LANGUAGE = %q, want %q", got, want)
	}
}

func TestOnlyWindowsHasAWebviewFolder(t *testing.T) {
	data := t.TempDir()
	want := ""
	if runtime.GOOS == "windows" {
		want = filepath.Join(data, "webview")
	}
	if got := WebviewData(data); got != want {
		t.Errorf("folder = %q, want %q", got, want)
	}
	if entries, err := os.ReadDir(data); err != nil || (len(entries) == 1) != (want != "") {
		t.Errorf("data folder holds %v, %v", entries, err)
	}
}
