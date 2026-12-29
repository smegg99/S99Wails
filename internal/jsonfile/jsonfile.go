// internal/jsonfile/jsonfile.go

// Package jsonfile keeps one small value in a JSON file, for the stores that remember a state between runs.
package jsonfile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/smegg99/s99base/common/atomicfile"
)

// Load reports false for a missing file and for one that does not decode, so the next save replaces a bad one.
func Load[T any](path string) (value T, ok bool, err error) {
	var none T
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return none, false, nil
	}
	return value, true, nil
}

// Save replaces the file whole, readable only by this user, and creates its directory first.
func Save(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, data)
}
