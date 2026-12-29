// s99app/generated.go

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// checkGenerated runs the app's generate twice in a copy of the tree: the first run must give the tracked files, the
// second the same bytes again.
func (a *app) checkGenerated(ctx context.Context) error {
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	cache = filepath.Join(cache, "s99app")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return err
	}
	parent, err := os.MkdirTemp(cache, "generated-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(parent) }()
	work := filepath.Join(parent, filepath.Base(a.root))
	if err := a.copyTree(ctx, work); err != nil {
		return err
	}
	if err := linkSiblings(a.root, parent); err != nil {
		return err
	}

	tracked, err := a.generatedFiles(work, false)
	if err != nil {
		return err
	}
	for _, path := range a.Generated.Files {
		if _, ok := tracked[path]; !ok {
			return fmt.Errorf("%s is in generated.files of app.cue but not in the repository", path)
		}
	}
	for path := range tracked {
		if err := os.Remove(filepath.Join(work, path)); err != nil {
			return err
		}
	}
	if err := a.regenerate(ctx, work, false, tracked); err != nil {
		return fmt.Errorf("generated output is stale; run %s: %w", strings.Join(a.Generate, " "), err)
	}
	first, err := a.generatedFiles(work, true)
	if err != nil {
		return err
	}
	if err := a.regenerate(ctx, work, true, first); err != nil {
		return fmt.Errorf("a second generation from the same sources wrote other bytes: %w", err)
	}
	return nil
}

// regenerate runs generate in work and fails when it leaves other generated files than want.
func (a *app) regenerate(ctx context.Context, work string, ignored bool, want map[string][]byte) error {
	if err := command(ctx, work, os.Environ(), a.Generate...).Run(); err != nil {
		return err
	}
	got, err := a.generatedFiles(work, ignored)
	if err != nil {
		return err
	}
	if drift := differences(want, got); len(drift) > 0 {
		return errors.New("\n" + strings.Join(drift, "\n"))
	}
	return nil
}

func differences(before, after map[string][]byte) []string {
	paths := map[string]bool{}
	for path, data := range before {
		if other, ok := after[path]; !ok || !bytes.Equal(data, other) {
			paths[path] = true
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			paths[path] = true
		}
	}
	return slices.Sorted(maps.Keys(paths))
}

// copyTree copies what Git would commit, so ignored output is missing from the copy.
func (a *app) copyTree(ctx context.Context, work string) error {
	list := exec.CommandContext(ctx, "git", "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	list.Dir, list.Stderr = a.root, os.Stderr
	out, err := list.Output()
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}
	for path := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if err := copyFile(filepath.Join(a.root, path), filepath.Join(work, path)); err != nil {
			return err
		}
	}
	return nil
}

// copyFile copies a file with its mode, or a link as a link. A tracked file deleted from the tree is left out.
func copyFile(from, to string) error {
	info, err := os.Lstat(from)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, info.Mode().Perm())
}

var sibling = regexp.MustCompile(`=> \.\./([^/\s]+)`)

// linkSiblings puts the repositories go.mod replaces modules with beside the copy.
func linkSiblings(root, parent string) error {
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return err
	}
	linked := map[string]bool{}
	for _, match := range sibling.FindAllSubmatch(mod, -1) {
		name := string(match[1])
		if linked[name] {
			continue
		}
		linked[name] = true
		if err := os.Symlink(filepath.Join(filepath.Dir(root), name), filepath.Join(parent, name)); err != nil {
			return err
		}
	}
	return nil
}

// generatedFiles reads the generated files under root by path, with ignored also those outside Git.
func (a *app) generatedFiles(root string, ignored bool) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, path := range a.Generated.Files {
		data, err := os.ReadFile(filepath.Join(root, path))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		files[path] = data
	}
	trees := a.Generated.Trees
	if ignored {
		trees = slices.Concat(trees, a.Generated.Ignored)
	}
	for _, tree := range trees {
		if err := readTree(root, tree, files); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func readTree(root, tree string, files map[string][]byte) error {
	return filepath.WalkDir(filepath.Join(root, tree), func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if handwritten(path, data) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = data
		return nil
	})
}

// handwritten reports a source file without the line generators put into theirs.
func handwritten(path string, data []byte) bool {
	switch filepath.Ext(path) {
	case ".go", ".ts":
		return !bytes.Contains(data, []byte("DO NOT EDIT"))
	}
	return false
}
