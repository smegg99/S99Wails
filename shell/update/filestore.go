// shell/update/filestore.go

package update

import (
	"fmt"

	"github.com/smegg99/s99wails/v2/internal/jsonfile"
)

// FileStore keeps the update choices in one JSON file, created with its directory on first save.
func FileStore(path string) Store { return fileStore(path) }

type fileStore string

// Load reports false for a missing file and for one that does not decode, so the next save replaces a bad one.
func (f fileStore) Load() (Memory, bool, error) {
	memory, ok, err := jsonfile.Load[Memory](string(f))
	if err != nil {
		return Memory{}, false, fmt.Errorf("update: load memory: %w", err)
	}
	return memory, ok, nil
}

// Save replaces the file whole, so an interrupted save keeps the previous choices.
func (f fileStore) Save(memory Memory) error {
	if err := jsonfile.Save(string(f), memory); err != nil {
		return fmt.Errorf("update: save memory: %w", err)
	}
	return nil
}
