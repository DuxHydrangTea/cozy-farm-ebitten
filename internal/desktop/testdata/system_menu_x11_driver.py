"""Drive the actual game window with OS keyboard/mouse events."""
import ctypes as C
import pathlib
import re
import subprocess
import sys
import time

out=pathlib.Path(sys.argv[1])
x=C.CDLL("libX11.so.6")
xt=C.CDLL("libXtst.so.6")
x.XOpenDisplay.argtypes=[C.c_char_p]; x.XOpenDisplay.restype=C.c_void_p
d=x.XOpenDisplay(None)
if not d: raise RuntimeError("display unavailable")
x.XSetInputFocus.argtypes=[C.c_void_p,C.c_ulong,C.c_int,C.c_ulong]
x.XFlush.argtypes=[C.c_void_p]
x.XDefaultRootWindow.argtypes=[C.c_void_p]; x.XDefaultRootWindow.restype=C.c_ulong
x.XKeysymToKeycode.argtypes=[C.c_void_p,C.c_ulong]; x.XKeysymToKeycode.restype=C.c_ubyte
xt.XTestFakeMotionEvent.argtypes=[C.c_void_p,C.c_int,C.c_int,C.c_int,C.c_ulong]
xt.XTestFakeButtonEvent.argtypes=[C.c_void_p,C.c_uint,C.c_int,C.c_ulong]
xt.XTestFakeKeyEvent.argtypes=[C.c_void_p,C.c_uint,C.c_int,C.c_ulong]

def wait_file(name):
    deadline=time.monotonic()+8
    while time.monotonic()<deadline:
        if (out/name).exists(): return
        time.sleep(.03)
    raise RuntimeError(f"{name} not observed")

def wait(n):
    wait_file(f"phase-{n}")

deadline=time.monotonic()+12
while time.monotonic()<deadline:
    p=subprocess.run(["xwininfo","-name","Cozy Farm System Menu QA"],capture_output=True,text=True)
    if p.returncode==0:
        win=int(re.search(r"Window id: (0x[0-9a-f]+)",p.stdout).group(1),16)
        ox=int(re.search(r"Absolute upper-left X:\s+(-?\d+)",p.stdout).group(1))
        oy=int(re.search(r"Absolute upper-left Y:\s+(-?\d+)",p.stdout).group(1))
        width=int(re.search(r"Width:\s+(\d+)",p.stdout).group(1))
        height=int(re.search(r"Height:\s+(\d+)",p.stdout).group(1))
        x.XSetInputFocus(d,win,1,0); x.XFlush(d)
        if (out/"phase-1").exists(): break
    time.sleep(.05)
else: raise RuntimeError("native ready not reached")

scale=min(width/1280,height/720)
def key(sym,down):
    xt.XTestFakeKeyEvent(d,x.XKeysymToKeycode(d,sym),int(down),0); x.XFlush(d)
def tap(sym):
    key(sym,True); time.sleep(.16); key(sym,False);time.sleep(.18)
def click(mx,my):
    px=round(ox+(width-1280*scale)/2+mx*scale)
    py=round(oy+(height-720*scale)/2+my*scale)
    xt.XTestFakeMotionEvent(d,-1,px,py,0);x.XFlush(d);time.sleep(.05)
    xt.XTestFakeButtonEvent(d,1,1,0);x.XFlush(d);time.sleep(.25)
    xt.XTestFakeButtonEvent(d,1,0,0);x.XFlush(d);time.sleep(.3)
escape=0xff1b
tap(escape);wait(2)
tap(escape);wait(3)
key(ord("d"),True)
try:
    tap(ord("e"))
    tap(0xffc3) # F6
    click(1000,520)
    tap(escape);wait(4)
    time.sleep(.25)
finally:
    key(ord("d"),False)
wait(5)
tap(escape);wait(6)
click(780,415);wait(7)
tap(0xff09) # Tab selects Logout
wait_file("focus-selected")
x.XSetInputFocus(d,x.XDefaultRootWindow(d),1,0); x.XFlush(d)
wait_file("focus-lost")
x.XSetInputFocus(d,win,1,0); x.XFlush(d)
wait_file("focus-returned")
tap(0xff0d) # After focus interruption, default must be Back
wait_file("safe-back")
click(780,415)
(out/"confirm-ready").write_text("ready")
wait(8)
click(780,415)
print("Actual Esc/modal/held input/focus-loss/refocus/explicit confirm delivered")
