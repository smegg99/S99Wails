//go:build windows

// platform/runtimestore/runtimestore_windows_test.go

package runtimestore

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const token = "ory_st_0123456789abcdef"

// testStore is a store for an app of its own, whose key is deleted when the test ends.
func testStore(t *testing.T) *Store {
	t.Helper()
	var tag [6]byte
	if _, err := rand.Read(tag[:]); err != nil {
		t.Fatal(err)
	}
	store, err := Open("s99wails-test-" + hex.EncodeToString(tag[:]))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, store.path) })
	return store
}

func TestAValueSurvivesAReopen(t *testing.T) {
	store := testStore(t)
	if err := store.Set("session:http://one:8833", token); err != nil {
		t.Fatalf("set: %v", err)
	}
	again, err := Open(store.app)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if got, err := again.Get("session:http://one:8833"); err != nil || got != token {
		t.Errorf("get = %q, %v; want the token", got, err)
	}
}

func TestAMissingKeyIsNotFound(t *testing.T) {
	store := testStore(t)
	if _, err := store.Get("session:http://none:8833"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get = %v, want ErrNotFound", err)
	}
	if err := store.Delete("session:http://none:8833"); err != nil {
		t.Errorf("delete of a missing key = %v", err)
	}
}

func TestDeleteRemovesOnlyItsValue(t *testing.T) {
	store := testStore(t)
	for _, key := range []string{"session:http://one:8833", "session:http://two:8833"} {
		if err := store.Set(key, token+key); err != nil {
			t.Fatalf("set %s: %v", key, err)
		}
	}
	if err := store.Delete("session:http://one:8833"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get("session:http://one:8833"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after delete = %v, want ErrNotFound", err)
	}
	if got, err := store.Get("session:http://two:8833"); err != nil || got != token+"session:http://two:8833" {
		t.Errorf("the other value = %q, %v", got, err)
	}
}

// The registry holds the value sealed, and a sealed value copied under another key does not open.
func TestAValueIsSealedToItsKey(t *testing.T) {
	store := testStore(t)
	if err := store.Set("session:http://one:8833", token); err != nil {
		t.Fatalf("set: %v", err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, store.path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = key.Close() }()
	sealed, _, err := key.GetBinaryValue(valueName("session:http://one:8833"))
	if err != nil {
		t.Fatalf("raw value: %v", err)
	}
	if bytes.Contains(sealed, []byte(token)) {
		t.Error("the registry holds the value in the clear")
	}
	if err := key.SetBinaryValue(valueName("session:http://two:8833"), sealed); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get("session:http://two:8833"); err == nil {
		t.Errorf("a copied value opened as %q", got)
	}
}

// The key lives in memory only: Windows refuses a lasting key under it, as it drops it at logoff.
func TestTheKeyGoesAtLogoff(t *testing.T) {
	store := testStore(t)
	lasting, _, err := registry.CreateKey(registry.CURRENT_USER, store.path+`\lasting`, registry.ALL_ACCESS)
	if err == nil {
		_ = lasting.Close()
		t.Fatal("a lasting key was made under the store, so the store outlives the logon")
	}
	if !errors.Is(err, windows.ERROR_CHILD_MUST_BE_VOLATILE) {
		t.Errorf("err = %v, want ERROR_CHILD_MUST_BE_VOLATILE", err)
	}
}

func TestAnAppNameThatIsNotAPlainNameIsRefused(t *testing.T) {
	for _, name := range []string{"", `..\escape`, `a\b`, "Upper"} {
		if _, err := Open(name); err == nil {
			t.Errorf("%q was accepted", name)
		}
	}
}
