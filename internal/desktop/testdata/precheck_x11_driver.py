import ctypes as C, os, pathlib, re, sys, time, json, subprocess
out=pathlib.Path(sys.argv[1])
x=C.CDLL("libX11.so.6"); xt=C.CDLL("libXtst.so.6")
x.XOpenDisplay.argtypes=[C.c_char_p]; x.XOpenDisplay.restype=C.c_void_p
d=x.XOpenDisplay(None)
if not d: raise RuntimeError("display unavailable")
x.XSetInputFocus.argtypes=[C.c_void_p,C.c_ulong,C.c_int,C.c_ulong]
x.XFlush.argtypes=[C.c_void_p]
x.XKeysymToKeycode.argtypes=[C.c_void_p,C.c_ulong]; x.XKeysymToKeycode.restype=C.c_ubyte
xt.XTestFakeMotionEvent.argtypes=[C.c_void_p,C.c_int,C.c_int,C.c_int,C.c_ulong]
xt.XTestFakeButtonEvent.argtypes=[C.c_void_p,C.c_uint,C.c_int,C.c_ulong]
xt.XTestFakeKeyEvent.argtypes=[C.c_void_p,C.c_uint,C.c_int,C.c_ulong]
deadline=time.monotonic()+15
while time.monotonic()<deadline:
    p=subprocess.run(["xwininfo","-name","Cozy Farm Precheck QA"],capture_output=True,text=True)
    if p.returncode==0:
        win=int(re.search(r"Window id: (0x[0-9a-f]+)",p.stdout).group(1),16)
        ox=int(re.search(r"Absolute upper-left X:\s+(-?\d+)",p.stdout).group(1))
        oy=int(re.search(r"Absolute upper-left Y:\s+(-?\d+)",p.stdout).group(1))
        x.XSetInputFocus(d,win,1,0); x.XFlush(d)
        if (out/"ready.json").exists(): break
    time.sleep(.05)
else: raise RuntimeError("native ready not reached")
q=json.loads((out/"ready.json").read_text())
xt.XTestFakeMotionEvent(d,-1,ox+q["X"],oy+q["Y"],0); x.XFlush(d); time.sleep(.05)
xt.XTestFakeButtonEvent(d,1,1,0); x.XFlush(d); time.sleep(.12)
xt.XTestFakeButtonEvent(d,1,0,0); x.XFlush(d)
for _ in range(100):
    if (out/"clicked").exists(): break
    time.sleep(.025)
else: raise RuntimeError("click not observed")
k=x.XKeysymToKeycode(d,ord(q["Key"]))
xt.XTestFakeKeyEvent(d,k,1,0); x.XFlush(d); time.sleep(.4)
xt.XTestFakeKeyEvent(d,k,0,0); x.XFlush(d)
print("OS click and movement key delivered")
