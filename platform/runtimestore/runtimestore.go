// platform/runtimestore/runtimestore.go

// Package runtimestore keeps small per-user values that the end of the login session clears:
// files under $XDG_RUNTIME_DIR on unix, DPAPI-sealed values in a volatile HKCU key on Windows.
package runtimestore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
)

// ErrUnavailable means no XDG_RUNTIME_DIR, or one that is not this user's private directory; Windows always has a store.
var ErrUnavailable = errors.New("runtimestore: no private runtime directory")

// ErrNotFound is a key with no value stored.
var ErrNotFound = errors.New("runtimestore: not found")

var appName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// checkApp refuses an app name that is not one plain directory or registry key name.
func checkApp(app string) error {
	if !appName.MatchString(app) {
		return fmt.Errorf("runtimestore: invalid app name %q", app)
	}
	return nil
}

// valueName names a key's file or registry value by its hash, so any key is a safe name.
func valueName(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}
