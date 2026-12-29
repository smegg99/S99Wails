// s99app/app_test.go

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// sample is examples/s99app, read in place.
func sample(t *testing.T) *app {
	t.Helper()
	a, err := loadApp(filepath.Join("..", "examples", "s99app", "app.cue"))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// sampleCopy is a copy of examples/s99app that a test may change.
func sampleCopy(t *testing.T) *app {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(sample(t).root)); err != nil {
		t.Fatal(err)
	}
	a, err := loadApp(filepath.Join(root, "app.cue"))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// rendered is the directory a script of the sample app gets, and its environment.
func rendered(t *testing.T, a *app) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	if err := a.writeFiles(dir); err != nil {
		t.Fatal(err)
	}
	env, err := a.environment(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, env
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestConfigDefaults(t *testing.T) {
	a := sampleCopy(t)
	path := filepath.Join(a.root, "app.cue")
	write(t, path, regexp.MustCompile(`(?m)^(product|build): .*\n`).ReplaceAllString(read(t, path), ""))
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Product != "Sample" || cfg.Main != "backend" || !slices.Equal(cfg.Build, []string{"just", "build"}) {
		t.Errorf("defaults: product %q, main %q, build %q", cfg.Product, cfg.Main, cfg.Build)
	}
}

func TestConfigRefusesBadValues(t *testing.T) {
	a := sampleCopy(t)
	path := filepath.Join(a.root, "app.cue")
	good := read(t, path)
	for name, change := range map[string][2]string{
		"a name with a space":            {`"sample-app"`, `"sample app"`},
		"a title that ends a shell word": {`title:       "Sample"`, `title:       "Sam'ple"`},
		"a path out of the repository":   {`icons:   "icons"`, `icons:   "../icons"`},
		"an insecure homepage":           {`"https://example.com/sample"`, `"http://example.com/sample"`},
		"no English menu name":           {`genericName: {en: "Sample program", `, `genericName: {`},
		"an unknown field":               {`license:     "MIT"`, "license:     \"MIT\"\nicon: \"x\""},
	} {
		t.Run(name, func(t *testing.T) {
			bad := strings.Replace(good, change[0], change[1], 1)
			if bad == good {
				t.Fatalf("app.cue lacks %q", change[0])
			}
			write(t, path, bad)
			if _, err := loadConfig(path); err == nil {
				t.Error("accepted")
			}
		})
	}
}

func TestFilesNeedTheAppsIcon(t *testing.T) {
	a := sampleCopy(t)
	if err := os.Remove(filepath.Join(a.root, "icons", "scalable", "apps", "sample-app.svg")); err != nil {
		t.Fatal(err)
	}
	err := a.writeFiles(t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "scalable/apps/sample-app.svg") {
		t.Errorf("err = %v, want it to name the missing icon", err)
	}
}

func TestVersionFile(t *testing.T) {
	a := sampleCopy(t)
	file := filepath.Join(a.root, a.Version)
	if err := a.checkStamp(); err != nil {
		t.Fatalf("the committed version file: %v", err)
	}
	if err := errors.Join(a.setVersion("2.3.4"), a.checkStamp()); err == nil {
		t.Error("the version file of 1.0.0 passes for 2.3.4")
	}
	if err := errors.Join(a.stampVersion(), a.checkStamp()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(a.root, "VERSION")); got != "2.3.4\n" {
		t.Errorf("VERSION = %q", got)
	}
	if got := read(t, file); !strings.Contains(got, "package version\n") || !strings.Contains(got, "\tversion = \"2.3.4\"\n") ||
		!strings.Contains(got, "\tappID = \"sample-app\"\n") || !strings.Contains(got, "\tdisplayName = \"Sample\"\n") {
		t.Errorf("version file:\n%s", got)
	}

	// A file watcher must not see a second write of the same version.
	old := time.Unix(1700000000, 0)
	if err := errors.Join(os.Chtimes(file, old, old), a.stampVersion()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("an unchanged version file was written again: %v", err)
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := a.checkStamp(); err == nil {
		t.Error("a missing version file passes")
	}
}

func TestBadVersionsChangeNothing(t *testing.T) {
	a := sampleCopy(t)
	for _, bad := range []string{"1.2", "1.2.3.4", "01.2.3", "1.2.x", "1.70000.0", "v1.2.3", ""} {
		if err := a.setVersion(bad); err == nil {
			t.Errorf("%q is accepted", bad)
		}
	}
	if got := read(t, filepath.Join(a.root, "VERSION")); got != "1.0.0\n" {
		t.Errorf("VERSION = %q", got)
	}
}

// generating is a copy of the sample app in Git, whose generate runs script.
func generating(t *testing.T, script string) *app {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a := sampleCopy(t)
	a.Generate = []string{"sh", "generate.sh"}
	for path, content := range map[string]string{
		"go.mod":                    "module example.invalid/app\n",
		".gitignore":                "/frontend/bindings/\n",
		"generate.sh":               "set -e\n" + script,
		"backend/client.gen.go":     "current",
		"backend/icons/doc.go":      "package icons\n",
		"backend/icons/dark.svg":    "icon",
		"frontend/bindings/old.txt": "left from an older build",
	} {
		write(t, filepath.Join(a.root, path), content)
	}
	if out, err := exec.Command("git", "init", "-q", a.root).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return a
}

// generates writes what is in the tree, and fails when a run starts with files it should not find.
const generates = `
[ -e backend/icons/doc.go ] && [ ! -e backend/icons/dark.svg.old ] && [ ! -e frontend/bindings/old.txt ]
printf current >backend/client.gen.go
printf icon >backend/icons/dark.svg
mkdir -p frontend/bindings
printf api >frontend/bindings/api.ts
printf mark >frontend/bindings/mark.txt
`

func TestCurrentOutputPassesAndTheTreeStaysAsItIs(t *testing.T) {
	a := generating(t, generates)
	if err := a.checkGenerated(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(a.root, "frontend", "bindings", "old.txt")) || exists(filepath.Join(a.root, "frontend", "bindings", "api.ts")) {
		t.Error("the check generated into the repository")
	}
}

func TestGeneratedDriftIsNamed(t *testing.T) {
	for name, test := range map[string]struct{ script, stale, want string }{
		"changed": {generates + "printf new >backend/client.gen.go\n", "", "output is stale; run sh generate.sh: \nbackend/client.gen.go"},
		"extra":   {generates + "printf new >backend/icons/light.svg\n", "", "output is stale; run sh generate.sh: \nbackend/icons/light.svg"},
		"stale":   {generates, "backend/icons/old.svg", "output is stale; run sh generate.sh: \nbackend/icons/old.svg"},
		"unrepeatable": {generates + "[ ! -e ran ] || printf again >frontend/bindings/mark.txt\ntouch ran\n", "",
			"a second generation from the same sources wrote other bytes: \nfrontend/bindings/mark.txt"},
		"failing": {"exit 3\n", "", "exit status 3"},
	} {
		t.Run(name, func(t *testing.T) {
			a := generating(t, test.script)
			if test.stale != "" {
				write(t, filepath.Join(a.root, test.stale), "old")
			}
			err := a.checkGenerated(t.Context())
			if err == nil || !strings.HasSuffix(err.Error(), test.want) {
				t.Errorf("err = %v, want it to end with %q", err, test.want)
			}
		})
	}
}

func TestAListedFileMustExist(t *testing.T) {
	a := generating(t, generates)
	if err := os.Remove(filepath.Join(a.root, "backend", "client.gen.go")); err != nil {
		t.Fatal(err)
	}
	err := a.checkGenerated(t.Context())
	if err == nil || !strings.Contains(err.Error(), "backend/client.gen.go is in generated.files") {
		t.Errorf("err = %v, want it to name the missing file", err)
	}
}

// TestNodeFitsTheFrontend uses fakes for Node: the one on PATH misses the frontend's range, and fnm has a newer one.
func TestNodeFitsTheFrontend(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fakes are shell scripts")
	}
	a := sampleCopy(t)
	write(t, filepath.Join(a.root, "frontend", "package.json"), `{"packageManager": "pnpm@11.2.0+sha512.abc"}`)
	bin, fnm := t.TempDir(), t.TempDir()
	fake := func(path, script string) {
		write(t, path, "#!/bin/sh\n"+script)
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake(filepath.Join(bin, "npm"), "exit 1\n")
	newest := filepath.Join(fnm, "node-versions", "v26.10.0", "installation", "bin")
	fake(filepath.Join(bin, "node"), "echo Node 20 does not fit\n")
	fake(filepath.Join(fnm, "node-versions", "v26.9.0", "installation", "bin", "node"), "exit 0\n")
	fake(filepath.Join(newest, "node"), "exit 0\n")
	fake(filepath.Join(newest, "corepack"), "exit 0\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("FNM_DIR", fnm)

	cmd, err := a.nodeCommand(t.Context(), []string{"pnpm", "install"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"corepack", "pnpm@11.2.0+sha512.abc", "install"}; !slices.Equal(cmd.Args, want) {
		t.Errorf("args = %q, want %q", cmd.Args, want)
	}
	if want := filepath.Join(newest, "corepack"); cmd.Path != want {
		t.Errorf("corepack is %s, want %s", cmd.Path, want)
	}

	// A Node that fits stays, and so does the shell's PATH.
	fake(filepath.Join(bin, "node"), "exit 0\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	cmd, err = a.nodeCommand(t.Context(), []string{"node", "--version"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(bin, "node"); cmd.Path != want {
		t.Errorf("node is %s, want %s", cmd.Path, want)
	}
}

// TestScripts runs the Python tests in tests/ on the files and the environment that s99app gives its scripts.
func TestScripts(t *testing.T) {
	a := sample(t)
	_, env := rendered(t, a)
	tests, err := filepath.Abs("tests")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "-B", "-m", "unittest", "discover", "-s", tests, "-p", "test_*.py")
	cmd.Dir, cmd.Env = a.root, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, bytes.TrimSpace(out))
	}
}
