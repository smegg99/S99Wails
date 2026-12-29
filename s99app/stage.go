// s99app/stage.go

package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/template"
	"time"
)

// files holds the scripts and container recipes, and under app/ the templates of the files an app ships.
//
//go:embed files
var files embed.FS

// shipped is what the templates under files/app read.
type shipped struct {
	*Config
	Version string
	// Dir is the directory the files are written to, and Icons the icon paths below its icons/ directory.
	Dir   string
	Icons []string
	Entry []string
}

// writeFiles writes every script and this app's packaging files into dir.
func (a *app) writeFiles(dir string) error {
	icons, err := a.copyIcons(filepath.Join(dir, "icons"))
	if err != nil {
		return err
	}
	data := shipped{Config: a.Config, Version: a.version, Dir: dir, Icons: icons, Entry: a.Menu.localized()}
	return fs.WalkDir(files, "files", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := files.ReadFile(name)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(name, "files/")
		if rendered, ok := strings.CutPrefix(rel, "app/"); ok {
			rel = rendered
			if content, err = render(name, content, data); err != nil {
				return err
			}
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if path.Ext(rel) == ".sh" {
			mode = 0o755
		}
		return os.WriteFile(target, content, mode)
	})
}

func render(name string, content []byte, data shipped) ([]byte, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Funcs(template.FuncMap{"join": strings.Join}).Parse(string(content))
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	if err := tmpl.Execute(&out, data); err != nil {
		return nil, err
	}
	return []byte(out.String()), nil
}

// copyIcons copies the hicolor directory traygen wrote and returns the icons' paths in it.
func (a *app) copyIcons(to string) ([]string, error) {
	from := filepath.Join(a.root, a.Config.Icons)
	paths, err := fs.Glob(os.DirFS(from), "*/apps/*")
	if err != nil {
		return nil, err
	}
	for _, want := range []string{"scalable/apps/" + a.Name + ".svg", "256x256/apps/" + a.Name + ".png"} {
		if !slices.Contains(paths, want) {
			return nil, fmt.Errorf("%s has no %s; set appIcon.name in trayicons.cue to %q and run traygen", a.Config.Icons, want, a.Name)
		}
	}
	for _, icon := range paths {
		if err := copyFile(filepath.Join(from, icon), filepath.Join(to, icon)); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

// localized renders GenericName and Keywords for every language, English first and without a language tag.
func (m Menu) localized() []string {
	var lines []string
	add := func(key, language, value string) {
		if language != "en" {
			key += "[" + language + "]"
		}
		lines = append(lines, key+"="+value)
	}
	englishFirst := func(a, b string) int {
		if a == "en" || b == "en" {
			return map[bool]int{true: -1, false: 1}[a == "en"]
		}
		return strings.Compare(a, b)
	}
	for _, language := range slices.SortedFunc(maps.Keys(m.GenericName), englishFirst) {
		add("GenericName", language, m.GenericName[language])
	}
	for _, language := range slices.SortedFunc(maps.Keys(m.Keywords), englishFirst) {
		add("Keywords", language, strings.Join(m.Keywords[language], ";")+";")
	}
	return lines
}

// script runs one of the embedded scripts in the app's root, with the app's values in its environment.
func (a *app) script(ctx context.Context, args ...string) error {
	dir, err := os.MkdirTemp("", "s99app-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := a.writeFiles(dir); err != nil {
		return err
	}
	env, err := a.environment(dir)
	if err != nil {
		return err
	}
	args = slices.Clone(args)
	args[0] = filepath.Join(dir, args[0])
	if strings.HasSuffix(args[0], ".py") {
		args = append([]string{"python3", "-B"}, args...)
	}
	return command(ctx, a.root, env, args...).Run()
}

func (a *app) environment(dir string) ([]string, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	env := append(os.Environ(),
		"S99APP="+self,
		"S99APP_DIR="+dir,
		"APP="+a.Name,
		"APP_TITLE="+a.Title,
		"APP_PRODUCT="+a.Product,
		"APP_PUBLISHER="+a.Publisher,
		"APP_COPYRIGHT="+a.Copyright,
		"APP_HOMEPAGE="+a.Homepage,
		"APP_LICENSE="+a.License,
		"APP_VERSION="+a.version,
		"APP_MAIN=./"+a.Main,
		"APP_FRONTEND="+a.Frontend,
		"APP_WINDOW="+a.Window,
		"APP_BUILD="+strings.Join(a.Build, " "),
		"APP_OWN_MODULES="+strings.Join(a.OwnModules, " "),
		"APP_LANGUAGES="+strings.Join(slices.Sorted(maps.Keys(a.Menu.GenericName)), " "),
	)
	if test := a.WindowTest; test != nil {
		env = append(env, "APP_STUB=./"+test.Stub, "APP_STUB_REQUEST="+test.Request, "APP_WRITES="+strings.Join(test.Writes, " "))
	}
	return env, nil
}

// command runs args in dir on this process's own streams. Cancelling ctx asks the program to stop before it is killed.
func command(ctx context.Context, dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Cancel = func() error {
		if cmd.Process.Signal(syscall.SIGTERM) == nil {
			return nil
		}
		// Windows knows no such signal.
		return cmd.Process.Kill()
	}
	cmd.WaitDelay = 10 * time.Second
	return cmd
}
