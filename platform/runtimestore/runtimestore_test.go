// platform/runtimestore/runtimestore_test.go

package runtimestore

import (
	"regexp"
	"testing"
)

// Any key, also one with path or registry separators, names its value with one plain name of its own.
func TestEveryKeyNamesAPlainValue(t *testing.T) {
	plain := regexp.MustCompile(`^[0-9a-f]{64}$`)
	seen := map[string]string{}
	for _, key := range []string{"", "session:http://127.0.0.1:8833", `..\..\escape`, "../escape", "a/b"} {
		name := valueName(key)
		if !plain.MatchString(name) {
			t.Errorf("%q is named %q, want 64 hex digits", key, name)
		}
		if other, ok := seen[name]; ok {
			t.Errorf("%q and %q share the name %q", key, other, name)
		}
		seen[name] = key
	}
}
