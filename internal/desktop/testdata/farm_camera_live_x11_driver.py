"""Drive a real V1/V2 farm forward, stop, reverse and stop."""
import ctypes as C
import pathlib
import re
import subprocess
import sys
import time

out=pathlib.Path(sys.argv[1])
x=C.CDLL("libX11.so.6")
xt=C.CDLL("libXtst.so.6")
x.XOpenDisplay.argtypes=[C.c_char_p];x.XOpenDisplay.restype=C.c_void_p
d=x.XOpenDisplay(None)
if not d: raise RuntimeError("display unavailable")
x.XSetInputFocus.argtypes=[C.c_void_p,C.c_ulong,C.c_int,C.c_ulong]
x.XFlush.argtypes=[C.c_void_p]
x.XDefaultRootWindow.argtypes=[C.c_void_p];x.XDefaultRootWindow.restype=C.c_ulong
x.XKeysymToKeycode.argtypes=[C.c_void_p,C.c_ulong];x.XKeysymToKeycode.restype=C.c_ubyte
xt.XTestFakeKeyEvent.argtypes=[C.c_void_p,C.c_uint,C.c_int,C.c_ulong]

def wait_file(name):
    p=out/name
    deadline=time.monotonic()+10
    while time.monotonic()<deadline:
        if p.exists() and p.stat().st_size: return p.read_text()
        time.sleep(.02)
    raise RuntimeError(f"{name} not observed")

def wait(n): return wait_file(f"phase-{n}")

def key(c,pressed):
    xt.XTestFakeKeyEvent(d,x.XKeysymToKeycode(d,ord(c)),int(pressed),0);x.XFlush(d)

deadline=time.monotonic()+12
while time.monotonic()<deadline:
    p=subprocess.run(["xwininfo","-name","Cozy Farm Live Camera QA"],capture_output=True,text=True)
    if p.returncode==0:
        win=int(re.search(r"Window id: (0x[0-9a-f]+)",p.stdout).group(1),16)
        x.XSetInputFocus(d,win,1,0);x.XFlush(d)
        break
    time.sleep(.05)
else: raise RuntimeError("native window unavailable")
forward,back=wait(1).split()
key(forward,True)
try: wait(2)
finally: key(forward,False)
wait(3)
x.XSetInputFocus(d,x.XDefaultRootWindow(d),1,0);x.XFlush(d)
wait_file("focus-lost")
x.XSetInputFocus(d,win,1,0);x.XFlush(d)
wait_file("focus-returned")
key(back,True)
try: wait(4)
finally: key(back,False)
print("Real OS movement + reverse input delivered")
