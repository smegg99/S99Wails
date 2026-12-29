//go:build linux

// s99app/packages_test.go

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

var packaged = []string{
	"LICENSE", "THIRD_PARTY_NOTICES", "VERSION", "sample-app", "sample-app.desktop", "install.sh", "uninstall.sh",
	"icons/", "icons/256x256/", "icons/256x256/apps/", "icons/256x256/apps/sample-app.png",
	"icons/48x48/", "icons/48x48/apps/", "icons/48x48/apps/sample-app.png",
	"icons/scalable/", "icons/scalable/apps/", "icons/scalable/apps/sample-app.svg"}

type home struct {
	root, config, data, state string
}

func newHome(t *testing.T) home {
	t.Helper()
	root := t.TempDir()
	return home{root: root, config: filepath.Join(root, "xdg-config"), data: filepath.Join(root, "xdg-data"), state: filepath.Join(root, "xdg-state")}
}

func (h home) env() []string {
	return []string{
		"HOME=" + h.root,
		"XDG_CONFIG_HOME=" + h.config,
		"XDG_DATA_HOME=" + h.data,
		"XDG_CACHE_HOME=" + filepath.Join(h.root, "xdg-cache"),
		"XDG_STATE_HOME=" + h.state,
		"PATH=/usr/bin:/bin",
	}
}

func (h home) lib() string     { return filepath.Join(h.root, ".local", "lib", "sample-app") }
func (h home) program() string { return filepath.Join(h.lib(), "sample-app") }
func (h home) link() string    { return filepath.Join(h.root, ".local", "bin", "sample-app") }
func (h home) entry() string {
	return filepath.Join(h.data, "applications", "sample-app.desktop")
}

func (h home) icons() []string {
	theme := filepath.Join(h.data, "icons", "hicolor")
	return []string{
		filepath.Join(theme, "scalable", "apps", "sample-app.svg"),
		filepath.Join(theme, "256x256", "apps", "sample-app.png"),
		filepath.Join(theme, "48x48", "apps", "sample-app.png"),
	}
}

func (h home) owned() []string {
	return append([]string{
		h.program(), filepath.Join(h.lib(), "uninstall.sh"), filepath.Join(h.lib(), "VERSION"),
		filepath.Join(h.lib(), "LICENSE"), filepath.Join(h.lib(), "THIRD_PARTY_NOTICES"), h.link(), h.entry(),
	}, h.icons()...)
}

// install.sh refuses a program with missing libraries, so the stand-in is a real one that this machine can run.
func standIn(t *testing.T) string {
	t.Helper()
	for _, candidate := range []string{"/usr/bin/true", "/bin/true"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	t.Skip("no /usr/bin/true to stand in for the program")
	return ""
}

func run(t *testing.T, env []string, name string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

func mustRun(t *testing.T, env []string, name string, args ...string) string {
	t.Helper()
	out, err := run(t, env, name, args...)
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return out
}

func build(t *testing.T, program string) string {
	t.Helper()
	for _, tool := range []string{"tar", "zstd", "sha256sum", "ldd"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s", tool)
		}
	}
	a := sample(t)
	files, env := rendered(t, a)
	dist := t.TempDir()
	cmd := exec.Command("bash", filepath.Join(files, "scripts", "package.sh"), program, dist)
	cmd.Dir, cmd.Env = a.root, env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh: %v\n%s", err, out)
	}

	name := "sample-app-" + a.version + "-linux-" + runtime.GOARCH
	archive := filepath.Join(dist, name+".tar.zst")
	sum := mustRun(t, os.Environ(), "sh", "-c", `cd "$1" && sha256sum -c -- "$2"`, "sh", dist, name+".tar.zst.sha256")
	if !strings.Contains(sum, name+".tar.zst: OK") {
		t.Fatalf("sha256sum -c: %s", sum)
	}

	listing := strings.Fields(mustRun(t, os.Environ(), "tar", "--zstd", "-tf", archive))
	want := []string{name + "/"}
	for _, file := range packaged {
		want = append(want, name+"/"+file)
	}
	slices.Sort(listing)
	slices.Sort(want)
	if !slices.Equal(listing, want) {
		t.Fatalf("archive holds %v, want %v", listing, want)
	}

	unpacked := t.TempDir()
	mustRun(t, os.Environ(), "tar", "--zstd", "-xf", archive, "-C", unpacked)
	return filepath.Join(unpacked, name)
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.ReadFile(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

func TestInstallUpgradeAndUninstall(t *testing.T) {
	pkg := build(t, standIn(t))
	h := newHome(t)

	mustRun(t, h.env(), filepath.Join(pkg, "install.sh"))
	checkInstalled(t, h)

	settings := filepath.Join(h.config, "sample-app", "config.json")
	project := filepath.Join(h.data, "sample-app", "projects", "edits")
	logs := filepath.Join(h.state, "sample-app", "logs", "0123456789abcdef", "sample-app.log")
	other := filepath.Join(h.data, "applications", "other.desktop")
	write(t, settings, "{}")
	write(t, project, "queued edits")
	write(t, logs, "started")
	write(t, other, "[Desktop Entry]")

	mustRun(t, h.env(), filepath.Join(pkg, "install.sh"))
	if !sameFile(t, h.program(), standIn(t)) {
		t.Errorf("the reinstalled program is not the packaged one")
	}

	out := mustRun(t, h.env(), filepath.Join(h.lib(), "uninstall.sh"))
	for _, path := range h.owned() {
		if exists(path) {
			t.Errorf("uninstall left %s", path)
		}
	}
	if exists(h.lib()) {
		t.Errorf("uninstall left %s", h.lib())
	}
	for _, path := range []string{settings, project, logs, other} {
		if !exists(path) {
			t.Errorf("uninstall removed %s", path)
		}
	}
	for _, dir := range []string{h.config, h.data, h.state} {
		if line := "OK: kept " + filepath.Join(dir, "sample-app") + "\n"; !strings.Contains(out, line) {
			t.Errorf("uninstall does not report %q:\n%s", line, out)
		}
	}

	// A second uninstall finds nothing to remove and is not an error.
	mustRun(t, h.env(), filepath.Join(pkg, "uninstall.sh"))
}

func checkInstalled(t *testing.T, h home) {
	t.Helper()
	for _, path := range h.owned() {
		if !exists(path) {
			t.Errorf("install left no %s", path)
		}
	}
	if got := mode(t, h.program()); got != 0o755 {
		t.Errorf("program mode %v, want 0755", got)
	}
	if got := mode(t, h.entry()); got != 0o644 {
		t.Errorf("menu entry mode %v, want 0644", got)
	}
	if !sameFile(t, h.program(), standIn(t)) {
		t.Errorf("the installed program is not the packaged one")
	}
	if target, err := os.Readlink(h.link()); err != nil || target != h.program() {
		t.Errorf("link = %q, %v; want %q", target, err, h.program())
	}
	entry, err := os.ReadFile(h.entry())
	if err != nil {
		t.Fatal(err)
	}
	// ~/.local/bin is often not on the PATH of the desktop session, so the menu entry needs the full path.
	for _, line := range []string{`Exec="` + h.program() + `"`, "TryExec=" + h.program(), "Icon=sample-app", "StartupWMClass=sample-app"} {
		if !strings.Contains(string(entry), line+"\n") {
			t.Errorf("menu entry lacks %q:\n%s", line, entry)
		}
	}
	if validate, err := exec.LookPath("desktop-file-validate"); err == nil {
		mustRun(t, os.Environ(), validate, h.entry())
	}
}

func TestInstallRefusesAForeignCommand(t *testing.T) {
	pkg := build(t, standIn(t))
	h := newHome(t)
	write(t, h.link(), "#!/bin/sh\n")

	out, err := run(t, h.env(), filepath.Join(pkg, "install.sh"))
	if err == nil {
		t.Fatalf("install over a foreign %s succeeded:\n%s", h.link(), out)
	}
	if !strings.Contains(out, h.link()) {
		t.Errorf("refusal does not name %s:\n%s", h.link(), out)
	}
	for _, path := range append(h.icons(), h.lib(), h.entry()) {
		if exists(path) {
			t.Errorf("refused install wrote %s", path)
		}
	}
}

func TestInstallRefusesAProgramThatCannotRun(t *testing.T) {
	script := filepath.Join(t.TempDir(), "sample-app")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := build(t, script)
	h := newHome(t)

	out, err := run(t, h.env(), filepath.Join(pkg, "install.sh"))
	if err == nil {
		t.Fatalf("install of a program that is not a Linux executable succeeded:\n%s", out)
	}
	if !strings.Contains(out, "ERR:") {
		t.Errorf("refusal has no ERR line:\n%s", out)
	}
	for _, path := range append(h.icons(), h.lib(), h.link(), h.entry()) {
		if exists(path) {
			t.Errorf("refused install wrote %s", path)
		}
	}
}

func TestUninstallKeepsAForeignLink(t *testing.T) {
	pkg := build(t, standIn(t))
	h := newHome(t)
	if err := os.MkdirAll(filepath.Dir(h.link()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/usr/bin/true", h.link()); err != nil {
		t.Fatal(err)
	}

	mustRun(t, h.env(), filepath.Join(pkg, "uninstall.sh"))
	if target, err := os.Readlink(h.link()); err != nil || target != "/usr/bin/true" {
		t.Errorf("link = %q, %v; want it kept", target, err)
	}
}

func TestUninstallNamesDefaultKeptFolders(t *testing.T) {
	root := t.TempDir()
	kept := []string{
		filepath.Join(root, ".config", "sample-app"),
		filepath.Join(root, ".local", "share", "sample-app"),
		filepath.Join(root, ".local", "state", "sample-app"),
	}
	for _, dir := range kept {
		write(t, filepath.Join(dir, "file"), "kept")
	}

	files, _ := rendered(t, sample(t))
	out := mustRun(t, []string{"HOME=" + root, "XDG_STATE_HOME=relative", "PATH=/usr/bin:/bin"}, filepath.Join(files, "linux", "uninstall.sh"))
	for _, dir := range kept {
		if line := "OK: kept " + dir + "\n"; !strings.Contains(out, line) {
			t.Errorf("uninstall does not report %q:\n%s", line, out)
		}
	}
}

// The system packages start the program from PATH. install.sh writes the full path into its own copy.
func TestMenuEntryIsValid(t *testing.T) {
	validate, err := exec.LookPath("desktop-file-validate")
	if err != nil {
		t.Skip("no desktop-file-validate")
	}
	files, _ := rendered(t, sample(t))
	entry := filepath.Join(files, "linux", "menu.desktop")
	mustRun(t, os.Environ(), validate, entry)
	lines := strings.Split(read(t, entry), "\n")
	for _, line := range []string{
		"Name=Sample", "GenericName=Sample program", "GenericName[pl]=Przykładowy program", "Keywords=demo;template;",
		"Keywords[pl]=szablon;", "TryExec=sample-app", "Exec=sample-app", "Icon=sample-app",
		"StartupWMClass=sample-app",
	} {
		if !slices.Contains(lines, line) {
			t.Errorf("menu entry lacks %q", line)
		}
	}
}

// Must build the package the way release.sh does.
func systemPackage(t *testing.T, format, arch, program, out string) string {
	t.Helper()
	a := sample(t)
	files, env := rendered(t, a)
	cmd := exec.Command("go", "tool", "wails3", "tool", "package", "-name", "sample-app", "-format", format,
		"-config", filepath.Join(files, "linux", "nfpm.yaml"), "-out", out)
	cmd.Dir = a.root
	cmd.Env = append(env, "BINARY="+program, "PACKAGE_ARCH="+arch, "SOURCE_DATE_EPOCH=1700000000")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s package for %s: %v\n%s", format, arch, err, output)
	}
	extension := map[string]string{"deb": "deb", "rpm": "rpm", "archlinux": "pkg.tar.zst"}[format]
	return filepath.Join(out, "sample-app."+extension)
}

func shell(t *testing.T, script string, args ...string) string {
	t.Helper()
	return mustRun(t, os.Environ(), "sh", append([]string{"-c", script, "sh"}, args...)...)
}

func TestSystemPackages(t *testing.T) {
	for _, tool := range []string{"bsdtar", "zstd", "python3", "desktop-file-validate"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s", tool)
		}
	}
	program := filepath.Join(t.TempDir(), "sample-app")
	write(t, program, "#!/bin/sh\necho stand-in program\n")

	for _, arch := range []string{"amd64", "arm64"} {
		t.Run(arch, func(t *testing.T) {
			packages := reproducibleSystemPackages(t, arch, program)
			if out, err := checkSame(t, program, arch, packages...); err != nil {
				t.Fatalf("release_check same: %v\n%s", err, out)
			}
			checkDebControl(t, packages[0])
			checkArchInfo(t, packages[2])
			if _, err := exec.LookPath("rpm"); err == nil {
				checkRPMHeader(t, packages[1])
			}
		})
	}
}

func checkSame(t *testing.T, program, arch string, packages ...string) (string, error) {
	t.Helper()
	a := sample(t)
	files, env := rendered(t, a)
	args := []string{"-B", filepath.Join(files, "scripts", "release_check.py"), "same", program, arch, a.version}
	cmd := exec.Command("python3", append(args, packages...)...)
	cmd.Dir, cmd.Env = a.root, env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func reproducibleSystemPackages(t *testing.T, arch, program string) []string {
	t.Helper()
	formats := []string{"deb", "rpm", "archlinux"}
	first, second := t.TempDir(), t.TempDir()
	var packages []string
	for _, format := range formats {
		packages = append(packages, systemPackage(t, format, arch, program, first))
	}
	// The second build starts a second later, so a time stamp that leaks into a package shows.
	time.Sleep(time.Second)
	for i, format := range formats {
		if again := systemPackage(t, format, arch, program, second); !sameFile(t, packages[i], again) {
			t.Errorf("two %s builds for %s differ", format, arch)
		}
	}
	return packages
}

func checkDebControl(t *testing.T, deb string) {
	t.Helper()
	control := shell(t, `bsdtar -xOf "$1" control.tar.gz | bsdtar -xOf - ./control`, deb)
	for _, line := range []string{"Depends: libgtk-3-0, libwebkit2gtk-4.1-0", "Recommends: xdg-utils", "Section: utils"} {
		if !strings.Contains(control, line+"\n") {
			t.Errorf("deb control lacks %q:\n%s", line, control)
		}
	}
	members := shell(t, `bsdtar -xOf "$1" control.tar.gz | bsdtar -tf -`, deb)
	for _, name := range []string{"./postinst", "./postrm"} {
		if !strings.Contains(members, name+"\n") {
			t.Errorf("deb control lacks %s:\n%s", name, members)
		}
	}
}

func checkArchInfo(t *testing.T, pkg string) {
	t.Helper()
	info := shell(t, `bsdtar -xOf "$1" .PKGINFO`, pkg)
	for _, line := range []string{"depend = gtk3", "depend = webkit2gtk-4.1", "license = MIT", "packager = Example"} {
		if !strings.Contains(info, line+"\n") {
			t.Errorf(".PKGINFO lacks %q:\n%s", line, info)
		}
	}
}

func checkRPMHeader(t *testing.T, rpm string) {
	t.Helper()
	// Its own database, so the query never locks the host's.
	db := t.TempDir()
	requires := mustRun(t, os.Environ(), "rpm", "--dbpath", db, "-qp", "--requires", rpm)
	for _, name := range []string{"libgtk-3.so.0()(64bit)", "libwebkit2gtk-4.1.so.0()(64bit)"} {
		if !strings.Contains(requires, name+"\n") {
			t.Errorf("rpm requires lack %q:\n%s", name, requires)
		}
	}
	host := mustRun(t, os.Environ(), "rpm", "--dbpath", db, "-qp", "--queryformat", "%{BUILDHOST} %{LICENSE}", rpm)
	if host != "sample-app-release MIT" {
		t.Errorf("rpm build host and license = %q", host)
	}
}

func TestSystemPackageOfAnotherProgramFails(t *testing.T) {
	if _, err := exec.LookPath("bsdtar"); err != nil {
		t.Skip("no bsdtar")
	}
	dir := t.TempDir()
	program := filepath.Join(dir, "sample-app")
	other := filepath.Join(dir, "other")
	write(t, program, "release program\n")
	write(t, other, "another program\n")
	deb := systemPackage(t, "deb", "amd64", other, t.TempDir())
	out, err := checkSame(t, program, "amd64", deb)
	if err == nil || !strings.Contains(out, "holds a program") {
		t.Fatalf("release_check same accepted another program: %v\n%s", err, out)
	}
}
