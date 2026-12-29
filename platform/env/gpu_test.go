// platform/env/gpu_test.go

package env

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyAnOpenableGPUDeviceCounts(t *testing.T) {
	dir := t.TempDir()
	node := filepath.Join(dir, "renderD128")
	if err := os.WriteFile(node, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	pattern := []string{filepath.Join(dir, "renderD*")}
	if !canOpenAny(pattern) {
		t.Error("an openable render node did not count")
	}
	if err := os.Chmod(node, 0); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 && canOpenAny(pattern) {
		t.Error("a render node without access counted")
	}
	if canOpenAny([]string{filepath.Join(dir, "card*"), filepath.Join(dir, "nvidiactl")}) {
		t.Error("a missing device counted")
	}
}
