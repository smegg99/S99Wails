# S99Wails

`s99wails` is a set of reusable building blocks for Wails v3 desktop apps:
OS accent and dark-mode detection, native-side localization, a theme-aware
system tray, native workspaces and tab transfers, update checks, crash screens,
window-state persistence, autostart, WebKit workarounds and Wails services.

[USAGE.md](USAGE.md) is how an app imports it.

## Architecture

![S99Wails packages, generators and shared dependencies](docs/contents.svg)

Diagram sources: [`docs/contents.dot`](docs/contents.dot).
Render with Graphviz: `dot -Tsvg docs/contents.dot -o docs/contents.svg`.

The [shared relationship graph](https://github.com/smegg99/S99Base/blob/main/docs/relations.svg)
shows the complete connections between these three libraries:

| Boundary | Dependency | Code |
| --- | --- | --- |
| Go: `shell/update` | S99Base `release/ghreleases`, `release/mdlocale`, `release/version` | [latest.go](shell/update/latest.go), [notes.go](shell/update/notes.go), [memory.go](shell/update/memory.go) |
| Go: `internal/jsonfile`, for the file stores of `shell/update` and `shell/windowstate` | S99Base `common/atomicfile` | [jsonfile.go](internal/jsonfile/jsonfile.go) |
| Optional generated TypeScript | S99AB `@smegg99/s99ab/appearance` | [appearanceBridge.ts](frontendgen/integrations/s99ab/appearanceBridge.ts) |
| Optional generated TypeScript | S99AB `@smegg99/s99ab/tabs` | [tabsBridge.ts](frontendgen/integrations/s99ab/tabsBridge.ts) |

The root Go module requires S99Base v1.3.0 and Wails v3.1.0. It does not import
S99AB's Go module. Without `frontendgen --s99ab`, the emitted helpers have no
S99AB dependency. With it, `bridgeDesktopAppearance` supplies OS appearance and
`bridgeDesktopTabs` connects S99AB tabs to native workspace windows. The app
supplies generated service bindings, persistence and view payloads.

[S99Config](https://github.com/smegg99/S99Config) is used by the example config
service; [S99Logger](https://github.com/smegg99/S99Logger) and
[S99Locale](https://github.com/smegg99/S99Locale) support logging and localization.

## Features

- `platform/accent`: OS accent color and dark/light scheme, with a change watcher.
  Linux (XDG portal), Windows (registry), macOS (defaults). No Wails
  dependency.
- `platform/notify`: desktop notifications with optional activation callbacks.
  Linux sends lazily over the session bus; failures remain errors, and the next
  send reconnects. Windows shows toasts through Wails' notification service,
  which the app registers with `Desktop.Service()`. Other platforms return
  `errors.ErrUnsupported`.
- `platform/runtimestore`: small per-user values cleared when the login session
  ends: files under `$XDG_RUNTIME_DIR`, private to the user, on unix; values
  sealed with DPAPI in a volatile `HKCU\Software\<app>-runtime` key on Windows.
- `platform/autostart`: launch on login, per user, no elevation. XDG `.desktop`,
  registry Run key, LaunchAgent.
- `platform/env`: selectable WebKitGTK render paths (`auto`, `nogbm`, `shm`,
  `legacy`), AppImage detection, opt-in X11 default for Plasma Wayland sessions,
  GPU detection, the language of GTK's file dialogs and WebView2's data folder.
- `platform/console`: where a windowed program writes its help and its log. On
  Windows, help goes to the console of the program that started it.
- `locale`: go-i18n wrapper for native-side strings with plurals, template
  data, language matching, and an OnChange hook; `System` picks the user's
  language, from Windows' display languages too. No Wails dependency. It loads
  the flat JSON `backend` target of [S99Locale](https://github.com/smegg99/S99Locale)
  (`loc build`), which also emits the vue-i18n frontend catalogue from the same
  source; `loc check` keeps the two in step.
- `shell/tray`: theme-aware tray icon with serialized updates, re-localizable
  menus, click-to-toggle, and close-to-tray. On Linux it is its own
  StatusNotifierItem over D-Bus, so the panel draws the SVG icon theme;
  Windows and macOS use the Wails tray.
- `shell/window`: resize limits written onto `application.WebviewWindowOptions` in
  one call. They bind on X11 and on Wayland. `GPUPolicy` turns compositing off
  without a usable GPU, and `TitleBarTheme` follows the app's theme on Windows.
- `shell/windows`: account-scoped native workspaces, acknowledged tab transfers,
  close/quit barriers, geometry clamped to the screens and saved (`TrackPlace`),
  tab drags across windows on X11 and Wayland (on Wayland the window
  under the release takes the tab), and page items carried into another window (`Carry`); on Windows and macOS
  the page tears a dragged tab off. The app supplies persistence and view payloads.
  See [USAGE](USAGE.md#native-workspaces).
- `shell/editkeys` and `shell/mousenav`: edit shortcuts and mouse navigation
  events addressed to the window that received the input. `editkeys.Watch`
  also keeps WebKitGTK 2.54 from crashing on a paste from a selection nothing
  owns (X11).
- `shell/crash`: a watcher copy of the program that opens the app's own
  frontend as an error screen when the app cannot start, crashes, stops
  responding or is killed. See [USAGE](USAGE.md#error-screen).
- `shell/wailslog`: Wails' own log lines in s99logger, without binding arguments,
  served files and the errors that the page already shows.
- `shell/update`: desktop GitHub update checks and bundled release notes with persistent version choices.
- `shell/windowstate`: window geometry persisted across runs behind a two-method
  Store interface.
- `services/{browser,logger,theme,title}`: Wails-bound services with typed TS
  bindings generated by `wails3 generate bindings`.
- `traygen`: pregenerates tray icons per theme and state from labeled SVGs
  plus a CUE config, with typed Go accessors, and optionally the app's own
  icon as an embedded PNG.
- `frontendgen`: emits the Vue composables (runtime detection, locale
  sync, system theme, log bridge, window title, edit keys, crash screen) into your app's frontend
  tree, no npm packaging.
- [`webbench`](./webbench): measures a page inside WebKitGTK and compares
  render-path configurations, one child process per configuration.
  `cmd/s99webbench` is the command that drives it. Linux only.

## Prerequisites

Everything under `platform/`, plus `locale`, builds with the Go toolchain
alone and cross-compiles cleanly. `shell/` and `services/` touch a window, so
they need the platform's webview stack:

- Go 1.27+
- CGO enabled and a C compiler (gcc or clang), for any Wails build and for
  `webbench`
- GTK 3 dev headers: `libgtk-3-dev` on Debian, `gtk3-devel` on Fedora
- WebKit2GTK 4.1 dev headers: `libwebkit2gtk-4.1-dev`,
  `webkit2gtk4.1-devel`
- Node.js compatible with the dev dependencies and pnpm 10.30.1, only for the
  TypeScript checks; install with `pnpm install --frozen-lockfile`
- `just` to run the repository recipes

`webbench` and `cmd/s99webbench` are Linux only: `webbench.Run` lives in a
cgo file behind a linux build tag, so the command does not compile elsewhere.

## Install

If your checkout requires private-repository access, configure Go and Git for
an account with access:

```sh
go env -w GOPRIVATE='github.com/smegg99/*'
git config --global url."ssh://git@github.com/smegg99/".insteadOf "https://github.com/smegg99/"
```

```sh
go get github.com/smegg99/s99wails/v2
go get -tool github.com/smegg99/s99wails/traygen/v2
go get -tool github.com/smegg99/s99wails/v2/frontendgen
```

In v2 the OS-facing packages live under `platform/`, the window and tray ones
under `shell/`, and the import path carries the `/v2` suffix. `traygen` is a
separate module; the code it emits imports `shell/tray`, so it also carries the
suffix. Its tags use the `traygen/v2.x.y` prefix independently of the root module.

The module pins upstream `wails/v3 v3.1.0`. On Linux, build with
`-tags gtk3` (WebKit2GTK 4.1); the GTK 4 stack renders a blank window on many
GPU setups.

This module uses [S99Base](https://github.com/smegg99/S99Base) for GitHub releases,
localized release notes, version comparison and whole-file writes. It does not import S99AB's Go
module. The optional `frontendgen --s99ab` bridges connect generated composables
to the S99AB Nuxt layer.

To develop against local checkouts instead of released tags, point replace
directives at them in your app:

```
replace (
	github.com/smegg99/s99wails/v2 => ../S99Wails
	github.com/smegg99/s99wails/traygen/v2 => ../S99Wails/traygen
	github.com/smegg99/s99base => ../S99Base
)
```

## Quick Start

A localized tray with theme-aware icons, wired for locale changes:

```go
locales, _ := locale.New(localeDir, "en")

manager := tray.NewManager(app, tray.Options{
    Icons:   trayicons.ForStatus(trayicons.StatusIdle), // traygen output, or your own IconsFunc
    TemplateIcon: trayicons.TemplateIcon,
    Tooltip: func() string { return locales.T("tray.tooltip") },
    OnClick: func() { tray.Toggle(window) },
})
manager.RegisterEvents(app)
defer manager.Close()

manager.SetMenu(func() []tray.Item {
    return []tray.Item{{Label: locales.T("tray.show"), OnClick: func() { tray.Show(window) }}}
})
locales.OnChange(manager.RebuildMenu)

tray.CloseToTray(window, func() bool { return cfg.CloseToTray }, quitting.Load)
```

`examples/minimal` is the full wiring. The config package (CUE schema and
generated types), `main.go`, and your menu builder stay in the app;
`examples/configservice` is the starting point for the config part.

## Code generation

Both generators run through `go generate ./...` next to your other
generated code, and `wails3 generate bindings` emits typed TS models for
the services (including `accent.Info`).

traygen: declare states in `trayicons.cue`, label recolorable elements in
your SVGs with `inkscape:label`, and one icon per theme and state comes
out, plus typed accessors. Rendering is resvg in wasm: no system
dependencies, deterministic output.

Linux publishes SVGs by native icon-theme name, with PNG pixmaps available
for hosts that cannot resolve SVGs. Windows gets a multi-resolution ICO;
macOS gets a menu-bar PNG with a Retina-sized primary and optional template
tinting. Artwork stays centered, keeps its aspect ratio and receives a
platform-specific transparent inset. See [USAGE.md](USAGE.md#tray-artwork)
for sizes, separate hand-editable sources and native-size preview sheets.

```cue
prefix: "app-tray"
slots: ["badge"]
themes: {
    dark:  source: "logo-dark.svg"
    light: source: "logo-light.svg"
}
states: {
    idle: {}                          // slots without a color are hidden
    error: slots: badge: "#FF0000"
}
```

```go
// next to the SVGs and trayicons.cue:
//go:generate go tool traygen --config trayicons.cue

// switch states at runtime:
manager.SetIcons(trayicons.ForStatus(trayicons.StatusError))
```

An optional `appIcon` block renders one more SVG as is, with no themes and
no states, for the window, the taskbar and the packages. The first size is
embedded as `AppIcon`; Wails on Linux takes PNG bytes here, not SVG.
`appicon/hicolor` under `--out` holds the source SVG and every size under the
paths Linux desktops look in, `scalable/apps/<name>.svg` and
`<N>x<N>/apps/<name>.png`; `s99app` packages it as is. `appicon/` is removed on
every run, so keep the source elsewhere; traygen refuses a source inside it.

```cue
appIcon: {
    source: "app-icon.svg" // relative to trayicons.cue
    name:   "example-app"  // the menu entry's Icon=
    sizes: [256, 48]       // the default
}
```

```go
application.New(application.Options{Icon: trayicons.AppIcon})
```

frontendgen: the Vue composables ship the same way. The emitted files
import only `vue` and `@wailsio/runtime`; binding services are injected by
the caller. Event names, service paths and the crash query key the composables
share with Go arrive in `names.ts`, generated from the Go constants.

```go
//go:generate go tool frontendgen --out ../frontend/app/composables/s99wails
```

s99app: an app describes itself in one `app.cue` and gets its packages, installers,
release and install tests from here, so it holds no packaging files of its own.
See [USAGE.md](USAGE.md#building-and-releasing-an-app) for `app.cue`, the commands
and the tools they need, and [`examples/s99app`](examples/s99app/app.cue) for a
complete file. The packages are for Linux and Windows; there is no macOS build.

```sh
go tool s99app package             # per-user archive with an installer, in dist/
go tool s99app install             # the same, installed for this user
go tool s99app version 1.0.1       # set VERSION and the app's Go constants
go tool s99app release --rehearsal # every package, from uncommitted changes too
```

frontendgen, traygen, s99app and `cmd/s99webbench` are Cobra commands. Flags take two
dashes (`--out`, not `-out`). Each takes `--lang en|pl`; without it,
`S99WAILS_LANG` and then the OS locale pick the language. Progress and errors
go to stderr, help and JSON to stdout. Exit 0 means done, 1 failed work and 2
a usage error.

## Examples

Examples are a separate Go module. Run terminal examples from that directory:

```sh
cd examples
go run ./accent
```

The examples marked gtk3 open a window and need `go run -tags gtk3 ./name` on
Linux. They require a display and the native development libraries above.

| Example | Shows |
| --- | --- |
| [`accent`](./examples/accent) | OS theme snapshot |
| [`accentwatch`](./examples/accentwatch) | live accent/dark-mode changes |
| [`locale`](./examples/locale) | translate, switch language, fallback |
| [`localeplurals`](./examples/localeplurals) | template data and plurals |
| [`localechange`](./examples/localechange) | OnChange hook for menu rebuilds |
| [`env`](./examples/env) | webkit workarounds, AppImage, X11 defaulting |
| [`autostart`](./examples/autostart) | `.desktop` round-trip in a sandbox |
| [`traygen`](./examples/traygen) | icons generated from CUE, read back |
| [`frontendgen`](./examples/frontendgen) | Vue composables emitted into an app |
| [`s99app`](./examples/s99app) | the `app.cue` of a packaged app |
| [`tray`](./examples/tray) (gtk3) | tray menu, toggle, close-to-tray |
| [`windowstate`](./examples/windowstate) (gtk3) | geometry across restarts |
| [`themewatch`](./examples/themewatch) (gtk3) | theme service events |
| [`minimal`](./examples/minimal) (gtk3) | everything wired together |
| [`configservice`](./examples/configservice) | copy-me app config template |

Godoc examples with verified output live next to the packages
(`go test ./locale/ -run Example -v`).

## Development

`just check` runs `gofmt`, `go vet` and `go test` across all three modules
(root, `traygen`, `examples`), the vitest suite for the emitted composables,
eslint and tsc over the TypeScript assets, shfmt and shellcheck over the scripts
in `s99app`, the VERSION drift check, and two
regeneration diffs: `examples/frontendgen/gen` against `frontendgen/assets`,
and `examples/traygen` against its SVGs and CUE. The frontendgen Go tests also
fail when `frontendgen/assets/names.ts` no longer matches the Go constants.

```sh
just            # list recipes
just check      # everything
just fix        # eslint --fix
just frontendgen  # regenerate the emitted composables
just traygen      # regenerate the example tray icons
just names        # regenerate frontendgen/assets/names.ts from the Go constants
just locales      # rebuild the commands' catalogues from i18n/ and traygen/i18n/
```

`VERSION` is the source of truth for the version; `just set-version 2.0.1`
writes it and `package.json` together. `package.json` exists only for eslint
and tsc; the composables reach an app through frontendgen, not npm.

## License

[MIT](LICENSE).
