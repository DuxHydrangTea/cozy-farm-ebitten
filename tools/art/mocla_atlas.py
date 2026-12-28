# Original UI atlas, pixel-drawn for Cozy Farm. No external art inputs.
from PIL import Image, ImageDraw, ImageFont
from pathlib import Path
import json, hashlib, sys
if len(sys.argv) != 2: raise SystemExit("usage: python mocla_atlas.py OUTPUT_DIR")
ROOT=Path(sys.argv[1]);ROOT.mkdir(parents=True,exist_ok=True)
AS=ROOT/'sprites'; AS.mkdir(exist_ok=True)
C={'wood':'#554239','edge':'#805b40','highlight':'#bc9565','cream':'#f7edcf','paper':'#eee0bc','paper2':'#dfcda7','line':'#c4ac80','ink':'#344539','muted':'#716e55','moss':'#527459','moss2':'#698c66','moss3':'#375945','gold':'#e9b654','gold2':'#f5d47f','red':'#a94a40','red2':'#cc7962','blue':'#477e8b','white':'#fff8e1','shadow':'#1a3028','disabled':'#a6a28a','bg':'#263e34','deep':'#263b31'}
M={}
def canvas(w,h):
    im=Image.new('RGBA',(w,h));return im,ImageDraw.Draw(im)
def R(d,x,y,w,h,c):
    if w>0 and h>0:d.rectangle((x,y,x+w-1,y+h-1),fill=c)
def cham(d,x,y,w,h,k,c):
    d.polygon([(x+k,y),(x+w-k-1,y),(x+w-1,y+k),(x+w-1,y+h-k-1),(x+w-k-1,y+h-1),(x+k,y+h-1),(x,y+h-k-1),(x,y+k)],fill=c)
def save(name,im,slice=None,pad=None):
    assert im.mode=='RGBA'; assert set(im.getchannel('A').tobytes()) <= {0,255}
    p=AS/(name+'.png');im.save(p,optimize=True)
    M[name]={'file':'sprites/'+p.name,'size':list(im.size),'sha256':hashlib.sha256(p.read_bytes()).hexdigest()}
    if slice is not None:M[name]['nine_slice']=[slice]*4
    if pad:M[name]['content_padding']=pad
def panel(name,fill,inside,high,low):
    w=h=32;im,d=canvas(w,h)
    cham(d,1,2,w-1,h-2,4,C['shadow'])
    cham(d,0,0,w-1,h-2,4,C['wood'])
    cham(d,1,1,w-3,h-4,3,C['edge'])
    cham(d,2,2,w-5,h-6,2,C['highlight'])
    cham(d,3,3,w-7,h-8,2,inside)
    cham(d,5,5,w-11,h-12,1,fill)
    R(d,7,5,w-15,1,high);R(d,7,h-8,w-15,1,low)
    for x,y in [(3,3),(w-5,3),(3,h-6),(w-5,h-6)]:R(d,x,y,1,1,C['gold2'])
    save(name,im,8,[7,7,8,9])
panel('panel_paper',C['cream'],C['paper2'],C['white'],C['line'])
panel('panel_forest',C['moss'],C['moss3'],C['moss2'],C['moss3'])
panel('panel_tooltip',C['paper'],C['paper2'],C['white'],C['line'])
panel('panel_alert', '#f1d1bb', '#ce9c83','#ffe5c8',C['red2'])
def button(name,fill,top,bottom,focus=False,pressed=False):
    w,h=28,20;im,d=canvas(w,h)
    cham(d,1,2,w-1,h-2,3,C['shadow'])
    cham(d,0,0,w-1,h-2,3,C['wood'])
    cham(d,1,1,w-3,h-4,2,C['gold2'] if focus else fill)
    cham(d,2,2,w-5,h-6,1,fill)
    R(d,4,2,w-9,1,bottom if pressed else top)
    R(d,4,h-5,w-9,1,bottom)
    if focus:
        R(d,4,1,w-9,1,C['gold2']);R(d,4,h-4,w-9,1,C['gold'])
    save(name,im,5,[5,4,6,6])
button('button_normal',C['moss'],C['moss2'],C['moss3'])
button('button_hover','#668b60','#8cab73','#41694a')
button('button_pressed','#3b5f49','#54735a','#284739',pressed=True)
button('button_focus',C['moss'],C['moss2'],C['moss3'],focus=True)
button('button_secondary',C['paper'],C['white'],C['line'])
button('button_secondary_hover',C['cream'],C['white'],C['line'])
button('button_disabled','#aaa58e','#c5c0a6','#817d67')
button('button_danger',C['red'],C['red2'],'#783c37')
def smallframe(name,fill,outline,accent=None):
    im,d=canvas(26,26);cham(d,1,2,25,24,3,C['shadow']);cham(d,0,0,25,24,3,C['wood'])
    cham(d,1,1,23,22,2,outline);cham(d,3,3,19,18,1,fill)
    R(d,4,3,17,1,C['white']);R(d,4,20,17,1,C['line'])
    if accent:R(d,4,1,17,1,accent)
    save(name,im,6,[5,5,6,7])
smallframe('slot_normal',C['paper'],C['line'])
smallframe('slot_hover',C['cream'],C['highlight'])
smallframe('slot_selected',C['cream'],C['gold'],C['gold2'])
smallframe('slot_locked','#c2b99a','#827d67')
def tab(name,sel=False,disabled=False):
    im,d=canvas(28,18);cham(d,0,0,28,18,3,C['wood']);cham(d,1,1,26,16,2,C['cream'] if sel else '#c8bc9b' if disabled else C['paper2'])
    R(d,4,2,20,1,C['white'] if sel else C['paper']);R(d,3,15,22,2,C['moss3'] if sel else C['line'])
    save(name,im,5,[4,3,4,4])
tab('tab_idle');tab('tab_active',True);tab('tab_disabled',False,True)
def field(name,fill,outline):
    im,d=canvas(28,16);cham(d,0,0,28,16,2,outline);cham(d,1,1,26,14,1,fill);R(d,3,2,22,1,C['white']);save(name,im,4,[4,3,4,3])
field('input_idle',C['white'],C['line']);field('input_focus',C['white'],C['moss3']);field('input_error','#f9dac2',C['red'])
def track():
    im,d=canvas(24,9);cham(d,0,0,24,9,2,C['wood']);cham(d,1,1,22,7,1,C['paper2']);R(d,3,2,18,1,C['line']);save('progress_track',im,4,[2,2,2,2])
track()
for n,col in [('green',C['moss']),('blue',C['blue']),('gold',C['gold']),('red',C['red'])]:
    im,d=canvas(12,5);R(d,0,0,12,5,col);R(d,0,0,12,1,C['white']);save('progress_fill_'+n,im,2)
def check(name,active=False,disabled=False):
    im,d=canvas(14,14);cham(d,0,0,14,14,2,C['wood']);cham(d,1,1,12,12,1,C['moss'] if active else '#c2b99a' if disabled else C['paper']);R(d,3,2,8,1,C['white'])
    if active:d.polygon([(3,6),(5,8),(10,3),(12,5),(5,11),(1,8)],fill=C['white'])
    save(name,im)
check('checkbox_off');check('checkbox_on',True);check('checkbox_disabled',False,True)
def toggle(name,active):
    im,d=canvas(28,14);cham(d,0,0,28,14,3,C['wood']);cham(d,1,1,26,12,2,C['moss'] if active else C['paper2'])
    x=15 if active else 2;cham(d,x,2,11,10,2,C['highlight']);cham(d,x+1,3,9,8,1,C['cream']);R(d,x+3,3,5,1,C['white']);save(name,im)
toggle('toggle_on',True);toggle('toggle_off',False)
def radio(name,on):
    im,d=canvas(14,14)
    # mirrored round silhouette without AA
    for j,width in enumerate([6,8,10,12,14,14,14,14,14,14,12,10,8,6]):
        R(d,(14-width)//2,j,width,1,C['wood'])
    for j,width in enumerate([4,6,8,10,12,12,12,12,10,8,6,4]):
        R(d,(14-width)//2,j+1,width,1,C['cream'])
    if on:
        for j,width in enumerate([4,6,6,6,6,4]):R(d,(14-width)//2,j+4,width,1,C['moss3'])
    save(name,im)
radio('radio_off',False);radio('radio_on',True)
def slider():
    im,d=canvas(10,16);cham(d,0,0,10,16,2,C['wood']);cham(d,1,1,8,14,1,C['gold']);R(d,3,2,4,1,C['gold2']);R(d,3,13,4,1,C['highlight']);save('slider_thumb',im)
    im,d=canvas(8,24);cham(d,0,0,8,24,2,C['line']);cham(d,1,1,6,22,1,C['paper2']);save('scroll_track',im,3)
    im,d=canvas(8,16);cham(d,0,0,8,16,2,C['wood']);cham(d,1,1,6,14,1,C['moss']);R(d,2,4,4,1,C['moss2']);R(d,2,7,4,1,C['moss2']);R(d,2,10,4,1,C['moss2']);save('scroll_thumb',im,3)
slider()
# universal neutral key cap, text is drawn by game
im,d=canvas(16,16);cham(d,0,0,16,16,2,C['wood']);cham(d,1,1,14,14,1,C['paper2']);R(d,3,2,10,1,C['white']);R(d,3,13,10,1,C['line']);save('keycap',im,4)
for n,fill in [('info',C['blue']),('good',C['moss3']),('warn','#936b35'),('error',C['red'])]:
    im,d=canvas(20,12);cham(d,0,0,20,12,2,C['wood']);cham(d,1,1,18,10,1,fill);R(d,3,1,14,1,C['highlight']);save('badge_'+n,im,4)
# glyphs: original semantic 16px art from approved concept, additional glyphs.
# Extract the existing concept sprite data from the local original code without importing it.
P={'o': '#4b4031',
 'e': '#784d37',
 'g': '#426a4b',
 'G': '#70934d',
 'L': '#a9c569',
 'y': '#b98139',
 'Y': '#e9bb56',
 'h': '#ffe08a',
 'b': '#397282',
 'B': '#70a7ac',
 'w': '#f5e7c1',
 't': '#c38e61',
 'T': '#e6bb84',
 'r': '#ad5146',
 'R': '#d48160',
 's': '#859887',
 'S': '#c3cbb1',
 'd': '#5b654f'}
SPR={'coin': ['................',
          '.....yyyyyy.....',
          '...yyYYYYYYyy...',
          '..yYYhhhhhhYYy..',
          '..yYhYYYYYYYhy..',
          '.yYhYYyYYyYYYy.',
          '.yYhYyyyyYhYYy.',
          '.yYhYYyYYyYYYy.',
          '.yYYhYyyyyYYYy.',
          '.yYYhYYYYhYYYy.',
          '..yYYhhhhYYYYy..',
          '..yyYYYYYYYyyy..',
          '...yyyyyyyyyy...',
          '.....yyyyyy.....',
          '................',
          '................'],
 'seed': ['................',
          '....ooooooo.....',
          '...otTTTTTto....',
          '...oTwwwwwTo....',
          '...oTwwGwwTo....',
          '...oTwwLgwTo....',
          '...oTwwggwTo....',
          '...oTwgGgwTo....',
          '...oTwwGgwTo....',
          '...oTwwwwwTo....',
          '...otTTTTTto....',
          '...ooooooooo....',
          '................',
          '................',
          '................',
          '................'],
 'wheat': ['.......yY.......',
           '.......yh.......',
           '.....y.yY.y.....',
           '.....YyyYyY.....',
           '.....yYyYyy.....',
           '......yyy.......',
           '...yY..yY..Yy...',
           '...yhyyYyyyhy...',
           '....yy.y.yyy....',
           '......yy........',
           '......gY.g......',
           '.....gGYg.......',
           '......gg........',
           '.......g........',
           '.......g........',
           '................'],
 'carrot': ['......g.L.......',
            '....gGLLg.......',
            '.....ggg........',
            '...gGLgggg......',
            '.....ggg........',
            '....orRRro......',
            '...orRRrRo......',
            '...orRyrro......',
            '....oRrro.......',
            '....oRyo........',
            '.....oro........',
            '.....or.........',
            '......o.........',
            '................',
            '................',
            '................'],
 'egg': ['................',
         '......ooo.......',
         '.....owwwo......',
         '....owwwwwo.....',
         '...owwwwwwwo....',
         '...owwwwwwwo....',
         '...owwwwwTTo....',
         '...owwwwwTTo....',
         '...oTwTTTTTo....',
         '....oTTTTTo.....',
         '.....ooooo......',
         '................',
         '................',
         '................',
         '................',
         '................'],
 'wood': ['................',
          '..ooooooo.......',
          '.otTTTttoo......',
          '.otTTTteoooo....',
          '.otTTTteeeTto...',
          '.otTTTteeeTTo...',
          '..oooooeeeTTo...',
          '....ooeeeeTTo...',
          '...otTTtoetoo...',
          '...otTTtoooo....',
          '...otTTto.......',
          '....ooooo.......',
          '................',
          '................',
          '................',
          '................'],
 'water': ['.......b........',
           '......bBb.......',
           '.....bBBb.......',
           '....bBBBBb......',
           '...bBBwBBBb.....',
           '...bBwwBBBb.....',
           '..bBBBBBBBBb....',
           '..bBBBBBBBBb....',
           '..bBBBBBBBbb....',
           '...bBBBBbbb.....',
           '....bbbbbb......',
           '................',
           '................',
           '................',
           '................',
           '................'],
 'sun': ['.......y........',
         '...y...y...y....',
         '....y.....y.....',
         '......yyy.......',
         '.....yYhYy......',
         '....yYhhhYy.....',
         '.yy.yYhhhYy.yy..',
         '....yYhhhYy.....',
         '.....yYYYy......',
         '......yyy.......',
         '....y.....y.....',
         '...y...y...y....',
         '.......y........',
         '................',
         '................',
         '................'],
 'hoe': ['...SSSSSS.......',
         '...sSSSss.......',
         '.......o........',
         '.......e........',
         '......eo........',
         '.....eo.........',
         '....eo..........',
         '...eo...........',
         '..eo............',
         '.eo.............',
         '.o..............',
         '................',
         '................',
         '................',
         '................',
         '................'],
 'axe': ['....ssss........',
         '...sSSSSs.......',
         '..sSSSSSs.......',
         '..sSSSSso.......',
         '...ssseo........',
         '.....eo.........',
         '....eo..........',
         '...eo...........',
         '..eo............',
         '.eo.............',
         '.o..............',
         '................',
         '................',
         '................',
         '................',
         '................'],
 'can': ['................',
         '....bbbb........',
         '...bBBBBb.bb....',
         '...bBBBBbbBbb...',
         '..bbBBBBbb..bb..',
         '.bBbBBBBb....b..',
         '.bBbBBBBb.......',
         '..bbBBBBb.......',
         '...bBBBbb.......',
         '...bbbbbb.......',
         '................',
         '................',
         '................',
         '................',
         '................',
         '................'],
 'bag': ['................',
         '.....ooooo......',
         '....otTTToo.....',
         '....otTTTto.....',
         '...ooooooo......',
         '..otTTTTTTo.....',
         '..otTTTTTTo.....',
         '..otTTttTTo.....',
         '..otTtyyTTo.....',
         '..otTtYYTTo.....',
         '..otTTTTTTo.....',
         '...ooooooo......',
         '................',
         '................',
         '................',
         '................'],
 'heart': ['................',
           '...rr..rr.......',
           '..rRRrrRRr......',
           '.rRRRRRRRRr.....',
           '.rRRRRRRRRr.....',
           '..rRRRRRRr......',
           '...rRRRRr.......',
           '....rRRr........',
           '.....rr.........',
           '................',
           '................',
           '................',
           '................',
           '................',
           '................',
           '................'],
 'lock': ['................',
          '.....oooo.......',
          '....o....o......',
          '....o....o......',
          '...ooooooo......',
          '...oYYYYYo......',
          '...oYYoYYo......',
          '...oYYoYYo......',
          '...oYYYYYo......',
          '...ooooooo......',
          '................',
          '................',
          '................',
          '................',
          '................',
          '................'],
 'check': ['................',
           '................',
           '...........g....',
           '..........gG....',
           '.........gG.....',
           '........gG......',
           '...g...gG.......',
           '...Gg.gG........',
           '....GgG.........',
           '.....G..........',
           '................',
           '................',
           '................',
           '................',
           '................',
           '................'],
 'map': ['................',
         '..oooo..oooo....',
         '..owGbooGwoo....',
         '..owGbooGwoo....',
         '..oGGbwwGGwo....',
         '..owGbwwGwwo....',
         '..owGbbGwwwo....',
         '..owGbbGwwwo....',
         '..ooo..ooooo....',
         '................',
         '................',
         '................',
         '................',
         '................',
         '................',
         '................']}
for name in ['sun','bag','map','water','lock','heart','wheat','seed','wood','hoe','axe','can','egg','carrot']:
    im,d=canvas(16,16)
    for y,row in enumerate(SPR[name][:16]):
        for x,v in enumerate(row[:16]):
            if v!='.':R(d,x,y,1,1,P[v])
    save('icon_'+name,im)
# Coin redesigned as a balanced circular mask, no thick outline.
im,d=canvas(16,16)
widths=[4,8,10,12,12,14,14,14,14,12,12,10,8,4]
for j,w in enumerate(widths):R(d,(16-w)//2,j+1,w,1,'#a97937')
for j,w in enumerate([4,6,8,10,10,12,12,10,10,8,6,4]):R(d,(16-w)//2,j+2,w,1,'#e9bb56')
R(d,6,3,4,1,'#ffe08a');R(d,4,5,1,4,'#ffe08a')
for x,y in [(7,5),(8,5),(6,6),(9,6),(6,7),(7,8),(8,8),(9,9),(6,10),(7,11),(8,11)]:R(d,x,y,1,1,'#b98139')
save('icon_coin',im)
def glyph(name,shape,col=C['ink']):
    im,d=canvas(16,16);shape(d,col);save('icon_'+name,im)
glyph('plus',lambda d,c:(R(d,6,3,3,10,c),R(d,3,6,10,3,c)))
glyph('minus',lambda d,c:R(d,3,6,10,3,c))
glyph('close',lambda d,c:[(R(d,i,i,2,2,c),R(d,14-i,i,2,2,c)) for i in range(4,11)])
glyph('chevron',lambda d,c:d.polygon([(3,5),(13,5),(8,11)],fill=c))
glyph('check',lambda d,c:d.polygon([(3,7),(6,10),(12,3),(14,5),(6,13),(1,9)],fill=c),C['moss3'])
glyph('alert',lambda d,c:(d.polygon([(8,1),(15,14),(1,14)],fill=C['gold']),R(d,7,5,2,5,C['wood']),R(d,7,12,2,2,C['wood'])))
glyph('info',lambda d,c:(d.ellipse((1,1,14,14),fill=C['blue']),R(d,7,4,2,2,C['white']),R(d,7,7,2,6,C['white'])))
glyph('clock',lambda d,c:(d.ellipse((1,1,14,14),fill=C['wood']),d.ellipse((2,2,13,13),fill=C['cream']),R(d,7,4,2,5,c),R(d,8,8,4,1,c)))
glyph('home',lambda d,c:(d.polygon([(1,7),(8,1),(15,7)],fill=C['red']),R(d,3,7,10,7,C['highlight']),R(d,7,9,3,5,C['wood'])))
glyph('network',lambda d,c:[(R(d,2+i*4,12-i*3,3,2+i*3,C['moss3'])) for i in range(3)])
def gear(d,c):
    # stepped gear silhouette and genuinely transparent center hole.
    for x,y,w,h in [(6,1,4,14),(1,6,14,4),(3,3,10,10),(3,2,3,3),(10,2,3,3),(3,11,3,3),(10,11,3,3)]:R(d,x,y,w,h,c)
    d.rectangle((6,6,9,9),fill=(0,0,0,0))
glyph('gear',gear)
glyph('search',lambda d,c:(d.ellipse((1,1,10,10),outline=c,width=2),[R(d,i,i,2,2,c) for i in range(9,14)]))
# Reusable atlas with one-pixel transparent margins, deterministic placement.
names=list(M);cell=36;cols=10
atlas=Image.new('RGBA',(cols*cell,((len(names)+cols-1)//cols)*cell))
for i,n in enumerate(names):
    im=Image.open(AS/(n+'.png')).convert('RGBA');x=(i%cols)*cell+2;y=(i//cols)*cell+2
    atlas.alpha_composite(im,(x,y));M[n]['atlas_rect']=[x,y,im.width,im.height]
atlas.save(ROOT/'ui_atlas.png',optimize=True)
(ROOT/'manifest.json').write_text(json.dumps({'theme':'Moc & La','version':1,'native_scale':1,'sampling':'nearest','alpha':'binary','nine_slice_order':'left,top,right,bottom','colors':C,'sprites':M},indent=2,ensure_ascii=False))
