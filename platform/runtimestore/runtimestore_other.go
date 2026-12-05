//go:build !windows

// platform/runtimestore/runtimestore_other.go

package runtimestore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Store is one application's directory inside the runtime directory.
type Store struct {
	dir string
}

// Open returns the store for app under $XDG_RUNTIME_DIR, creating it 0700.
func Open(app string) (*Store, error) {
	return OpenIn(os.Getenv("XDG_RUNTIME_DIR"), app)
}

// OpenIn is Open against an explicit runtime directory, for tests and harnesses.
func OpenIn(runtimeDir, app string) (*Store, error) {
	if err := checkApp(app); err != nil {
		return nil, err
	}
	if runtimeDir == "" || !filepath.IsAbs(runtimeDir) {
		return nil, ErrUnavailable
	}
	info, err := os.Stat(runtimeDir)
	if err != nil || !info.IsDir() || !private(info) {
		return nil, ErrUnavailable
	}
	dir := filepath.Join(runtimeDir, app)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("runtimestore: %w", err)
	}
	info, err = os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: %w", err)
	}
	if !info.IsDir() || !private(info) {
		return nil, fmt.Errorf("runtimestore: %s is not a private directory", dir)
	}
	return &Store{dir: dir}, nil
}

// Dir reports the directory the values live in.
func (s *Store) Dir() string { return s.dir }

// Get reports the value stored under key, or ErrNotFound.
func (s *Store) Get(key string) (string, error) {
	data, err := os.ReadFile(s.path(key))
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("runtimestore: %w", err)
	}
	return string(data), nil
}

// Set stores value under key, readable by this user only, replacing it whole.
func (s *Store) Set(key, value string) error {
	temp, err := os.CreateTemp(s.dir, ".set-*")
	if err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	// Cleans up a failed set; after the rename the file is gone, so the error means nothing.
	defer func() { _ = os.Remove(temp.Name()) }()
	if _, err := temp.WriteString(value); err != nil {
		_ = temp.Close()
		return fmt.Errorf("runtimestore: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	if err := os.Rename(temp.Name(), s.path(key)); err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	return nil
}

// Delete removes the value under key; a key with no value is not an error.
func (s *Store) Delete(key string) error {
	if err := os.Remove(s.path(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("runtimestore: %w", err)
	}
	return nil
}

// path is the file holding key's value.
func (s *Store) path(key string) string { return filepath.Join(s.dir, valueName(key)) }
