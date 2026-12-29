#!/usr/bin/env python3
# s99app/files/ui/ui-close.py
"""Send WM_DELETE_WINDOW to a window on the harness's isolated display, which has no window manager."""
import ctypes as c
import os
import sys


class Client(c.Structure):
    _fields_ = [("type", c.c_int), ("serial", c.c_ulong), ("send_event", c.c_int),
                ("display", c.c_void_p), ("window", c.c_ulong),
                ("message_type", c.c_ulong), ("format", c.c_int),
                ("data", c.c_long * 5)]


class Event(c.Union):
    _fields_ = [("client", Client), ("pad", c.c_long * 24)]


if len(sys.argv) != 3 or not sys.argv[1].startswith(":"):
    raise SystemExit("usage: ui-close.py ISOLATED_DISPLAY WINDOW_ID")
lib = c.CDLL("libX11.so.6")
lib.XOpenDisplay.argtypes = [c.c_char_p]
lib.XOpenDisplay.restype = c.c_void_p
lib.XInternAtom.argtypes = [c.c_void_p, c.c_char_p, c.c_int]
lib.XInternAtom.restype = c.c_ulong
lib.XSendEvent.argtypes = [c.c_void_p, c.c_ulong, c.c_int, c.c_long, c.POINTER(Event)]
lib.XSync.argtypes = [c.c_void_p, c.c_int]
lib.XCloseDisplay.argtypes = [c.c_void_p]
display = lib.XOpenDisplay(os.fsencode(sys.argv[1]))
if not display:
    raise SystemExit("cannot open isolated display")
try:
    event = Event()
    event.client.type = 33  # ClientMessage
    event.client.display = display
    event.client.window = int(sys.argv[2])
    event.client.message_type = lib.XInternAtom(display, b"WM_PROTOCOLS", 0)
    event.client.format = 32
    event.client.data[0] = lib.XInternAtom(display, b"WM_DELETE_WINDOW", 0)
    if not lib.XSendEvent(display, event.client.window, 0, 0, c.byref(event)):
        raise SystemExit("close request failed")
    lib.XSync(display, 0)
finally:
    lib.XCloseDisplay(display)
