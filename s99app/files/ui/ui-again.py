#!/usr/bin/env python3
# s99app/files/ui/ui-again.py
"""Launch the app a second time in the environment of the harness's own app, and expect it to exit."""
import os
import signal
from pathlib import Path
import subprocess
import sys
import tempfile

pid, binary, alias = sys.argv[1:]
env = dict(item.split(b"=", 1) for item in Path(f"/proc/{pid}/environ").read_bytes().split(b"\0") if b"=" in item)
with tempfile.TemporaryDirectory(prefix="s99app-instance-") as directory:
    if alias == "alias":
        for key in (b"XDG_CONFIG_HOME", b"XDG_DATA_HOME"):
            link = Path(directory) / os.fsdecode(key)
            link.symlink_to(os.fsdecode(env[key]), target_is_directory=True)
            env[key] = os.fsencode(link)
    process = subprocess.Popen([binary], env=env, stdout=subprocess.DEVNULL,
                               stderr=subprocess.DEVNULL, start_new_session=True)
    try:
        code = process.wait(timeout=15)
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait()
        raise SystemExit("second launch did not exit within 15 seconds")
    if code:
        raise SystemExit(f"second launch exited {code}")
print(f"PASS: second launch exited successfully ({alias})")
