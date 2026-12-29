// s99app/config.go

package main

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"cuelang.org/go/cue"
	"cuelang.org/go/cue/cuecontext"
)

//go:generate cue exp gengotypes ./...

// schemaCUE generates cue_types_main_gen.go via `go generate ./...`.
//
//go:embed schema.cue
var schemaCUE []byte

// app is an application's repository: its root, app.cue and VERSION.
type app struct {
	*Config
	root    string
	version string
}

// loadApp reads the app.cue at path and the VERSION beside it.
func loadApp(path string) (*app, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cfg, err := loadConfig(path)
	if err != nil {
		return nil, err
	}
	root := filepath.Dir(path)
	raw, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return nil, err
	}
	version := strings.TrimSpace(string(raw))
	if err := checkVersion(version); err != nil {
		return nil, fmt.Errorf("VERSION: %w", err)
	}
	return &app{Config: cfg, root: root, version: version}, nil
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ctx := cuecontext.New()
	schema := ctx.CompileBytes(schemaCUE)
	if err := schema.Err(); err != nil {
		return nil, fmt.Errorf("compile schema: %w", err)
	}
	user := ctx.CompileBytes(data, cue.Filename(path))
	if err := user.Err(); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	merged := schema.LookupPath(cue.ParsePath("#Config")).Unify(user)
	if err := merged.Validate(cue.Concrete(true)); err != nil {
		return nil, fmt.Errorf("validate %s: %w", path, err)
	}
	var cfg Config
	if err := merged.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	return &cfg, nil
}

var versionPattern = regexp.MustCompile(`^(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})$`)

// checkVersion accepts MAJOR.MINOR.PATCH with parts that fit the 16 bits a Windows version resource gives them.
func checkVersion(version string) error {
	var major, minor, patch uint16
	if versionPattern.MatchString(version) {
		if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err == nil {
			return nil
		}
	}
	return fmt.Errorf("%q is not MAJOR.MINOR.PATCH with parts from 0 to 65535", version)
}
