#!/usr/bin/env python3
"""Original 16px UI symbols matching No Outline atlas category for the Cozy Farm review, no input art required."""
import hashlib, itertools, json, zipfile
from pathlib import Path
from PIL import Image, ImageDraw, ImageFont, ImageOps

ROOT = Path(__file__).resolve().parent
P = dict(ink="#44303d", shade="#995333", oak="#b16b39", gold="#f4ae4c",
         amber="#d77934", butter="#ffd473", white="#fff3c5", cream="#ffe19c",
         pale="#f2d5a8", greenDark="#274e54", green="#347b4a", leaf="#599751",
         lime="#b2d66c", red="#b53947", coral="#e95f4e", pink="#ffb28a",
         blue="#3b718c", teal="#59a0aa", mint="#b4ded0")

def icon(key):
    # Different hue-matched single-pixel contours; not a uniform black outline.
    # Reference: actual project "No Outline" 16px atlas category (description only).
    local=dict(P)
    local["ink"] = {
        "resident_order":"#77432e",
        "collection_journal":"#6c4937",
        "affinity_gift":"#722a3c",
        "kitchen_recipe":"#294e5d",
        "market_stall":"#74372d",
        "milestone_reward":"#86482b",
    }[key]
    im=Image.new("RGBA", (16,16))
    d=ImageDraw.Draw(im)
    def poly(*points, col): d.polygon(points,fill=local[col])
    def box(x,y,u,v,col): d.rectangle((x,y,u,v),fill=local[col])
    def line(*points,col): d.line(points,fill=local[col])
    def dot(x,y,col): d.point((x,y),fill=local[col])
    if key=="resident_order":
        # Rolled sheet: offset top lip, visible bottom curl and ink lines.
        poly((3,1),(12,1),(14,3),(14,6),(12,6),(12,12),(10,14),(3,14),(1,12),(1,9),(3,9),col="ink")
        poly((4,3),(10,3),(10,12),(9,13),(4,13),(4,10),(4,4),col="cream")
        box(5,3,9,3,"white")
        poly((11,2),(12,2),(13,3),(13,5),(11,5),col="gold")
        box(11,4,12,5,"amber")
        poly((2,10),(3,10),(3,12),(9,12),(9,13),(3,13),(2,12),col="gold")
        line((5,5),(8,5),col="shade")
        line((5,7),(8,7),col="oak")
        line((5,9),(7,9),col="oak")
        dot(9,10,"red"); dot(8,10,"red")
    elif key=="collection_journal":
        # Open field book with two page blocks, tab, central spine and tiny leaf stamp.
        poly((1,3),(3,2),(6,2),(7,3),(8,3),(9,2),(12,2),(14,3),(14,12),(13,13),(10,13),(8,14),(7,14),(5,13),(2,13),(1,12),col="ink")
        poly((2,4),(3,3),(6,3),(7,4),(7,12),(5,11),(3,11),(2,12),col="cream")
        poly((8,4),(9,3),(12,3),(13,4),(13,12),(12,11),(10,11),(8,12),col="white")
        line((3,12),(5,12),(7,13),col="blue")
        line((8,13),(10,12),(12,12),col="blue")
        line((3,5),(5,5),col="oak")
        line((3,7),(5,7),col="gold")
        line((3,9),(6,10),col="gold")
        poly((10,8),(10,6),(12,5),(12,7),(11,8),col="green")
        dot(11,6,"lime")
        box(11,9,12,12,"coral")
        dot(12,9,"pink")
    elif key=="affinity_gift":
        # Closed square gift; knotted two-loop ribbon explicitly outside body.
        poly((3,1),(5,1),(7,3),(9,1),(11,1),(12,2),(12,4),(14,5),(14,8),(13,9),(13,13),(12,14),(3,14),(2,13),(2,9),(1,8),(1,5),(3,4),(2,3),(2,2),col="ink")
        line((3,2),(4,2),(6,4),col="pink")
        line((11,2),(10,2),(8,4),col="coral")
        box(3,9,12,12,"red")
        box(3,9,4,12,"coral")
        line((3,9),(3,11),col="pink")
        box(5,9,11,10,"coral")
        box(6,9,8,13,"gold")
        box(6,9,6,12,"butter")
        box(2,5,13,7,"pink")
        line((3,5),(12,5),col="cream")
        box(6,5,8,7,"butter")
        dot(7,4,"gold")
    elif key=="kitchen_recipe":
        # Shallow saucepan, detached stepped steam, long fixed handle.
        poly((1,7),(2,6),(10,6),(11,7),(14,7),(14,9),(11,10),(10,12),(8,13),(4,13),(2,12),(1,10),col="ink")
        box(2,7,10,8,"mint")
        box(3,8,9,8,"greenDark")
        poly((2,9),(10,9),(9,11),(8,12),(4,12),(3,11),col="teal")
        line((3,9),(4,11),(6,11),col="mint")
        line((8,12),(9,11),col="blue")
        box(11,8,13,8,"oak")
        line((4,5),(3,4),(4,3),(4,2),col="amber")
        line((7,5),(6,4),(7,3),(7,1),col="amber")
        dot(4,2,"butter")
        dot(7,1,"butter")
    elif key=="market_stall":
        # Home-cut wooden pillars under a scalloped farm awning, open window.
        poly((3,2),(12,2),(14,5),(14,8),(13,9),(13,12),(14,13),(14,14),(1,14),(1,13),(2,12),(2,9),(1,8),(1,5),col="ink")
        poly((4,3),(11,3),(13,6),(2,6),col="coral")
        poly((5,3),(6,3),(6,6),(4,6),col="cream")
        poly((9,3),(10,3),(11,6),(9,6),col="cream")
        box(2,6,13,7,"red")
        box(4,6,6,7,"cream")
        box(9,6,11,7,"cream")
        dot(3,8,"red"); dot(5,8,"gold"); dot(8,8,"red"); dot(10,8,"gold"); dot(12,8,"red")
        box(3,9,4,12,"oak"); box(11,9,12,12,"oak")
        line((3,9),(3,12),col="gold"); line((11,9),(11,12),col="gold")
        d.rectangle((5,9,10,10),fill=(0,0,0,0))
        box(4,11,11,11,"butter")
        box(3,12,12,13,"gold")
        line((3,13),(12,13),col="shade")
    elif key=="milestone_reward":
        # Two pointed tails under a round star seal; not a coin denomination.
        poly((4,2),(5,1),(10,1),(11,2),(13,4),(13,8),(12,9),(12,14),(9,12),(7,14),(5,12),(3,14),(3,9),(2,8),(2,4),col="ink")
        poly((4,9),(7,9),(7,12),(6,11),(4,12),col="teal")
        poly((8,9),(11,9),(11,12),(10,11),(8,12),col="teal")
        poly((5,2),(10,2),(12,4),(12,7),(10,9),(5,9),(3,7),(3,4),col="amber")
        poly((5,2),(9,2),(11,4),(11,7),(9,8),(5,8),(3,6),(3,4),col="butter")
        for dy,row in enumerate(("...#...","..###..","#######",".#####.","..###..",".##.##.",".#...#.")):
            for dx,cell in enumerate(row):
                if cell=="#": dot(4+dx,2+dy,"shade")
        dot(4,3,"white")
    else: raise KeyError(key)
    return im

SPECS=[
 ("resident_order","Đơn cư dân","Phiếu giấy cuộn","Biểu tượng mục đơn, giữ nhãn + F2/LS."),
 ("collection_journal","Bộ sưu tập","Sổ mở có thẻ","Tiêu đề sổ, không thay icon món/loài."),
 ("affinity_gift","Tặng quà","Hộp quà có nơ","Hành động tặng quà; không gán điểm."),
 ("kitchen_recipe","Bếp & công thức","Nồi có cán và hơi","Tiêu đề bếp; không thay art món ăn."),
 ("market_stall","Quầy hàng","Mái sọc, ô quầy","Tiêu đề chợ; giữ số tiền và ký hiệu map."),
 ("milestone_reward","Nhận thưởng","Huy hiệu sao / đuôi ruy-băng","Mốc thưởng; không thay số xu."),
]
BG=["#fbf2dc","#342d43"]
GRAY=["#efefef","#353535"]

def srgb(v): return v/12.92 if v <=.04045 else ((v+.055)/1.055)**2.4
def lum(rgb): return sum(c*srgb(p/255) for c,p in zip((.2126,.7152,.0722),rgb))
def ratio(a,b): return (max(a,b)+.05)/(min(a,b)+.05)
def rgb(hexstr): return tuple(bytes.fromhex(hexstr.removeprefix("#")))
def gray(im):
    g=ImageOps.grayscale(im).convert("RGBA")
    g.putalpha(im.getchannel("A"))
    return g
def upload_sprite(dst,im,x,y,n):
    dst.alpha_composite(im.resize((16*n,16*n), Image.Resampling.NEAREST),(x,y))
def font(size,bold=False):
    p="/usr/share/fonts/truetype/dejavu/"
    return ImageFont.truetype(p+("DejaVuSans-Bold.ttf" if bold else "DejaVuSans.ttf"), size)
def main():
    size=[(16,16)]*len(SPECS)
    m=dict(status="preview_only", style="V3 actual No Outline atlas category; hue-matched thin contour, saturated stepped shades, original pixels", provenance="Original code-native pixel drawings, no asset-pack pixels or external inputs.",
           audited=dict(main="b672a6a3bea28f3e1a4d40787f4d9a6c3fcc6335", kitchen_candidate="65c21e2963db99430fd858ae6db96636f603e31e"),
           color_swatches=BG, assets=[], palette=P, contour_colors=["#77432e","#6c4937","#722a3c","#294e5d","#74372d","#86482b"])
    ims=[]; masks=[]
    for i,(key,label,shape,usage) in enumerate(SPECS):
        im=icon(key); assert im.mode=="RGBA" and im.size==size[i]
        im.save(ROOT/(key+".png"), optimize=True)
        alpha=im.getchannel("A"); px=[im.getpixel((x,y)) for y in range(16) for x in range(16)]
        opaque=[p for p in px if p[3]==255]
        assert {p[3] for p in px}=={0,255}
        assert 70<=len(opaque)<=170
        assert all(alpha.getpixel((x,y))==0 for x,y in itertools.product(range(16),repeat=2) if x in(0,15) or y in(0,15))
        masks.append([bool(p[3]) for p in px]); ims.append(im)
        colors=sorted({"#%02x%02x%02x"%p[:3] for p in opaque})
        coverage={b:round(100*sum(ratio(lum(p[:3]),lum(rgb(b)))>=3 for p in opaque)/len(opaque),1) for b in BG}
        assert min(coverage.values())>=29, (key,coverage)
        m["assets"].append(dict(key=key,label_vi=label,description=shape,intended_use=usage,
              file=key+".png",mode=im.mode,size=im.size,opaque_pixels=len(opaque),alpha=[0,255],contrast_3_to_1_pct=coverage,
              bbox=alpha.getbbox(),colors=colors,
              sha256=hashlib.sha256((ROOT/(key+".png")).read_bytes()).hexdigest()))
    m["min_pairwise_mask_differing_pixels"]=min(sum(a!=b for a,b in zip(x,y)) for x,y in itertools.combinations(masks,2))
    assert m["min_pairwise_mask_differing_pixels"]>=22
    (ROOT/"manifest.json").write_text(json.dumps(m,ensure_ascii=False,indent=2)+"\n")
    (ROOT/"source_grids.txt").write_text("Each line 16 RGB cells; '.' is transparent. Generator is canonical.\n"+ "\n".join(
        "\n["+ key +"]\n"+ "\n".join(" ".join("." if (a:= im.getpixel((x,y)))[3]==0 else "%02X%02X%02X"%a[:3] for x in range(16)) for y in range(16))
        for (key,*_),im in zip(SPECS,ims))+"\n")
    c=Image.new("RGBA",(950,622),"#ebdfca"); d=ImageDraw.Draw(c)
    d.text((24,18),"Bộ 2 · Icon giao diện — V3",font=font(32,True),fill="#44303d")
    d.text((25,64),"Cozy Farm · No Outline (như atlas) · 6 icon gốc 16×16 px · Chưa vào game",font=font(17),fill="#65483e")
    for i,(key,label,shape,usage) in enumerate(SPECS):
        x=24+307*(i%3); y=104+240*(i//3)
        d.rounded_rectangle((x,y,x+288,y+232),radius=15,fill="#f9f1e0",outline="#dfccb3")
        d.text((x+14,y+11),label,font=font(20,True),fill="#44303d")
        d.text((x+14,y+39),shape,font=font(14),fill="#76574a")
        for k,bg in enumerate(BG):
            left=x+14+132*k
            d.rounded_rectangle((left,y+64,left+127,y+151),radius=9,fill=bg)
            upload_sprite(c,ims[i],left+10,y+71,3); upload_sprite(c,ims[i],left+83,y+88,1)
            d.text((left+23,y+124),"3×",font=font(13),fill="#76574a" if k==0 else "#f6ddbc")
            d.text((left+83,y+124),"1×",font=font(13),fill="#76574a" if k==0 else "#f6ddbc")
        d.text((x+14,y+161),"Không màu:",font=font(13,True),fill="#44303d")
        for k,bg in enumerate(GRAY):
            left=x+112+79*k
            d.rounded_rectangle((left,y+157,left+74,y+210),radius=7,fill=bg)
            upload_sprite(c,gray(ims[i]),left+2,y+160,3);upload_sprite(c,gray(ims[i]),left+55,y+175,1)
        d.text((x+14,y+212),"Giữ nhãn ở giao diện thật.",font=font(13),fill="#76574a")
    d.text((25,592),"1× = kích thước nguồn; 3× phóng nguyên pixel. Hàng xám kiểm tra nhận diện không dựa vào màu.",font=font(15),fill="#65483e")
    c.convert("RGB").save(ROOT/"ui-icons-preview.png",optimize=True)
    print([(x["key"],x["opaque_pixels"],x["contrast_3_to_1_pct"]) for x in m["assets"]])
    print("min silhouette gap",m["min_pairwise_mask_differing_pixels"])
if __name__=="__main__":main()
