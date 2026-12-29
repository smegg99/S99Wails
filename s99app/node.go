// s99app/node.go

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// engines prints each engines.node range of the frontend and its direct dependencies that the running Node misses.
const engines = `
const fs = require('fs'), path = require('path');
const {createRequire} = require('module');
const semver = createRequire(fs.realpathSync(process.argv[2]))('semver');
const frontend = process.argv[1];
const manifest = JSON.parse(fs.readFileSync(path.join(frontend, 'package.json')));
const files = [path.join(frontend, 'package.json'), ...Object.keys({
  ...manifest.dependencies, ...manifest.devDependencies
}).map(name => path.join(frontend, 'node_modules', name, 'package.json'))];
for (const file of files) {
  if (!fs.existsSync(file)) continue;
  const pkg = JSON.parse(fs.readFileSync(file)), range = pkg.engines?.node;
  if (range && !semver.satisfies(process.versions.node, range))
    console.log('Node ' + process.versions.node + ' does not fit ' + pkg.name + ' ' + (pkg.version || '')
      + ': engines.node ' + range);
}
`

// nodeCommand is args with a Node on PATH that fits the frontend: the shell's own, or else the newest fitting one fnm
// installed. pnpm runs at the version the frontend pins.
func (a *app) nodeCommand(ctx context.Context, args []string) (*exec.Cmd, error) {
	dir, err := a.nodeDir(ctx)
	if err != nil {
		return nil, err
	}
	// The pnpm shim reads packageManager from the working directory's package.json, which --dir does not change.
	if args[0] == "pnpm" {
		spec, err := a.pnpm()
		if err != nil {
			return nil, err
		}
		args = append([]string{"corepack", spec}, args[1:]...)
	}
	env := os.Environ()
	if dir != "" {
		path := dir + string(os.PathListSeparator) + os.Getenv("PATH")
		env = append(env, "PATH="+path)
		// exec.Command looks the program up in this process's PATH, not in the command's.
		if err := os.Setenv("PATH", path); err != nil {
			return nil, err
		}
	}
	return command(ctx, a.root, env, args...), nil
}

// nodeDir is the directory to put first on PATH, or "" when the shell's Node fits.
func (a *app) nodeDir(ctx context.Context) (string, error) {
	node, err := exec.LookPath("node")
	if err != nil {
		return "", err
	}
	reasons, err := a.nodeMisses(ctx, node)
	if err != nil || reasons == "" {
		return "", err
	}
	versions := fnmVersions()
	installed, err := filepath.Glob(filepath.Join(versions, "v*", "installation", "bin", "node"))
	if err != nil {
		return "", err
	}
	slices.SortFunc(installed, func(a, b string) int { return slices.Compare(nodeVersion(b), nodeVersion(a)) })
	for _, candidate := range installed {
		if missed, err := a.nodeMisses(ctx, candidate); err == nil && missed == "" {
			return filepath.Dir(candidate), nil
		}
	}
	return "", fmt.Errorf("%s\nno Node under %s fits either; install one that does with fnm", reasons, versions)
}

func (a *app) nodeMisses(ctx context.Context, node string) (string, error) {
	npm, err := exec.LookPath("npm")
	if err != nil {
		return "", fmt.Errorf("npm brings the semver package this check needs: %w", err)
	}
	out, err := exec.CommandContext(ctx, node, "-e", engines, filepath.Join(a.root, a.Frontend), npm).Output()
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return "", fmt.Errorf("%s could not check engines: %s", node, exit.Stderr)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func fnmVersions() string {
	dir := os.Getenv("FNM_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share", "fnm")
	}
	return filepath.Join(dir, "node-versions")
}

// nodeVersion reads the numbers of .../v22.1.0/installation/bin/node.
func nodeVersion(node string) []int {
	name := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(node))))
	var numbers []int
	for part := range strings.SplitSeq(strings.TrimPrefix(name, "v"), ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			n = -1
		}
		numbers = append(numbers, n)
	}
	return numbers
}

func (a *app) pnpm() (string, error) {
	path := filepath.Join(a.root, a.Frontend, "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var manifest struct {
		PackageManager string `json:"packageManager"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	if !strings.HasPrefix(manifest.PackageManager, "pnpm@") {
		return "", fmt.Errorf("packageManager in %s is %q, not pnpm@VERSION", path, manifest.PackageManager)
	}
	return manifest.PackageManager, nil
}
