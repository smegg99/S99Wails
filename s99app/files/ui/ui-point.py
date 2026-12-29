#!/usr/bin/env python3
# s99app/files/ui/ui-point.py
"""Print where a window's top left corner is on the harness's isolated display."""
import ctypes as c
import sys

x = c.CDLL("libX11.so.6")
x.XOpenDisplay.argtypes = [c.c_char_p]
x.XOpenDisplay.restype = c.c_void_p
x.XDefaultRootWindow.argtypes = [c.c_void_p]
x.XDefaultRootWindow.restype = c.c_ulong
x.XTranslateCoordinates.argtypes = [
    c.c_void_p, c.c_ulong, c.c_ulong, c.c_int, c.c_int,
    c.POINTER(c.c_int), c.POINTER(c.c_int), c.POINTER(c.c_ulong),
]
x.XCloseDisplay.argtypes = [c.c_void_p]
display = x.XOpenDisplay(sys.argv[1].encode())
if not display:
    raise SystemExit("cannot open isolated display")
try:
    px, py, child = c.c_int(), c.c_int(), c.c_ulong()
    if not x.XTranslateCoordinates(
        display, int(sys.argv[2]), x.XDefaultRootWindow(display), 0, 0,
        c.byref(px), c.byref(py), c.byref(child),
    ):
        raise SystemExit("cannot translate isolated window")
    print(px.value, py.value)
finally:
    x.XCloseDisplay(display)
