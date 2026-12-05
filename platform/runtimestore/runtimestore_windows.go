//go:build windows

// platform/runtimestore/runtimestore_windows.go

package runtimestore

import (
	"bytes"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// regOptionVolatile keeps a key in memory only, so Windows drops it when the user's hive unloads at logoff.
const regOptionVolatile = 0x1

// regCreateKeyEx is called directly because registry.CreateKey always makes a key that outlives the logon.
var regCreateKeyEx = windows.NewLazySystemDLL("advapi32.dll").NewProc("RegCreateKeyExW")

// Store keeps values DPAPI-sealed for this Windows user in a volatile key under HKEY_CURRENT_USER.
type Store struct {
	path string
	app  string
}

// Open returns the store for app at HKCU\Software\<app>-runtime, which logoff clears as logout clears $XDG_RUNTIME_DIR.
func Open(app string) (*Store, error) {
	if err := checkApp(app); err != nil {
		return nil, err
	}
	// Directly under Software: RegCreateKeyEx would make a missing parent volatile too, and no lasting key fits under one.
	// The suffix keeps it apart from HKCU\Software\<app>, where an application keeps its lasting settings.
	path := `Software\` + app + `-runtime`
	key, err := createVolatile(path)
	if err != nil {
		return nil, fmt.Errorf("runtimestore: %w", err)
	}
	if err := key.Close(); err != nil {
		return nil, fmt.Errorf("runtimestore: %w", err)
	}
	return &Store{path: path, app: app}, nil
}

// Get reports the value stored under key, or ErrNotFound.
func (s *Store) Get(key string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.path, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("runtimestore: %w", err)
	}
	defer func() { _ = k.Close() }()
	sealed, _, err := k.GetBinaryValue(valueName(key))
	if errors.Is(err, registry.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("runtimestore: %w", err)
	}
	plain, err := unprotect(sealed, s.entropy(key))
	if err != nil {
		return "", fmt.Errorf("runtimestore: %w", err)
	}
	return string(plain), nil
}

// Set stores value under key, sealed for this Windows user, replacing it whole.
func (s *Store) Set(key, value string) error {
	sealed, err := protect([]byte(value), s.entropy(key))
	if err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	k, err := createVolatile(s.path)
	if err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	if err := errors.Join(k.SetBinaryValue(valueName(key), sealed), k.Close()); err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	return nil
}

// Delete removes the value under key; a key with no value is not an error.
func (s *Store) Delete(key string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, s.path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	err = k.DeleteValue(valueName(key))
	if errors.Is(err, registry.ErrNotExist) {
		err = nil
	}
	if err := errors.Join(err, k.Close()); err != nil {
		return fmt.Errorf("runtimestore: %w", err)
	}
	return nil
}

// entropy binds a sealed value to its app and key, so a value copied under another key does not open.
func (s *Store) entropy(key string) []byte { return []byte(s.app + "\x00" + key) }

// createVolatile opens the key at path under HKEY_CURRENT_USER, creating it in memory only when missing.
func createVolatile(path string) (registry.Key, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var key windows.Handle
	status, _, _ := regCreateKeyEx.Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(name)), 0, 0,
		regOptionVolatile, uintptr(registry.QUERY_VALUE|registry.SET_VALUE), 0, uintptr(unsafe.Pointer(&key)), 0)
	if status != 0 {
		return 0, syscall.Errno(status)
	}
	return registry.Key(key), nil
}

func protect(plain, entropy []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(blob(plain), nil, blob(entropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return take(&out), nil
}

func unprotect(sealed, entropy []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(blob(sealed), nil, blob(entropy), 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return take(&out), nil
}

// blob points DPAPI at b; an empty b still gets a valid pointer.
func blob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{Data: new(byte)}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

// take copies DPAPI's output into Go memory and frees Windows' copy.
func take(out *windows.DataBlob) []byte {
	if out.Data == nil {
		return nil
	}
	data := bytes.Clone(unsafe.Slice(out.Data, out.Size))
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return data
}
