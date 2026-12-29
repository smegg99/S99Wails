// shell/update/filestore_test.go

package update

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestFileStoreKeepsTheChoices(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "update.json")
	store := FileStore(path)
	if memory, ok, err := store.Load(); err != nil || ok || memory != (Memory{}) {
		t.Fatalf("missing file = %+v, %v, %v", memory, ok, err)
	}
	want := Memory{Ignored: "1.0.2", Notes: "1.0.1"}
	if err := store.Save(want); err != nil {
		t.Fatalf("save: %v", err)
	}
	if memory, ok, err := FileStore(path).Load(); err != nil || !ok || memory != want {
		t.Fatalf("round trip = %+v, %v, %v", memory, ok, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestFileStoreTakesABadFileForAMissingOne(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "update.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if memory, ok, err := FileStore(path).Load(); err != nil || ok || memory != (Memory{}) {
		t.Fatalf("garbage = %+v, %v, %v", memory, ok, err)
	}
	if _, _, err := FileStore(dir).Load(); err == nil {
		t.Fatal("a directory read as update.json")
	}
}
