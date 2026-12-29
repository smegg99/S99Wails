#!/usr/bin/env bash
# s99app/files/ui/ui-check.sh
# Drives the built binary on an isolated Xvfb display, runs one scenario and captures the window.
set -euo pipefail

usage() {
    cat <<'EOF'
Usage: s99app ui-check --name NAME --address URL [options]

  --name NAME        basename for tests/data/NAME.png and tests/data/NAME.log
  --address URL      address to type and submit; @stub means the stub's own URL.
                     Optional with --steps, for a scenario that wants the
                     window as it opens rather than one already connected.
  --stub 'FLAGS'     run app.cue's windowTest stub with FLAGS and resolve @stub to it
  --stub-binary PATH run this stub build instead of building it,
                     so a run is not disturbed by edits to its source
  --overtake URL     submit this address too, before the first probe can answer
  --disconnect       activate the disconnect control after connecting
  --config-dir DIR   XDG_CONFIG_HOME for the run, so a scenario can start from
                     saved preferences or a remembered server. Default: a fresh
                     empty one, which is what a first run looks like.
  --data-dir DIR     XDG_DATA_HOME for the run, so a second run finds what the
                     first left on this machine, such as a project's unsaved
                     edits. Default: a fresh empty one.
  --home DIR         HOME for the app, so a file dialog opens among the files
                     a scenario put there and never lists the real home.
                     Default: a fresh empty home inside this run.
  --steps FILE       drive the window through a script, one step per line:
                       type TEXT     type it into whatever has focus
                       typeenv NAME  type $NAME, so a secret stays in the
                                     environment and never reaches this file
                       key KEYS      xdotool key, such as Tab or Return
                       click X Y     click at X,Y inside the window, to reach a
                                     control the keyboard has no short way to.
                                     Tab moves focus normally once something in
                                     the page has it.
                       dclick X Y    a double click there
                       cclick X Y    a click with Ctrl held
                       sclick X Y    a click with Shift held
                       mclick X Y    the same with the middle button
                       rclick X Y    the same with the right button
                       move X Y      put the pointer there, for a hover state
                       title         print the window's title
                       icon          print the sizes of the window's icon
                                     (_NET_WM_ICON), or none; needs xprop
                       window REGEX  wait for a window titled REGEX, such as
                                     the file dialog Import opens over the
                                     app, and aim every later step at it
                       window main   aim the steps at the app's window again
                       window #N     N-th visible window of this app, by creation
                       close         request native close of the selected window
                       again [alias] launch the same binary on this app's own bus;
                                     expect it to exit, also through directory aliases
                       quitcheck     capture, close main and assert the app exits;
                                     requires close-to-tray off; must be last
                       position X Y  move the selected window on our display
                       rootshot NAME capture the entire isolated display
                       memory        report summed PSS for our app process group
                       wheel X Y N   N wheel notches over X,Y; negative is up
                       drag X1 Y1 X2 Y2  press, travel and release the left button
                       press X Y     hold the left button down there; move
                                     steps then travel with it held, and shot
                                     steps capture the drag in flight
                       release       let the left button go
                       button N X Y  click mouse button N at X,Y (8 back, 9 forward)
                       heldkey KEYS  like key, without releasing a held button
                                     first (key's --clearmodifiers lets it go)
                       keydown KEY   hold a key, such as ctrl, until keyup
                       keyup KEY     let a held key go
                       scroll N      N wheel notches down over the content
                       stubpause     stop the stub's process group, so the
                                     server stops answering (with --stub)
                       stubresume    let the stub answer again
                       stubstop      stop the stub for good, so its address
                                     refuses connections; with --state FILE a
                                     later run starts from what it kept
                       wait SECONDS  let the window settle
                       still [MAX]   wait until the window stops changing (three
                                     like frames in a row), at most MAX seconds
                                     (default 4); for a fixed pause use wait
                       shot NAME     capture tests/data/NAME.png
                     A file, not an argument, so a password never reaches ps.
  --expect-stub METHOD PATH
                     fail unless the stub was asked for PATH with METHOD, such
                     as GET /api/info. Repeat it for every call the run must make.
  --settle SECONDS   wait after the last submission (default 4)
  --window WxH       window size to capture (default 1280x820)
  --screen WxH       Xvfb screen size (default 1400x1000)
  --monitors 1|2     split the isolated screen into one or two monitors
  --xwayland         run a nested KWin/XWayland session on the isolated display
  --measure-paint    sample the first non-flat main-window paint after launch;
                     reports an upper bound including screenshot overhead
  --binary PATH      the app to run (default bin/<name>), such as the
                     devauth build for a screen past the way in
  --session-dir DIR  copy sessions saved by an earlier isolated run into this
                     run's runtime directory. Use --config-dir for that run's
                     preferences. Never supply the real desktop's state.
  --keep-session DIR after the run, copy the run's own sessions to DIR (0700),
                     for reuse with --session-dir. DIR must not already exist.
EOF
}

here=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
binary="$PWD/bin/$APP"
out_dir="$PWD/tests/data"

name=''
address=''
stub_flags=''
stub_binary=''
want_stub=0
overtake=''
disconnect=0
steps=''
config_dir=''
data_dir=''
home_dir=''
expect_stub=()
settle=4
window_size=1280x820
screen_size=1400x1000
monitors=1
xwayland=0
measure_paint=0
session_dir=''
keep_session=''

while [ "$#" -gt 0 ]; do
    case "$1" in
    --name)
        name=$2; shift 2
        ;;
    --address)
        address=$2; shift 2
        ;;
    --stub)
        stub_flags=$2
        want_stub=1; shift 2
        ;;
    --overtake)
        overtake=$2; shift 2
        ;;
    --disconnect)
        disconnect=1; shift
        ;;
    --steps)
        steps=$2; shift 2
        ;;
    --measure-paint)
        measure_paint=1; shift
        ;;
    --config-dir)
        config_dir=$2; shift 2
        ;;
    --data-dir)
        data_dir=$2; shift 2
        ;;
    --home)
        home_dir=$2; shift 2
        ;;
    --expect-stub)
        [ "$#" -ge 3 ] || {
            echo "ERR: --expect-stub needs a METHOD and a PATH" >&2; exit 2
        }
        expect_stub+=("$2 $3"); shift 3
        ;;
    --settle)
        settle=$2; shift 2
        ;;
    --window)
        window_size=$2; shift 2
        ;;
    --screen)
        screen_size=$2; shift 2
        ;;
    --monitors)
        monitors=$2; shift 2
        ;;
    --xwayland)
        xwayland=1; shift
        ;;
    --binary)
        binary=$2; shift 2
        ;;
    --stub-binary)
        stub_binary=$2; shift 2
        ;;
    --session-dir)
        session_dir=$2; shift 2
        ;;
    --keep-session)
        keep_session=$2; shift 2
        ;;
    --help)
        usage; exit 0
        ;;
    *)
        echo "ERR: unknown option: $1" >&2
        usage >&2; exit 2
        ;;
    esac
done
[ -n "$name" ] || {
    echo "ERR: --name is required" >&2; exit 2
}
[ -n "$address" ] || [ -n "$steps" ] || {
    echo "ERR: --address or --steps is required" >&2; exit 2
}
[ -z "$steps" ] || [ -r "$steps" ] || {
    echo "ERR: cannot read $steps" >&2; exit 2
}
[ -z "$home_dir" ] || [ -d "$home_dir" ] || {
    echo "ERR: no directory at $home_dir" >&2; exit 2
}
[ -z "$session_dir" ] || [ -d "$session_dir" ] || {
    echo "ERR: no isolated session directory at $session_dir" >&2; exit 2
}
if [ -n "$keep_session" ] && { [ -e "$keep_session" ] || [ -L "$keep_session" ]; }; then
    echo "ERR: --keep-session destination already exists: $keep_session" >&2; exit 2
fi
[ "${#expect_stub[@]}" -eq 0 ] || [ "$want_stub" -eq 1 ] || {
    echo "ERR: --expect-stub needs --stub" >&2; exit 2
}

[[ "$monitors" =~ ^[12]$ ]] || {
    echo "ERR: --monitors must be 1 or 2" >&2; exit 2
}
needed="Xvfb xdotool import identify setsid dbus-run-session pgrep ps"
[ "$want_stub" -eq 0 ] || needed="$needed go"
[ "$monitors" -eq 1 ] || needed="$needed xrandr"
[ "$xwayland" -eq 0 ] || needed="$needed kwin_wayland Xwayland"
for command_name in $needed; do
    command -v "$command_name" >/dev/null 2>&1 || {
        echo "ERR: missing command: $command_name" >&2; exit 127
    }
done
[ -x "$binary" ] || {
    echo "ERR: no binary at $binary, build the app first" >&2; exit 1
}

capture="$out_dir/$name.png"
app_log="$out_dir/$name.log"
stub_log="$out_dir/$name-stub.log"

mkdir -p -- "$out_dir"
# Set before the temporary directory exists, so every later exit removes it and its tokens.
run_dir=''
app_pid=''
app_pgid=''
quit_checked=0
xvfb_pid=''
compositor_pgid=''
stub_pid=''
stub_pgid=''

stop_group() {
    local pgid=$1
    kill -TERM -- "-$pgid" 2>/dev/null || true
    for _ in $(seq 1 50); do
        pgrep -g "$pgid" >/dev/null 2>&1 || return 0
        sleep 0.1
    done
    kill -KILL -- "-$pgid" 2>/dev/null || true
}

stop_pid() {
    local pid=$1
    kill -TERM "$pid" 2>/dev/null || true
    for _ in $(seq 1 30); do
        kill -0 "$pid" 2>/dev/null || return 0
        sleep 0.1
    done
    kill -KILL "$pid" 2>/dev/null || true
}

cleanup() {
    local status=$?
    if [ -n "$app_pgid" ]; then
        stop_group "$app_pgid"
    elif [ -n "$app_pid" ]; then
        stop_pid "$app_pid"
    fi
    if [ -n "$stub_pgid" ]; then
        # A paused stub takes its TERM only once it runs again.
        kill -CONT -- "-$stub_pgid" 2>/dev/null || true
        stop_group "$stub_pgid"
    elif [ -n "$stub_pid" ]; then
        stop_pid "$stub_pid"
    fi
    [ -n "$compositor_pgid" ] && stop_group "$compositor_pgid"
    [ -n "$xvfb_pid" ] && stop_pid "$xvfb_pid"
    if [ -n "$keep_session" ] && [ -n "$run_dir" ] && compgen -G "$run_dir/runtime/$APP*" >/dev/null; then
        if mkdir -m 700 -- "$keep_session" && cp -a -- "$run_dir/runtime/$APP"* "$keep_session/"; then
            echo "OK: sessions kept in $keep_session"
        else
            echo "ERR: could not keep sessions in $keep_session" >&2
            status=1
        fi
    fi
    if [ -n "$run_dir" ]; then rm -rf -- "$run_dir" || status=1; fi
    exit "$status"
}
trap cleanup EXIT

run_dir=$(mktemp -d)
runtime_dir="$run_dir/runtime"
home_dir=${home_dir:-$run_dir/home}
mkdir -p -- "$runtime_dir" "$home_dir"
chmod 700 -- "$runtime_dir"
if [ -n "$session_dir" ]; then
    cp -a -- "$session_dir"/. "$runtime_dir/"
    echo "OK: isolated session copied from $session_dir"
fi

# Waits until a setsid child leads its own group, so cleanup never signals another one.
own_group() {
    local pid=$1 pgid sid
    for _ in $(seq 1 30); do
        pgid=$(ps -o pgid= -p "$pid" 2>/dev/null | tr -d '[:space:]' || true)
        sid=$(ps -o sid= -p "$pid" 2>/dev/null | tr -d '[:space:]' || true)
        if [ "$pgid" = "$pid" ] && [ "$sid" = "$pid" ]; then
            echo "$pgid"
            return 0
        fi
        sleep 0.1
    done
    return 1
}

stub_address=''
if [ "$want_stub" -eq 1 ]; then
    # Built, because the wrapper of go run would hide the real process.
    : >"$stub_log"
    if [ -n "$stub_binary" ]; then
        cp "$stub_binary" "$run_dir/stubserver"
    else
        go build -o "$run_dir/stubserver" "$APP_STUB"
    fi
    # shellcheck disable=SC2086
    setsid "$run_dir/stubserver" --addr 127.0.0.1:0 $stub_flags >"$stub_log" 2>&1 &
    stub_pid=$!
    stub_pgid=$(own_group "$stub_pid" || true)
    for _ in $(seq 1 600); do
        stub_address=$(sed -n 's/^url //p' "$stub_log" | head -n 1)
        [ -n "$stub_address" ] && break
        kill -0 "$stub_pid" 2>/dev/null || {
            echo "ERR: stub server exited"
            cat "$stub_log"; exit 1
        }
        sleep 0.1
    done
    [ -n "$stub_address" ] || {
        echo "ERR: stub server never reported a port"
        cat "$stub_log"; exit 1
    }
    echo "OK: stub=$stub_address"
fi

resolve() {
    case "$1" in
    @stub)
        [ -n "$stub_address" ] || {
            echo "ERR: @stub used without --stub" >&2; exit 2
        }
        echo "$stub_address"
        ;;
    *) echo "$1" ;;
    esac
}
[ -z "$address" ] || address=$(resolve "$address")
[ -n "$overtake" ] && overtake=$(resolve "$overtake")

exec 3>"$run_dir/displayfd"
Xvfb -noreset -displayfd 3 -screen 0 "${screen_size}x24" -nolisten tcp >"$run_dir/xvfb.log" 2>&1 &
xvfb_pid=$!
exec 3>&-
display_number=''
for _ in $(seq 1 200); do
    display_number=$(tr -d '\n' <"$run_dir/displayfd" 2>/dev/null || true)
    [ -n "$display_number" ] && break
    kill -0 "$xvfb_pid" 2>/dev/null || {
        echo "ERR: Xvfb exited"
        cat "$run_dir/xvfb.log"; exit 1
    }
    sleep 0.1
done
[ -n "$display_number" ] || {
    echo "ERR: Xvfb never reported a display"; exit 1
}
display=":$display_number"
echo "OK: DISPLAY=$display"
input_display=$display
if [ "$xwayland" -eq 1 ]; then
    cat >"$run_dir/xwayland-ready" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$DISPLAY" >"$XDG_RUNTIME_DIR/test-display"
printf '%s\n' "${XAUTHORITY:-}" >"$XDG_RUNTIME_DIR/test-authority"
touch "$XDG_RUNTIME_DIR/test-ready"
exec sleep infinity
EOF
    chmod +x "$run_dir/xwayland-ready"
    setsid env -u WAYLAND_DISPLAY -u DBUS_SESSION_BUS_ADDRESS \
        DISPLAY="$display" XDG_RUNTIME_DIR="$runtime_dir" \
        XDG_CONFIG_HOME="$run_dir/compositor-config" XDG_CACHE_HOME="$run_dir/compositor-cache" \
        XDG_DATA_HOME="$run_dir/compositor-data" QT_QPA_PLATFORM=xcb \
        dbus-run-session -- kwin_wayland --x11-display "$display" --xwayland \
        --width "${screen_size%x*}" --height "${screen_size#*x}" \
        --no-lockscreen --no-global-shortcuts --no-kactivities \
        --exit-with-session "$run_dir/xwayland-ready" >"$out_dir/$name-compositor.log" 2>&1 &
    compositor_pid=$!
    compositor_pgid=$(own_group "$compositor_pid")
    for _ in $(seq 1 200); do
        [ -f "$runtime_dir/test-ready" ] && break
        kill -0 "$compositor_pid" 2>/dev/null || break
        sleep 0.1
    done
    [ -f "$runtime_dir/test-ready" ] || {
        echo 'ERR: isolated XWayland did not start'; exit 1
    }
    output_window=$(DISPLAY="$display" xdotool search --onlyvisible --name '' | tail -n 1)
    DISPLAY="$display" xdotool windowfocus "$output_window"
    display=$(<"$runtime_dir/test-display")
    XAUTHORITY=$(<"$runtime_dir/test-authority")
    export XAUTHORITY
    echo "OK: XWayland DISPLAY=$display compositor_pgid=$compositor_pgid"
fi
if [ "$monitors" -eq 2 ]; then
    screen_width=${screen_size%x*}
    screen_height=${screen_size#*x}
    half=$((screen_width / 2))
    DISPLAY="$display" xrandr --setmonitor LEFT "${half}/300x${screen_height}/250+0+0" screen
    DISPLAY="$display" xrandr --setmonitor RIGHT "$((screen_width - half))/300x${screen_height}/250+${half}+0" none
    DISPLAY="$display" xrandr --listmonitors
fi

: >"$app_log"
paint_start_ns=$(date +%s%N)
setsid env -u WAYLAND_DISPLAY -u XDG_SESSION_TYPE -u DBUS_SESSION_BUS_ADDRESS \
    DISPLAY="$display" XDG_RUNTIME_DIR="$runtime_dir" GDK_BACKEND=x11 HOME="$home_dir" \
    XDG_CONFIG_HOME="${config_dir:-$run_dir/config}" XDG_CACHE_HOME="$run_dir/cache" XDG_DATA_HOME="${data_dir:-$run_dir/data}" \
    dbus-run-session -- "$binary" >"$app_log" 2>&1 &
app_pid=$!
app_pgid=$(own_group "$app_pid" || true)
echo "OK: app_pid=$app_pid app_pgid=${app_pgid:-unverified}"

window_id=''
for _ in $(seq 1 300); do
    window_id=$(DISPLAY="$display" xdotool search --onlyvisible --name "^$APP_TITLE$" 2>/dev/null | tail -n 1 || true)
    if [ -n "$window_id" ] && DISPLAY="$display" xdotool getwindowgeometry "$window_id" >/dev/null 2>&1; then
        break
    fi
    window_id=''
    kill -0 "$app_pid" 2>/dev/null || {
        echo "ERR: the app exited before its window appeared"
        tail -20 "$app_log"; exit 1
    }
    sleep 0.1
done
[ -n "$window_id" ] || {
    echo "ERR: no window matched ^$APP_TITLE$"
    tail -20 "$app_log"; exit 1
}
echo "OK: window_id=$window_id"
# Steps aim at window_id; a window step moves it to a dialog and back.
main_window_id=$window_id
native_pid=$(DISPLAY="$display" xdotool getwindowpid "$main_window_id")
if [ "$measure_paint" -eq 1 ]; then
    painted=0
    for _ in $(seq 1 50); do
        DISPLAY="$display" import -window "$window_id" "$run_dir/first-paint.png"
        paint_colours=$(identify -format '%k' "$run_dir/first-paint.png")
        if [ "$paint_colours" -gt 16 ]; then
            paint_end_ns=$(date +%s%N)
            echo "OK: first_nonflat_paint_upper_ms=$(((paint_end_ns - paint_start_ns) / 1000000))"
            painted=1
            break
        fi
        sleep 0.05
    done
    [ "$painted" -eq 1 ] || {
        echo 'ERR: no non-flat first paint observed'; exit 1
    }
fi

DISPLAY="$display" xdotool windowmove "$window_id" 0 0
DISPLAY="$display" xdotool windowsize "$window_id" "${window_size%x*}" "${window_size#*x}"
sleep 3
DISPLAY="$display" xdotool windowfocus "$window_id"
sleep 0.5

# Feed the outer X server so nested KWin receives real seat input, not XWayland XTEST emulation.
move_pointer() {
    local x=$1 y=$2
    shift 2
    if [ "$xwayland" -eq 0 ]; then
        DISPLAY="$display" xdotool mousemove --window "$window_id" -- "$x" "$y" "$@"
    else
        local origin_x origin_y
        read -r origin_x origin_y < <(python3 "$here/ui-point.py" "$display" "$window_id")
        DISPLAY="$input_display" xdotool mousemove --window "$output_window" -- "$((origin_x + x))" "$((origin_y + y))" "$@"
    fi
}

submit() {
    DISPLAY="$input_display" xdotool key --clearmodifiers ctrl+a
    DISPLAY="$input_display" xdotool type --delay 40 "$1"
    DISPLAY="$input_display" xdotool key Return
}

[ -z "$address" ] || submit "$address"
if [ -n "$overtake" ]; then
    # No settle: the first probe must still be in flight.
    submit "$overtake"
fi
sleep "$settle"

if [ "$disconnect" -eq 1 ]; then
    # Three tabs from the first sign-in field reach the back control in a password flow; others need --steps.
    DISPLAY="$input_display" xdotool key --clearmodifiers Tab Tab Tab
    sleep 0.3
    DISPLAY="$input_display" xdotool key --clearmodifiers Return
    sleep 2
fi

if [ -n "$steps" ]; then
    while IFS= read -r step || [ -n "$step" ]; do
        verb=${step%% *}
        rest=${step#* }
        read -r -a words <<<"$rest"
        case "$verb" in
        '' | '#'*) ;;
        type) DISPLAY="$input_display" xdotool type --delay 40 -- "$rest" ;;
        typeenv) DISPLAY="$input_display" xdotool type --delay 40 -- "${!rest:-}" ;;
        key) DISPLAY="$input_display" xdotool key --clearmodifiers -- "${words[@]}" ;;
        click) move_pointer "${words[0]}" "${words[1]}" click --delay 60 1 ;;
        dclick) move_pointer "${words[0]}" "${words[1]}" click --repeat 2 --delay 80 1 ;;
        cclick) move_pointer "${words[0]}" "${words[1]}" keydown ctrl click --delay 60 1 keyup ctrl ;;
        sclick) move_pointer "${words[0]}" "${words[1]}" keydown shift click --delay 60 1 keyup shift ;;
        mclick) move_pointer "${words[0]}" "${words[1]}" click --delay 60 2 ;;
        rclick) move_pointer "${words[0]}" "${words[1]}" click --delay 60 3 ;;
        move) move_pointer "${words[0]}" "${words[1]}" ;;
        wheel)
            read -r x y n <<<"$rest"
            button=5
            if [ "$n" -lt 0 ]; then
                button=4
                n=$((-n))
            fi
            move_pointer "$x" "$y" click --repeat "$n" --delay 60 "$button"
            ;;
        drag)
            # Travels in steps, so the page sees dragover.
            read -r x1 y1 x2 y2 <<<"$rest"
            move_pointer "$x1" "$y1" mousedown 1
            sleep 0.15
            for i in $(seq 1 24); do
                move_pointer \
                    $((x1 + (x2 - x1) * i / 24)) $((y1 + (y2 - y1) * i / 24))
                sleep 0.05
            done
            sleep 0.3
            DISPLAY="$input_display" xdotool mouseup 1
            ;;
        press) move_pointer "${words[0]}" "${words[1]}" mousedown 1 ;;
        release) DISPLAY="$input_display" xdotool mouseup 1 ;;
        button)
            read -r n x y <<<"$rest"
            move_pointer "$x" "$y" click "$n"
            ;;
        heldkey) DISPLAY="$input_display" xdotool key -- "${words[@]}" ;;
        keydown) DISPLAY="$input_display" xdotool keydown -- "${words[@]}" ;;
        keyup) DISPLAY="$input_display" xdotool keyup -- "${words[@]}" ;;
        scroll)
            move_pointer \
                $((${window_size%x*} / 2)) $((${window_size#*x} / 2)) \
                click --repeat "$rest" --delay 60 5
            ;;
        stubpause | stubresume)
            [ -n "$stub_pgid" ] || {
                echo "ERR: $verb needs --stub"; exit 1
            }
            kill "-$([ "$verb" = stubpause ] && echo STOP || echo CONT)" -- "-$stub_pgid"
            ;;
        stubstop)
            [ -n "$stub_pgid" ] || {
                echo "ERR: $verb needs --stub"; exit 1
            }
            stop_group "$stub_pgid"
            stub_pgid=''
            stub_pid=''
            ;;
        wait) sleep "$rest" ;;
        still)
            [ "$rest" != "$step" ] || rest=4
            still_end=$(($(date +%s%3N) + $(awk -v s="$rest" 'BEGIN { printf "%d", s * 1000 }')))
            still_last='' still_same=0
            sleep 0.2
            while :; do
                still_now=$(DISPLAY="$display" import -window "$window_id" rgb:- 2>/dev/null | md5sum)
                if [ "$still_now" = "$still_last" ]; then
                    still_same=$((still_same + 1))
                else
                    still_same=0 still_last=$still_now
                fi
                [ "$still_same" -lt 2 ] || break
                [ "$(date +%s%3N)" -lt "$still_end" ] || {
                    echo "OK: still gave up after ${rest}s"; break
                }
                sleep 0.15
            done
            ;;
        title) echo "OK: title=$(DISPLAY="$display" xdotool getwindowname "$window_id")" ;;
        icon)
            # Checked only here: --steps may be a FIFO, which cannot be read ahead.
            command -v xprop >/dev/null 2>&1 || {
                echo "ERR: missing command: xprop (the icon step needs it)" >&2; exit 127
            }
            # _NET_WM_ICON is width, height, then the pixels, repeated per size.
            icon_sizes=$(DISPLAY="$display" xprop -len 4000000 -id "$window_id" -notype 32c _NET_WM_ICON 2>/dev/null |
                sed -n 's/^_NET_WM_ICON = //p' | tr -d ' ' | tr ',' '\n' |
                awk 'BEGIN { at = 1 } NR == at { w = $1 } NR == at + 1 { printf "%sx%s ", w, $1; at = NR + 1 + w * $1 }' || true)
            icon_sizes=${icon_sizes% }
            echo "OK: icon=${icon_sizes:-none}"
            ;;
        window)
            if [ "$rest" = main ]; then
                window_id=$main_window_id
            elif [[ "$rest" =~ ^#([1-9][0-9]*)$ ]]; then
                ordinal=${BASH_REMATCH[1]}
                found=''
                for _ in $(seq 1 100); do
                    found=$(DISPLAY="$display" xdotool search --onlyvisible --pid "$native_pid" 2>/dev/null | sort -n | sed -n "${ordinal}p" || true)
                    [ -n "$found" ] && break
                    sleep 0.1
                done
                [ -n "$found" ] || {
                    echo "ERR: no app window $rest" >&2; exit 1
                }
                window_id=$found
            else
                found=''
                for _ in $(seq 1 100); do
                    found=$(DISPLAY="$display" xdotool search --onlyvisible --name "$rest" 2>/dev/null | tail -n 1 || true)
                    [ -n "$found" ] && [ "$found" != "$main_window_id" ] && break
                    found=''
                    sleep 0.1
                done
                [ -n "$found" ] || {
                    echo "ERR: no window matched $rest" >&2; exit 1
                }
                window_id=$found
            fi
            DISPLAY="$display" xdotool windowfocus "$window_id" 2>/dev/null || true
            sleep 0.3
            echo "OK: window=$window_id"
            ;;
        close) python3 "$here/ui-close.py" "$display" "$window_id" ;;
        again) python3 "$here/ui-again.py" "$native_pid" "$binary" "${rest:-direct}" ;;
        quitcheck)
            DISPLAY="$display" import -window "$main_window_id" "$capture"
            python3 "$here/ui-close.py" "$display" "$main_window_id"
            for _ in $(seq 1 150); do
                kill -0 "$native_pid" 2>/dev/null || break
                sleep 0.1
            done
            if kill -0 "$native_pid" 2>/dev/null; then
                echo 'ERR: native app did not finish its quit handshake' >&2
                exit 1
            fi
            quit_checked=1
            echo 'PASS: native app exited after its quit handshake'
            ;;
        position) DISPLAY="$display" xdotool windowmove "$window_id" "${words[0]}" "${words[1]}" ;;
        rootshot)
            DISPLAY="$input_display" import -window root "$out_dir/$rest.png"
            echo "OK: capture=$out_dir/$rest.png"
            ;;
        memory)
            python3 - "$app_pgid" <<'PYMEM'
import pathlib, subprocess, sys
pids = subprocess.check_output(["pgrep", "-g", sys.argv[1]], text=True).split()
pss = 0
read = 0
for pid in pids:
    try:
        lines = pathlib.Path(f"/proc/{pid}/smaps_rollup").read_text().splitlines()
    except (FileNotFoundError, ProcessLookupError):
        continue
    pss += sum(int(line.split()[1]) for line in lines if line.startswith("Pss:"))
    read += 1
print(f"OK: app_group_pss_kib={pss} processes={read}")
PYMEM
            ;;
        shot)
            DISPLAY="$display" import -window "$window_id" "$out_dir/$rest.png"
            echo "OK: capture=$out_dir/$rest.png"
            ;;
        *)
            echo "ERR: unknown step: $verb" >&2; exit 2
            ;;
        esac
    done <"$steps"
fi

window_id=$main_window_id
if [ "$quit_checked" -eq 0 ]; then
    DISPLAY="$display" import -window "$window_id" "$capture"
fi
echo "OK: capture=$capture"

failures=0
# No grep -q: it closes the pipe early, which fails under pipefail.
for expected in ${expect_stub[@]+"${expect_stub[@]}"}; do
    method=${expected%% *}
    path=${expected#* }
    if grep -oE 'request method=[A-Z]+ path=[^ ]+$' "$stub_log" | grep -xF -- "request method=$method path=$path" >/dev/null; then
        echo "PASS: the stub server received $method $path"
    else
        echo "FAIL: the stub server never received $method $path, so no binding reached the Go client"
        failures=$((failures + 1))
    fi
done
dimensions=$(identify -format '%wx%h' "$capture")
if [ "$dimensions" != "$window_size" ]; then
    echo "FAIL: capture is $dimensions, expected $window_size"
    failures=$((failures + 1))
else
    echo "PASS: capture is $dimensions"
fi
colours=$(identify -format '%k' "$capture")
if [ "$colours" -le 1 ]; then
    echo "FAIL: the window captured as a single flat colour, so it never painted"
    failures=$((failures + 1))
else
    echo "PASS: the window painted ($colours colours)"
fi

if [ "$failures" -ne 0 ]; then
    echo "--- app log ---"
    tail -30 "$app_log"
    [ "$want_stub" -eq 1 ] && {
        echo "--- stub log ---"
        tail -30 "$stub_log"
    }
    exit 1
fi
echo "OK: $name passed"
