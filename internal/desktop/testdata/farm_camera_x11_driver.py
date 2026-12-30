"""Move the real OS cursor to the renderer's four corners and two odd-origin cell centers."""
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
xt.XTestFakeMotionEvent.argtypes=[C.c_void_p,C.c_int,C.c_int,C.c_int,C.c_ulong]

def wait(name):
    deadline=time.monotonic()+12
    while time.monotonic()<deadline:
        p=out/name
        if p.exists() and p.stat().st_size: return p
        time.sleep(.025)
    raise RuntimeError(f"{name} not observed")

deadline=time.monotonic()+12
while time.monotonic()<deadline:
    p=subprocess.run(["xwininfo","-name","Cozy Farm Camera Edge QA"],capture_output=True,text=True)
    if p.returncode==0:
        win=int(re.search(r"Window id: (0x[0-9a-f]+)",p.stdout).group(1),16)
        ox=int(re.search(r"Absolute upper-left X:\s+(-?\d+)",p.stdout).group(1))
        oy=int(re.search(r"Absolute upper-left Y:\s+(-?\d+)",p.stdout).group(1))
        width=int(re.search(r"Width:\s+(\d+)",p.stdout).group(1))
        height=int(re.search(r"Height:\s+(\d+)",p.stdout).group(1))
        x.XSetInputFocus(d,win,1,0); x.XFlush(d)
        break
    time.sleep(.05)
else: raise RuntimeError("native window unavailable")
scale=min(width/1280,height/720)
for n in range(6):
    mx,my=map(int,wait(f"phase-{n}").read_text().split())
    px=round(ox+(width-1280*scale)/2+mx*scale)
    py=round(oy+(height-720*scale)/2+my*scale)
    xt.XTestFakeMotionEvent(d,-1,px,py,0);x.XFlush(d)
    wait(f"hit-{n}")
print("6 real OS cursor edge hit tests passed")
