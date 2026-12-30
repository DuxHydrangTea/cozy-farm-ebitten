# Drive the real Ebitengine entry point through an isolated X11 display.
import ctypes as C, pathlib, re, subprocess, sys, time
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
class ClientData(C.Union):
    _fields_=[("b",C.c_char*20),("s",C.c_short*10),("l",C.c_long*5)]
class ClientMessage(C.Structure):
    _fields_=[("type",C.c_int),("serial",C.c_ulong),("send_event",C.c_int),
              ("display",C.c_void_p),("window",C.c_ulong),("message_type",C.c_ulong),
              ("format",C.c_int),("data",ClientData)]
class XEvent(C.Union):
    _fields_=[("xclient",ClientMessage),("pad",C.c_long*24)]
x.XInternAtom.argtypes=[C.c_void_p,C.c_char_p,C.c_int]; x.XInternAtom.restype=C.c_ulong
x.XSendEvent.argtypes=[C.c_void_p,C.c_ulong,C.c_int,C.c_long,C.POINTER(XEvent)]; x.XSendEvent.restype=C.c_int

def stage(n,timeout=10):
    deadline=time.monotonic()+timeout
    while time.monotonic()<deadline:
        if (out/"stage").exists() and (out/"stage").read_text().strip()==str(n): return
        time.sleep(.015)
    raise RuntimeError(f"stage {n} unavailable (got {(out/'stage').read_text() if (out/'stage').exists() else 'none'})")
deadline=time.monotonic()+15
while time.monotonic()<deadline:
    p=subprocess.run(["xwininfo","-name","Cozy Farm P4 Offline QA"],capture_output=True,text=True)
    if p.returncode==0:
        win=int(re.search(r"Window id: (0x[0-9a-f]+)",p.stdout).group(1),16)
        grab=lambda k:int(re.search(k+r":\s+(-?\d+)",p.stdout).group(1))
        ox=grab("Absolute upper-left X"); oy=grab("Absolute upper-left Y")
        w=grab("Width");h=grab("Height")
        x.XSetInputFocus(d,win,1,0); x.XFlush(d);break
    time.sleep(.05)
else: raise RuntimeError("native window missing")
def key(sym,down):
    k=x.XKeysymToKeycode(d,sym)
    xt.XTestFakeKeyEvent(d,k,int(down),0);x.XFlush(d)
def tap(sym):
    key(sym,True);time.sleep(.12);key(sym,False)
def click(lx,ly):
    scale=min(w/1280,h/720)
    sx=round(ox+(w-1280*scale)/2+scale*lx)
    sy=round(oy+(h-720*scale)/2+scale*ly)
    xt.XTestFakeMotionEvent(d,-1,sx,sy,0);x.XFlush(d);time.sleep(.07)
    xt.XTestFakeButtonEvent(d,1,1,0);x.XFlush(d);time.sleep(.22)
    xt.XTestFakeButtonEvent(d,1,0,0);x.XFlush(d)
def window_close():
    # Same WM_DELETE_WINDOW ClientMessage sent by a window manager's X.
    event=XEvent()
    event.xclient.type=33
    event.xclient.display=d
    event.xclient.window=win
    event.xclient.message_type=x.XInternAtom(d,b"WM_PROTOCOLS",0)
    event.xclient.format=32
    event.xclient.data.l[0]=x.XInternAtom(d,b"WM_DELETE_WINDOW",0)
    if not x.XSendEvent(d,win,0,0,C.byref(event)): raise RuntimeError("WM_DELETE_WINDOW failed")
    x.XFlush(d)
esc=0xff1b
stage(1);tap(esc);stage(2);tap(esc);stage(3)
click(775,415);stage(4)
tap(esc);stage(5)
# W held when closing must not move, nor can it leak through until released.
key(esc,True);key(ord('w'),True);time.sleep(.35)
key(esc,False);time.sleep(.25);key(ord('w'),False);stage(6)
key(ord('d'),True);time.sleep(.35);key(ord('d'),False);stage(7)
time.sleep(.15)
tap(esc);stage(8);window_close();stage(9)
click(788,447);stage(10)
print("OS input delivered to all 10 stages")
