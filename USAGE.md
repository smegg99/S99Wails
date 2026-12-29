# Using s99wails

## Credentials

Set both. `GOPRIVATE` alone makes Go fetch over direct git, which then has no
credentials.

```sh
go env -w GOPRIVATE='github.com/smegg99/*'
git config --global url."ssh://git@github.com/smegg99/".insteadOf "https://github.com/smegg99/"
```

## Import

```sh
go get github.com/smegg99/s99wails/v2
go get -tool github.com/smegg99/s99wails/v2/frontendgen
go get -tool github.com/smegg99/s99wails/traygen/v2
```

| Import | What |
| --- | --- |
| `v2/platform/accent` | OS accent colour and dark mode, with a watcher |
| `v2/platform/autostart` | launch on login, per user |
| `v2/platform/notify` | native notification sender: Linux session bus, Windows toasts |
| `v2/platform/env` | webview workarounds, call before the GUI starts |
| `v2/platform/console` | help and log output of a windowed program |
| `v2/platform/runtimestore` | per-user values cleared at logout: runtime directory on unix, volatile registry key on Windows |
| `v2/locale` | native-side strings, plurals, language switching, the user's language |
| `v2/shell/tray` | theme-aware tray, rebuildable menus, close-to-tray |
| `v2/shell/window` | resize limits, GPU policy, title bar theme |
| `v2/shell/windowstate` | geometry across restarts |
| `v2/shell/windows` | account-scoped windows whose tabs move between them |
| `v2/shell/editkeys` | undo and redo keys reach the page on Linux |
| `v2/shell/mousenav` | mouse back and forward buttons step through history |
| `v2/shell/crash` | error screen for startup failures and crashes, drawn by the app's frontend |
| `v2/shell/wailslog` | Wails' own log lines into s99logger |
| `v2/services/browser` | open a URL in the real browser |
| `v2/services/logger` | frontend logs into s99logger |
| `v2/services/theme` | theme events to the frontend |
| `v2/services/title` | window title from the frontend |
| `v2/webbench` | render-path benchmark, Linux only |

`platform/*` and `locale` cross-compile and need no Wails, except
`platform/notify` on Windows, which uses Wails' notification service (pure Go
there). `shell/*`, `services/*` and `webbench` need the webview stack.

## Build

```sh
go build -tags gtk3 -o bin/app .
```

Needs GTK 3 and WebKit2GTK 4.1 dev headers, CGO and a C compiler. The GTK 4
stack renders a blank window on many GPUs.

Generate bindings with the pinned module, not a `wails3` on `PATH`: another
version writes bindings the runtime does not match.

```sh
go run github.com/wailsapp/wails/v3/cmd/wails3 generate bindings -d frontend/bindings -ts
```

## Render setup

Call `env.Setup(env.Options{})` before creating the Wails application. The zero
options preserve WebKit's native rendering path and the user's environment.
`S99_RENDER=nogbm`, `shm` or `legacy` selects an explicit fallback; `auto` leaves
the native path alone. Set `AppImageRenderPath` when a packaged app requires a
different default on unknown host GPU stacks. `PreferX11` is an explicit option,
since it changes the available refresh rates and monitor scaling under Wayland.
The result reports the selected path and its source for diagnostics.

`env.SetDialogLanguage(code)` also goes before the application: GTK reads the
language of its file dialogs once. Two webview options come ready:

```go
application.WindowsOptions{WebviewUserDataPath: env.WebviewData(dataDir)}
application.WebviewWindowOptions{
	Linux:   application.LinuxWindow{WebviewGpuPolicy: window.GPUPolicy()},
	Windows: application.WindowsWindow{Theme: window.TitleBarTheme(theme)},
}
```

`WebviewData` keeps WebView2's profile in the local data folder instead of the
roaming one. `GPUPolicy` turns compositing off when the user can open no GPU
device (`env.HasGPU`), where llvmpipe would redraw the whole window on each frame.

## Console, language and Wails' log

```go
stdout, stderr := console.Output() // help and refusals
language := locale.System("APP_LANG", supported, "en")
sink := s99logger.NewConsoleSink(console.LogOutput())
application.Options{Logger: slog.New(wailslog.Handler("wails_runtime", level))}
```

A windowed Windows build has no console. `Output` then writes to the console of
the program that started it, and `LogOutput` drops the lines. `System` reads the
app's own variable, then `LC_ALL`, `LC_MESSAGES` and `LANG`, or on Windows the
user's display languages.

`wailslog.Handler(id, level)` logs Wails' lines as event `id` on the default
s99logger, with the text under `detail`. `level` is the app's own: Wails' warnings
and errors pass, and its info lines only when the app logs debug. Wails' debug
lines never pass, because they hold the arguments of every binding call, passwords
included. A bound method's error counts as info, since the page gets it; an app that
wants its unexpected errors in the log writes them in
`application.Options.MarshalError`.

## Generators

```go
//go:generate go tool traygen --config trayicons.cue
//go:generate go tool frontendgen --out ../frontend/app/composables/s99wails
```

`frontendgen --s99ab` also emits the appearance and tabs bridges, for an app that
extends the `@smegg99/s99ab` layer. Flags take two dashes; `--lang en|pl` (or
`S99WAILS_LANG`) picks the language of the help and the status lines. Exit 2
is a usage error, exit 1 failed work.

`names.ts` holds every event name, service path and query key the composables
share with Go. It is generated from the Go constants (`just names`); the
frontendgen tests fail when it is stale.

`frontendgen` also emits `installDesktopEditKeys`. Install it once in the
frontend alongside the native `shell/editkeys.Watch` registration:

```ts
import { installDesktopEditKeys } from './composables/s99wails/editKeys'

const stop = installDesktopEditKeys()
// Call stop when the frontend owner is disposed (including hot reload).
```

`editkeys.Watch(win, onError)` reports a window it cannot watch to `onError`; a nil
`onError` drops the failure.

The bridge dispatches the native `edit:key` undo/redo event to the focused
control. If no listener takes it, an editable control receives its native undo
or redo. It also prevents WebKitGTK from pasting the primary selection on a
middle release outside the focused text field; a release inside the field
retains its normal paste. The returned function removes both subscriptions.

## Error screen

`shell/crash` opens the app's own frontend at `/?s99crash` with only its
`Service` bound, in a window of `Options.Width` x `Height` that is also its
minimum (pass the main window's minimum). It gathers the report and runs Copy,
Save, Email, Show log file, Restart, Close, Wait, Kill and SetTitle; the
frontend draws the screen, for example with S99AB's `UiCrashScreen`, whose
`title` event goes to `crashActions.setTitle`.

```go
opts := crash.Options{App: application.Options{Name: "App", Icon: icon, Assets: assets}, Version: version, ReportEmail: "me@example.com"}
_ = crash.Watch(opts)                      // first in main
// application.Options{PanicHandler: crash.PanicHandler, ...} for the main app
log := s99logger.New(s99logger.MultiSink(s99logger.MinLevel(console, s99logger.LevelInfo), crash.Sink()), s99logger.Options{MinLevel: s99logger.LevelDebug})
crash.Describe(crash.Details{Lang: "pl", LogFile: logPath})
crash.Show(opts, crash.Failure{Kind: crash.KindConfig, File: path, Err: err.Error()}) // before the main app
// with the main app: register &crash.Heartbeat{}, call stop := crash.Beat() after application.New
// (past its single-instance check); the quit ends it, stop() ends it earlier
crash.Done()                               // last step of a clean shutdown, outside any shutdown deadline
```

`Watch` runs a watcher copy of the program and points `debug.SetCrashOutput`
at a pipe to it. The runtime makes its crash output blocking, so on Linux it gets
its own file description of the pipe and the app's end stays non-blocking: a line
of up to 512 bytes goes in at once when the pipe has room and nothing is queued,
so the lines just before a fatal crash are not lost. Otherwise, and on other
systems always, one writer goroutine sends the queue, and a full queue drops log
lines; no caller ever blocks. `Done` and `PanicHandler` drain the queue for up to
a second, then give the last line another second, so the process exits even when
the watcher stopped reading. The watcher keeps the last 1000 log lines from
`crash.Sink`, so a report has the debug history up to the end.

| The pipe ends with | The watcher shows |
| --- | --- |
| `Done` | nothing |
| `windows.QuitOnSignal`'s exit after a second signal or when its grace runs out | nothing |
| no `Beat` yet, as when a second instance hands over to the first | nothing |
| a crash trace, or a panic Wails recovered through `PanicHandler` | `crash`, with the trace |
| a quit Wails started, as when a closer runs out of time or the user kills a slow quit | nothing |
| none of these | `killed`; on Linux `oom` when `oom_kill` in its cgroup's `memory.events` rose |

A native or page beat silent for 15 s opens `hang` with `alive`: Wait hides it
for another 15 s and beats that return hide it too; Kill sends SIGQUIT so the
runtime writes every goroutine's stack into the report, then SIGKILL after
5 s. Windows has no SIGQUIT, so its hang report has no stacks. When Wails
starts to quit, `Beat` tells the watcher, which stops expecting native and page
beats; a quit still running after 30 s opens `hang` the same way, so a quit that
never ends can be killed with its stacks. Close and Restart
are refused while a hung app still runs. A watcher that
gets SIGTERM, as at logout or from a dev runner signalling the process group,
dies quietly.

Email writes the full report to `<user cache>/<app>/reports` (kept 14 days) and
hands it and the log file to the mail client as attachments: `xdg-email` on
Linux when the default mailto handler is Thunderbird, Betterbird, KMail or
Evolution, Simple MAPI (`MAPISendMailW`) on Windows. Any other client, or a
failure within 10 s, gets a `mailto:` with the report in the body.

```ts
import { crashActions, installCrashHeartbeat, isCrashWindow, onCrashReport } from './composables/s99wails'
// isCrashWindow() in the root picks the screen; crashActions.report() loads it and
// onCrashReport follows a hang's update. installCrashHeartbeat() runs in the main window.
```

An `appIcon` block in `trayicons.cue` adds the window icon as `AppIcon`, a PNG
for `application.Options.Icon` (README, "Code generation").

## Update check

`shell/update` checks stable GitHub releases of a public repository and selects
one newer than the running version with an asset for the desktop OS and
architecture. Drafts, prereleases and releases for another platform are skipped.
It only opens a download page; it does not download or install the update.

```go
updates := update.New(update.Options{
    Owner: "smegg99", Repo: "App", Version: version,
    DownloadURL: "https://example.com/#downloads",
    Changelog: changelog, Store: store,
    Enabled: func() bool { return settings.CheckUpdates },
    Existing: hasHistory, OnError: logWarning,
})
// Add application.NewService(updates) to application.Options.Services.
stop := update.Schedule(updates) // after application.New
// Call stop() before closing the installation store on shutdown.
```

`Schedule` checks after 10 seconds, then every 6 hours. It derives its context
from the application and cancels the in-flight request when stopped; `stop`
returns immediately and can be called repeatedly. Calling `Check(ctx)` starts
a manual check, including when the setting is turned on. Overlapping checks do not start another request. Disabled checks, empty versions and non-desktop
platforms make no request; nil `Enabled` means enabled.

A check sends one plain GET to the GitHub API with User-Agent `Repo/Version`.
No install ID, usage data, token or other application data is sent. HTTP and
storage failures reach `OnError`; the check returns its error and emits no
failure event. `APIBase` and `HTTPClient` let tests use a local server.
`DownloadURL` overrides the GitHub release page; an empty value uses that page.

`Store` provides `Load() (Memory, bool, error)` and `Save(Memory) error`.
`update.FileStore(path)` keeps the memory in one JSON file.
`Memory.Ignored` is the version the user ignored, without its leading `v`;
`Memory.Notes` is the last running version whose notes were handled. Storage
is read lazily, so construct the service before opening the application store.
A fresh installation records its version silently. When `Existing` reports
prior application data, or the stored notes version is older, `State(locale)`
returns the bundled changelog resolved from `<!-- lang:xx -->` sections, falling
back to English. Empty notes are omitted. Notes work offline and are independent
of `Enabled`. Nil `Existing` means a fresh installation.

`frontendgen` emits `updateActions` and its `UpdateRelease`, `UpdateNotes`,
`UpdateState` and `UpdateActions` types. The calls use generated service names:

| Action | Go method | Result |
| --- | --- | --- |
| `state(locale)` | `State` | current version, optional update and optional notes with their language |
| `ignore(version)` | `Ignore` | persists this ignored version; newer versions can still appear |
| `notesShown()` | `NotesShown` | records the running version and preserves the ignored version |
| `download()` | `Download` | opens the found release's page in the system browser |
| `check()` | `Check` | starts an enabled check now |
| `onAvailable(callback)` | event `s99update:available` | receives a Release; returns an unsubscribe function |

The frontend reads state on load and after events. It owns dialog visibility
and ordering; `shell/update` does not show or raise a window.

## Tray artwork

The generated `ForStatus` supplies SVG icon themes and native bitmap assets
to `shell/tray.Manager`. On Linux the manager is its own StatusNotifierItem
(Wails' Linux tray publishes only a pixmap): it sets `IconName` and
`IconThemePath`, keeps `IconPixmap` populated as a fallback, and publishes the
tooltip. Windows and macOS use the Wails tray. Flat SVG names support hosts without
theme indexing; `index.theme`, scalable and fixed-size status directories
support hosts that select artwork by size. The manager extracts embedded
themes to its own private temporary directory; `Close` returns after the tray is
gone and that directory removed, or after two seconds when a main-thread call is
stuck because `app.Run` already returned; an icon update requested before `Close`
is dropped. `OnError` runs outside the manager's locks, so it may rebuild the
menu; it must not call `Close`, which waits for the goroutine that reports icon
errors. Without an `OnError`, a panic in the app's icon code is raised again so
the crash watcher sees it.

`SetMenu`, `RebuildMenu`, `SetIcons` and theme changes only queue work for the
manager's goroutine and never wait on the main thread, so any goroutine
(including a listener that Wails' shutdown waits for) may call them. That
goroutine runs the menu builder and `Options.Tooltip` and pushes the results,
so the menu changes shortly after the call returns. After `Close` no push runs.

| Platform | Default physical sizes | Native asset | Transparent inset |
|---|---|---|---|
| Linux | 32, 22, 24, 48, 64 | SVG theme; 32px PNG pixmap fallback | 0 |
| Windows | 16, 20, 24, 32, 40, 48 | ICO containing every size; PNGs also emitted | 6.25% per edge |
| macOS (`darwin`) | 44, 22 | 44px PNG, downsampled by AppKit on standard-density displays | 9% per edge |

Each profile can set `sizes` and `padding`; the first size supplies its
primary PNG. ICO includes all Windows sizes so Windows can pick its native
resolution. Set macOS `sizes: [22, 44]` if a 22px primary is desired instead.

Keep editable SVGs beside the config, outside generated theme directories:

```cue
platforms: {
    linux: sizes: [32, 22, 24, 48, 64]
    windows: {sizes: [16, 20, 24, 32, 40, 48], padding: 0}
    darwin: {sizes: [44, 22], padding: 0.09, template: false}
}
themes: {
    dark: {
        source: "logo-dark.svg"
        platforms: windows: sizeSources: {
            "16": "logo-dark-small.svg"
            "20": "logo-dark-small.svg"
            "32": "logo-dark-medium.svg"
        }
    }
    light: {
        source: "logo-light.svg"
        platforms: windows: sizeSources: "16": "logo-light-small.svg"
    }
}
```

Reuse one simpler source at several sizes or supply an SVG for each size.
Unspecified sizes use the main artwork. Sources are relative to the config;
all sources must retain the declared `inkscape:label` slots so state colors
and hiding still work. SVGs need a `viewBox` or positive pixel dimensions.
Padding applies after source selection, so set it to zero if the source
already includes the desired margin.
The generator fits artwork by expanding the root `viewBox`, preserving a
single SVG viewport. Nested SVG viewports can parse successfully while
rendering completely transparent in Qt (including KDE's tray renderer).
`TestFitSVGWithQtRenderer` checks the native Qt renderer when a C++ compiler,
pkg-config and Qt6Svg/Qt6Gui development files are installed; it does not
require a display or desktop session.

Source precedence, from lowest to highest: `theme.source`, `state.source`,
`theme.stateSources[state]`, `theme.platforms[platform].source`, platform
`stateSources[state]`, platform `sizeSources[size]`. Linux's scalable/flat
SVG uses the platform source; size-specific SVGs live in fixed-size directories.
A host using flat lookup scales the main SVG and cannot select size overrides.

`platforms.darwin.template: true` generates black pixels preserving alpha.
Pass `TemplateIcon: trayicons.TemplateIcon` to the manager so AppKit tints
them. Template mode removes status colors; use distinct artwork for states
if their meaning depends on color. Default mode preserves colored badges.

Run `go generate` after editing. Inspect `preview-linux.png`,
`preview-windows.png` and `preview-darwin.png` at 100% zoom: every size and
state is shown on both panel themes at actual pixel dimensions. `preview.png`
keeps the primary Linux size overview. `examples/traygen` includes two simple
16px masters that override the Windows source. Never edit generated assets:
regeneration removes stale theme directories and refuses sources inside them.

## Building and releasing an app

```sh
go get -tool github.com/smegg99/s99wails/v2/s99app
```

`app.cue` in the app's repository holds the app's names and paths. [`schema.cue`](s99app/schema.cue)
explains every field, and [`examples/s99app/app.cue`](examples/s99app/app.cue) sets all but the paths that have a
default. `VERSION`, `LICENSE` and `CHANGELOG.md` stand beside it. `icons` is the directory traygen's `appIcon` writes.

| Command | Does |
| --- | --- |
| `version [NEW] [--check]` | writes VERSION, name and title into the app's Go file as `version`, `appID` and `displayName` |
| `node COMMAND` | runs a command with a Node.js that fits the frontend, from PATH or fnm, and pnpm at the pinned version |
| `generated` | runs the app's generator twice in a copy of the tree and names every file that differs |
| `package` | packs `bin/<name>` into `dist/` with `install.sh` and `uninstall.sh` for one user |
| `install` | does the same and runs that installer |
| `notices [--check]` | writes `THIRD_PARTY_NOTICES` from the Go modules and npm packages the program contains |
| `release-notes` | fails when a language of `CHANGELOG.md` does not open with this version |
| `release [--rehearsal] [TARGET...]` | builds and checks deb, rpm, Arch, archive and AppImage files and the Windows program and installer |
| `install-test` | installs a release in containers of five distributions and starts the app in each |
| `ui-check` | starts the app on a private X display and saves a capture |
| `files --out DIR` | writes every rendered file and script, to read them |

The commands read `app.cue` from the working directory, or the one `--config` names. A `justfile` then only names them:

```just
s99app := "go tool s99app"

install: build
    {{s99app}} install

release *args: check
    {{s99app}} release {{args}}
```

`release` refuses uncommitted changes, also in the repositories that `go.mod` or `package.json` take from a checkout.
`--rehearsal` builds anyway, into `dist/rehearsal/`. It never tags, pushes or uploads.

The app must build `bin/<name>` with its `build` command, and its go.mod must have the Wails CLI as a tool
(`go get -tool github.com/wailsapp/wails/v3/cmd/wails3`). The commands run on Linux:

- `package` and `install`: `tar`, `zstd`, `sha256sum`.
- `notices`: `python3` and the frontend's installed packages.
- `release`: also `docker`, `git`, `curl`, `7z`, `bsdtar`, `unsquashfs` and `desktop-file-validate`.
- `install-test`: `docker` and `python3`.
- `ui-check`: `Xvfb`, `xdotool`, ImageMagick and `dbus-run-session`.

`install-test`, and `ui-check --stub`, need `windowTest` in `app.cue`: a small Go server the app's window can connect to.
[s99app/README.md](s99app/README.md) describes the release, the install tests and the window tests.

## Local development

Point at checkouts in your app, never in a release:

```
replace (
	github.com/smegg99/s99wails/v2 => ../S99Wails
	github.com/smegg99/s99wails/traygen/v2 => ../S99Wails/traygen
)
```

A `replace` in a dependency's `go.mod` does not apply to your build, so a
released module must pin real tags. Wails itself comes from the module proxy
(`v3.1.0`); pin the same version in your app.

## Native notifications

Share one `platform/notify` sender between native callers, register its
service with Wails on every platform, and close the sender after those callers
stop. The service binds nothing for the frontend; Windows needs it to register
the app for toasts while Wails starts, and Linux starts nothing.

```go
sender := notify.New("Example")
defer sender.Close()
app := application.New(application.Options{
	Name:     "Example",
	Services: []application.Service{application.NewService(sender.Service())},
})
// Later, from a native caller:
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
err := sender.Send(ctx, title, body)
```

The application localizes `title` and `body` and handles `err`. Linux opens a
private connection to the existing session bus on first send, without
starting one, and reconnects after a failed send. Windows shows toasts under
the Wails application's `Name`, not the name given to `New`. A send there
fails until Wails has started the service, and for the whole run when the app
could not register for toasts. `Close` is final on both. Other platforms return
`errors.ErrUnsupported`.

The generated frontend log bridge takes application message keys:

```ts
const stopLogs = installFrontendLogBridge(LoggerService, {
  error: 'log.frontendUnhandledError',
  rejection: 'log.frontendUnhandledRejection',
})
```

The native logger translates those keys. Diagnostic text stays in structured
fields; call `stopLogs()` when disposing the bridge.

`platform/notify.Desktop.SendAction(ctx, title, body, label, activate)` adds a
default notification action. The callback runs when the desktop emits that
notification's activation; closing it removes the callback. Call `Close` at
application shutdown. The connection and signal reader are shared with `Send`.
On Windows the toast's click, or its one button named `label`, runs the
callback once; a toast left from an earlier run has nothing to run.

## Native workspaces

`shell/windows` keeps account-scoped windows with tabs that move between them.
The app supplies persistence and tab payloads; the library stores no
application data, credentials or document format.

Create the service with `windows.NewService(windows.Options{...})`:

- `Owner` returns the current account scope as an opaque string.
- `Layouts` returns saved window names and geometry; `Drop` removes a closed
  secondary window's saved entry.
- `Keep` is called before close or quit and must save accepted edits durably.
- `Denied` is the error returned for a stale owner; `BlockedKey` is the
  message key sent with `window:blocked` when close or quit is blocked.
- `Width`, `Height`, `MinWidth` and `MinHeight` set default and minimum sizes.

After creating the Wails app:

- `windows.Configure` takes a factory that builds a window from a name and
  optional geometry. Attach input, title, background and geometry listeners
  there.
- `windows.Register` installs a window's close handshake, its cleanup function
  and its close-to-tray preference.
- `windows.RequestQuit` belongs in the application's `ShouldQuit`. While a
  quit waits on the pages, as when a page asks about unsent edits, main's
  close button and `Registry.Toggle` show every window with main in front
  instead of hiding them.
- `windows.QuitOnSignal(service, grace)` handles SIGINT and SIGTERM; set
  Wails' `DisableDefaultSignalHandler` with it. A signal runs `Keep`, then
  quits without the pages' close handshake: a terminal's Ctrl+C and a
  session's SIGTERM reach the whole process group, so WebKit's processes are
  already gone and no page can answer. A failed `Keep` does not quit. A second
  signal, or `grace` running out, ends the process with code 1 and first tells
  the crash watcher the exit is deliberate.
- `windows.SetOwner` switches the account.
- `windows.RegistryOf` returns the window set for tray focus, show and hide.
- `windows.PlaceWindow` clamps saved or torn-off geometry to the available
  monitors and the minimum size, and returns where it put the window.
- `windows.TrackPlace` does that when a window is first shown, at the geometry
  given or where the window opened, and from then on saves its place through a
  `windowstate.Store`. A place from before the fit is never saved. Call it in the
  factory; the function it returns belongs in the cleanup given to `Register`.
- `windows.MonitorOf` names the screen nearest a window's rectangle without asking
  the window, so a store can add it to a saved place, also in the last save.
- `Registry.AnyFocused` reports whether a registered window has the focus, from
  the windows' focus events. It never waits on the main thread.
- The bound `WindowService.Front()` names the window that has the keyboard
  focus, or `""` when none has it; only a window whose page called `Ready`
  counts. Go answers because Wails' runtime `Window.Get(name)` acts on the
  calling window, so a page cannot ask another window for its focus.

The main window is named `main`; the library names secondary windows.

On the frontend, `frontendgen --s99ab` emits `tabsBridge.ts` with
`bridgeDesktopTabs`. Create it in a Vue scope and pass the generated window
bindings, an S99AB `useTabs` workspace, the scope identity, layout readiness and
flush, accepted-edit settling, the app's capture and adopt functions, and
localization for blocked transfers and errors. Call `init` after shell setup and
`ready` when the layout or window label changes. Pass `dragHooks` to S99AB's
`UiTabStrip`, and show `failure`, `cancellable`, `retry` and `cancel` in the
app's own UI. `closeEmptied` decides whether a secondary window left with only
pinned tabs by a move closes through the normal close handshake (`Close`); main
never does, because its close button hides every window or quits.

The optional `group(tab)` names the tabs that move with a tab, in strip order
and the tab included; without it a tab moves alone. A drag, a drop and `move`
then carry the whole group, and a drop on the window's own strip lands the
group at the slot and activates the dragged tab. `moveTabs(tabs, target, slot,
position)` sends tabs to one window: the first by `TearOff` when `position` is
given, else by `Move`, and the rest by `Move` to the window the first went to,
each one slot further. Pinned, moving and blocked tabs stay; the first refused
transfer stops the rest, which stay in place. `open(payload, target)` sends a
view that is not a tab here, in the shape `adopt` takes, to a new window or to
`target`; the receiving window adopts it as a tab, and this window only
acknowledges.

A transfer completes in order: the target adopts and flushes, then calls
`Claim`; the source removes and flushes, then calls `Released`. Go holds the
payload until completion and `Ready` replays unfinished transfers in the order
they were made, so a group arrives in strip order. `Cancel`
works before `Claim`. Transfer state lives in memory only, so the app must
journal accepted edits itself. A window with a tab in transit does not close,
and a failed layout or `Keep` write leaves the window open.

Cross-window hit testing uses GTK3's global pointer and the X11 window tree,
including child surfaces owned by another X client. An unrelated covering
window blocks the target. Dropping on the destination strip chooses a slot;
dropping elsewhere in its client area appends. A drop outside the source strip
still tears off when no other workspace is under the pointer.
The native regression runs with `go test -tags gtk3 ./shell/windows` and needs
`cc`, `pkg-config`, `xvfb-run` and `dbus-run-session`; it owns an isolated X server.

On X11, outside the source window the page hides its own dragged tab and an
input-less popup carries a PNG of it from `DragImage`. `tab:track` tells the
source page whether the pointer is inside its window and where.

Native Wayland (GTK3) gives no global pointer and no window positions. While the
button that pressed the tab is held, the compositor keeps the pointer on the
source window, and GTK reports every motion and the release to its webview,
wherever the pointer is. `BeginDrag` watches those events in Go, before WebKit
handles them, and Go decides the drag on release. On the source strip the tab
moves to that slot. Elsewhere Go asks GDK which window the pointer is over,
which GDK knows from the first poll after the release (Go polls every 16 ms for
up to 150 ms). Over another window of the app whose page called `Ready`, the tab
moves there: to the slot under the pointer on its strip, else to the end, and
that window comes to the front. Anywhere else, the source window included, it
tears off (`tab:drop` with an empty target and `positioned` false) and the
compositor places the new window. The target shows no slot while the button is
held, since Wayland tells a window nothing about a pointer grabbed by another
until the release. When the release
never reaches the window, the drag ends with `tab:drag-end` as soon as GTK
shows it, and the tab stays: a crossing or a motion with the button up (GTK
clears it when the compositor moves the pointer away while it is held), a new
press, a broken grab or a destroyed webview. After a crossing or a motion with
the button up, or a broken grab, the window service gives WebKit a button
release outside the webview: WebKit would otherwise still count the button as
held and take the next press for a move, so the next drag would not start.
`tab:track` works as on X11.

Wayland lets no window draw outside itself (KWin clips a subsurface to its
window), so on Wayland the picture from `DragImage` rides the pointer as its
cursor, with the cursor theme's arrow on top: the compositor draws the cursor
of the window that holds the pointer everywhere, over other windows and other
screens, from the first `DragImage` until the release. `DragImage` then returns
true, and the page hides its own picture inside the window too; on X11 it
returns false. A release over a window's title bar or frame, which the
compositor draws, is not over that window's page and tears off. No compositor
drag runs, so other programs under the pointer neither take focus nor rise
above the source window. A touch drag, or a button released before Go attached,
gets false from `BeginDrag`, and the page decides from its own pointer events,
as on Windows and macOS: a release on its strip reorders, anywhere else tears off.

`Carry(owner, id, kind, payload)` takes a page item, such as a lesson or a tree
row, out of its window on Linux, X11 and Wayland alike. The page calls it once
its own pointer drag starts, while button 1 is still held, and keeps its own
drag and pointer events inside the window. Go watches the press in the calling
window's webview, as for a Wayland tab drag, and at the release asks GDK which
window the pointer is over, polling as above. Over another window of the app
whose page called `Ready`, only that window gets `carry:drop` with
`CarryDrop{id, source, kind, payload, x, y}`: `x`, `y` are the pointer in its
webview in CSS pixels, so its page finds the element there and decides what
the drop does. Go brings no window to the front. A release over the source
window, another program or the desktop, a lost release, `CancelCarry(id)` from
the calling window, an account change, a quit, the source's or the target's
close, and the one-minute deadline send no drop. Once the release is decided,
the source window alone gets `carry:end` with `CarryEnd{id, target}`: `target`
is the window that got `carry:drop`, empty when none did. It also comes for a
lost release, a cancel from Go (an account change, a quit, the source's close)
and the deadline, with an empty target, and a cancel during the search for the
target wins: the end names no target. A source page lands what it carried
only when `target` is empty, so it never lands what another window took. The
page's own `CancelCarry` sends no end. `Carry` returns false when Go
cannot follow (Windows, macOS, a touch drag, a button already up), and the
item stays in its window. It refuses another owner (`Denied`), a tab drag or
another carry in progress, a quit and the source window's close (`ErrBusy`),
and a payload that is not JSON or is larger than 256 KiB (`ErrTransfer`). The
payload is passed on untouched and never logged or stored.
