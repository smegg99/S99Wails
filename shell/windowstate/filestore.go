// shell/windowstate/filestore.go

package windowstate

import "github.com/smegg99/s99wails/v2/internal/jsonfile"

// FileStore keeps the geometry in one JSON file, created with its directory on first save.
func FileStore(path string) Store { return fileStore(path) }

type fileStore string

// Load reports false for a missing or unreadable file, so the next save replaces a bad one.
func (f fileStore) Load() (State, bool, error) { return jsonfile.Load[State](string(f)) }

// Save replaces the file whole, so an interrupted save keeps the previous geometry.
func (f fileStore) Save(state State) error { return jsonfile.Save(string(f), state) }
