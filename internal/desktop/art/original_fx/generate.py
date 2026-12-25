#!/usr/bin/env python3
"""Original Cozy Farm micro-effects. All coordinates are authored at 16 px."""
from pathlib import Path
from PIL import Image, ImageDraw, ImageFont
import hashlib, json
P=Path(__file__).resolve().parent
S=16
# RGBA edges are either fully painted or transparent. Palette is original.
C={
  "outline":"#4d3444","earth":"#875043","clay":"#b98155","sand":"#ebbb84",
  "coal":"#8a493d","cinder":"#d17a41","fire":"#f8b757","light":"#fff1a8",
  "steam_edge":"#8b8075","steam_mid":"#b7a99b","steam_light":"#f7eddf",
  "star_edge":"#7e5d63","star_gold":"#e7af66","star_glint":"#fff4bc",
}
def new(): return Image.new('RGBA',(S,S))
def pixels(img, pix):
    for x,y,c in pix:
        assert 0<x<S-1 and 0<y<S-1,(x,y,c)
        img.putpixel((x,y),tuple(bytes.fromhex(C[c][1:]))+(255,))
def crumbs(img, shapes):
    for x,y,kind in shapes:
        d={
          'clod':[(1,-1,'clay'),(0,0,'clay'),(1,0,'sand'),(2,0,'clay'),(0,1,'earth'),(1,1,'earth'),(2,1,'outline'),(1,2,'outline')],
          'chip':[(0,0,'clay'),(1,0,'sand'),(0,1,'outline'),(1,1,'earth')],
          'grain':[(0,0,'sand'),(0,1,'earth')],
          'dust':[(0,0,'clay')],
        }
        pixels(img,[(x+dx,y+dy,c) for dx,dy,c in d[kind]])
def ember(img, shapes):
    for x,y,kind in shapes:
        d={
          'ray':[(0,0,'light'),(0,1,'fire'),(0,2,'cinder'),(1,2,'fire'),(1,3,'coal')],
          'spark':[(0,0,'fire'),(0,1,'cinder'),(1,1,'coal')],
          'hot':[(0,0,'light'),(0,1,'coal')],
          'cold':[(0,0,'cinder'),(0,1,'coal')],
          'fleck':[(0,0,'cinder')],
        }
        pixels(img,[(x+dx,y+dy,c) for dx,dy,c in d[kind]])
def wisps(img, paths, highlights):
    for path in paths:
        for x,y in path:
            pixels(img, [(x,y,'steam_edge'),(x+1,y,'steam_mid')])
    pixels(img,[(x,y,'steam_light') for x,y in highlights])
def stars(img, shapes):
    for x,y,kind in shapes:
        d={
          "bloom":[(0,-3,'star_edge'),(0,-2,'star_gold'),(0,-1,'star_glint'),(-1,-1,'star_gold'),(1,-1,'star_gold'),
              (-3,0,'star_edge'),(-2,0,'star_gold'),(-1,0,'star_glint'),(0,0,'star_glint'),(1,0,'star_glint'),
              (2,0,'star_gold'),(3,0,'star_edge'),(-1,1,'star_gold'),(0,1,'star_glint'),(1,1,'star_gold'),
              (0,2,'star_gold'),(0,3,'star_edge')],
          "star":[(0,-2,'star_gold'),(0,-1,'star_glint'),(-2,0,'star_edge'),(-1,0,'star_gold'),(0,0,'star_glint'),(1,0,'star_gold'),
              (2,0,'star_edge'),(0,1,'star_gold'),(0,2,'star_edge')],
          "glint":[(0,-1,'star_gold'),(-1,0,'star_edge'),(0,0,'star_glint'),(1,0,'star_gold'),(0,1,'star_edge')],
          "fleck":[(0,0,'star_gold'),(0,1,'star_edge')],
        }
        pixels(img,[(x+dx,y+dy,c) for dx,dy,c in d[kind]])
KEYS=['hoe_crumbs','forge_sparks','cooking_steam','discovery_twinkle']
FX={
'hoe_crumbs':dict(name='Vụn đất cuốc', subtitle='Bật lên → rơi xuống',kind='one-shot',anchor=(8,13),ticks=6,painter=crumbs,
frames=[
 [(6,11,'clod'),(9,12,'chip'),(5,12,'grain')],
 [(4,9,'clod'),(8,8,'grain'),(11,10,'chip'),(6,12,'dust')],
 [(3,10,'chip'),(7,7,'grain'),(12,9,'chip'),(5,11,'dust')],
 [(2,12,'grain'),(7,9,'chip'),(12,11,'grain'),(9,13,'dust')],
 [(4,13,'dust'),(7,12,'grain'),(11,13,'dust')]],
still=[(5,12,'clod'),(8,11,'chip'),(10,12,'grain')]),
'forge_sparks':dict(name='Tia lửa lò rèn',subtitle='Bắn tia → tàn lửa',kind='one-shot',anchor=(8,12),ticks=6,painter=ember,
frames=[
 [(8,9,'ray'),(6,10,'spark'),(10,11,'hot')],
 [(7,6,'ray'),(4,8,'spark'),(10,7,'ray'),(12,10,'hot')],
 [(6,4,'hot'),(3,7,'spark'),(11,5,'hot'),(13,9,'cold')],
 [(5,5,'cold'),(3,8,'fleck'),(11,5,'cold'),(13,10,'fleck')],
 [(5,6,'fleck'),(11,7,'fleck'),(12,11,'fleck')]],
still=[(8,7,'ray'),(5,9,'spark'),(11,9,'hot'),(8,12,'fleck')]),
'cooking_steam':dict(name='Hơi bếp',subtitle='Hai làn hơi thoát lên',kind='loop',anchor=(8,14),ticks=9,painter=wisps,
frames=[
 ([[(6,13),(6,12),(7,11),(7,10),(6,9),(5,8),(5,7)],[(9,12),(9,11),(10,10),(10,9),(9,8),(9,7),(10,6),(10,5)]],[(7,13),(8,11),(7,9),(6,8),(10,12),(11,10),(10,8),(11,6)]),
 ([[(6,13),(6,12),(7,11),(7,10),(7,9),(6,8),(5,7),(5,6)],[(9,12),(9,11),(10,10),(10,9),(9,8),(8,7),(9,6),(10,5),(10,4)]],[(7,13),(8,11),(8,9),(6,7),(10,12),(11,10),(10,8),(11,5)]),
 ([[(6,13),(6,12),(7,11),(7,10),(7,9),(6,8),(6,7),(5,6),(5,5)],[(9,12),(9,11),(10,10),(10,9),(10,8),(9,7),(8,6),(9,5),(10,4)]],[(7,13),(8,11),(8,9),(7,7),(10,12),(11,10),(11,8),(10,5)]),
 ([[(6,13),(6,12),(7,11),(7,10),(6,9),(6,8),(6,7),(5,6),(5,5),(5,4)],[(9,12),(9,11),(10,10),(10,9),(10,8),(9,7),(8,6),(9,5),(9,4)]],[(7,13),(8,11),(7,9),(7,7),(10,12),(11,10),(11,8),(10,5)]),
 ([[(6,13),(6,12),(7,11),(7,10),(6,9),(5,8),(5,7),(5,6),(6,5)],[(9,12),(9,11),(10,10),(10,9),(9,8),(9,7),(8,6),(9,5),(10,4)]],[(7,13),(8,11),(7,9),(6,7),(10,12),(11,10),(10,8),(10,5)])],
still=None),
'discovery_twinkle':dict(name='Sao khám phá',subtitle='Nở sao → dịu lại',kind='one-shot',anchor=(8,8),ticks=6,painter=stars,
frames=[
 [(8,8,'glint'),(5,11,'fleck')],
 [(8,8,'star'),(4,10,'fleck'),(11,5,'glint')],
 [(8,8,'bloom'),(3,11,'glint'),(12,4,'glint')],
 [(8,8,'star'),(3,12,'fleck'),(12,4,'fleck')],
 [(8,8,'glint'),(12,4,'fleck')]],
still=[(8,8,'star'),(11,5,'fleck')]),
}
FONT='/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf'
BOLD='/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf'
BG='#f2e6cf'; PAPER='#fff4dd'; DARK='#373047'; INK='#443443'; SOFT='#745c58'
def font(n,b=False): return ImageFont.truetype(BOLD if b else FONT,n)
def txt(d,x,y,s,n=16,color=INK,b=False): d.text((x,y),s,font=font(n,b),fill=color)
def roundbox(d,box,fill):d.rounded_rectangle(box,radius=11,fill=fill)
def checksum(f):return hashlib.sha256(f.read_bytes()).hexdigest()
def save_png(img,path):
    path.parent.mkdir(parents=True,exist_ok=True)
    img.save(path,optimize=False)
def paint(spec,defn):
    img=new()
    if spec["painter"] is wisps: wisps(img,*defn)
    else: spec["painter"](img,defn)
    return img
def paste(dst,img,x,y,k=1):
    dst.paste(img.resize((S*k,S*k),Image.Resampling.NEAREST),(x,y),img.resize((S*k,S*k),Image.Resampling.NEAREST).getchannel('A'))
def build():
    manifest={'title':'Bộ 3 v2: Hiệu ứng pixel gốc Cozy Farm','revision':'Original warm-gray/cream steam variation only; other three effects unchanged from v1.','provenance':'Original hand-authored pixel coordinates and palette. No asset-pack pixels, external imagery, audio, or game code. DejaVu is system font used in review only.','frame_size':[16,16],'alpha_values':[0,255],'timeline_tick_hz':60,'nearest_neighbor':True,'palette':C,'effects':{}}
    out={}
    for key in KEYS:
        spec=FX[key]
        frames=[paint(spec,p) for p in spec['frames']]
        reduce=paint(spec,spec['still'] if spec['still'] else spec['frames'][0])
        sheet=Image.new('RGBA',(S*len(frames),S))
        meta={'name':spec['name'],'kind':spec['kind'],'anchor_px':list(spec['anchor']),'frame_ticks_each':spec['ticks'],'preview_frame_ms':spec['ticks']*1000//60,'duration_ticks':len(frames)*spec['ticks'],'frames':[]}
        for i,img in enumerate(frames):
            f=P/'sprites'/key/f'{i:02}.png';save_png(img,f);sheet.paste(img,(i*S,0))
            meta['frames'].append({'name':str(f.relative_to(P)),'sha256':checksum(f),'bbox':list(img.getbbox())})
        for typ,img in [('strip',sheet),('reduced',reduce)]:
            f=P/'sprites'/f'{key}_{typ}.png';save_png(img,f);meta[typ]={'name':str(f.relative_to(P)),'sha256':checksum(f)}
        out[key]=(frames,reduce)
        manifest['effects'][key]=meta
    (P/'manifest.json').write_text(json.dumps(manifest,indent=2,ensure_ascii=False)+'\n',encoding='utf8')
    return out
def contact(out):
    im=Image.new('RGB',(932,760),BG); d=ImageDraw.Draw(im)
    txt(d,22,19,'Bộ 3 v2 · Hiệu ứng nhỏ',34,b=True)
    txt(d,23,66,'Cozy Farm · Chỉ sửa màu hơi bếp · Duyệt hình, chưa tích hợp',17,SOFT)
    for i,key in enumerate(KEYS):
        spec=FX[key];frames,reduce=out[key];x=22;y=103+i*151
        roundbox(d,(x,y,909,y+137),PAPER)
        txt(d,36,y+12,spec['name'],20,b=True);txt(d,36,y+43,spec['subtitle'],14,SOFT)
        txt(d,36,y+68,'1× sáng / tối',13,SOFT)
        for xx,bg in [(36,PAPER),(71,DARK)]:
            roundbox(d,(xx,y+92,xx+28,y+120),bg);paste(im,frames[1 if i<2 else 2],xx+6,y+98)
        txt(d,113,y+101,'4× →',13,SOFT)
        for j,f in enumerate(frames):
            xx=206+j*94
            roundbox(d,(xx,y+22,xx+82,y+106),DARK if j%2 else BG)
            paste(im,f,xx+9,y+32,4);txt(d,xx+32,y+113, str(j+1),12,SOFT)
        roundbox(d,(742,y+22,824,y+106),DARK)
        paste(im,reduce,751,y+32,4)
        txt(d,703,y+113,'Giảm chuyển động · tĩnh',13,SOFT)
    txt(d,22,721,'5 khung / hiệu ứng · 0,50 giây một lần; hơi bếp lặp mỗi 0,75 giây · Không âm thanh.',15,SOFT)
    save_png(im,P/'pixel-fx-preview.png')
def animation(out):
    seq=[]
    for t in range(0,3000,50):
        im=Image.new('RGB',(600,382),BG); d=ImageDraw.Draw(im)
        txt(d,22,12,'Hiệu ứng v2 · phát thử',26,b=True)
        txt(d,22,47,'Chuyển động 4× trái · Giảm chuyển động 4× phải',15,SOFT)
        for i,key in enumerate(KEYS):
            spec=FX[key];frames,still=out[key]
            top=76+(i//2)*152;left=18+(i%2)*292
            roundbox(d,(left,top,left+270,top+132),PAPER)
            txt(d,left+11,top+8,spec['name'],16,b=True)
            for x in (left+14,left+149):roundbox(d,(x,top+35,x+100,top+115),DARK)
            k=spec['ticks']*1000//60
            idx=(t//k)%len(frames) if spec['kind']=='loop' else t//k
            if idx<len(frames):paste(im,frames[idx],left+32,top+43,4)
            paste(im,still,left+167,top+43,4)
        seq.append(im)
    seq[0].save(P/'pixel-fx-motion.gif',format='GIF',save_all=True,append_images=seq[1:],duration=50,disposal=1,optimize=False,loop=0)
if __name__=='__main__':
    out=build()
    contact(out)
    animation(out)
