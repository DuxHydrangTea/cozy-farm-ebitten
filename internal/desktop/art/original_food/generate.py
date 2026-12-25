#!/usr/bin/env python3
"""Original, hand-authored 16x16 food sprites for Cozy Farm approved project-owned assets."""
import hashlib
import json
import struct
import sys
import zlib
from pathlib import Path

DESIGNS = json.loads("{\"bread_loaf\":[\"................\",\"................\",\"................\",\".......OOOO.....\",\".....OOHHHhOO...\",\"....OHHtHHHHhO..\",\"...OHtSLHttHhCO.\",\"..OHtSrHHtSsHCO.\",\".OHttRHHtSrHCCO.\",\".OHtHHHtRHHhCCO.\",\".OHtHHHHhHhCCDO.\",\"..OhHHhhChCCDO..\",\"...ODCCCCCDDO...\",\"....OOOOOOOO....\",\"................\",\"................\"],\"salad_bowl\":[\"................\",\"................\",\"......KK........\",\"...KKKgG.KK.....\",\"..KygKyGKggK....\",\"..KgGgyGyyGK.K..\",\".KggygRygKggK.K.\",\"..KygRpGgYggygK.\",\".OOKgyGyygRpgKO.\",\".OBWWKggWWKWWBO.\",\".ObBBWWWWWBBbO..\",\"..ObbBBBBBbbO...\",\"...ObbbbbcuO....\",\"....OOOOOOO.....\",\"................\",\"................\"],\"cooked_fish_dish\":[\"................\",\"................\",\"................\",\".......OOO......\",\"......OHhCOO....\",\"....OOHhCSCDO...\",\"...OWHhCSCDDO...\",\"..OWHhCSCDDOOWO.\",\".OWWhCSCDDOWYWO.\",\".OBWCDDDOOWLYBO.\",\".OWBWWWWyWWBWO..\",\"..ObBWWWWWBBbO..\",\"...OObbbbbOO....\",\".....OOOOO......\",\"................\",\"................\"],\"fruit_tart\":[\"................\",\"................\",\"................\",\"......OOOO......\",\"....OORpRRhOO...\",\"...OhHpRmRmHhO..\",\"..OHmRmrpRmRHO..\",\"..OHmRpRmyRmCCO.\",\".OHmRpRmRRpRHCO.\",\".OHHmRRpRmHHCCO.\",\".OhCHHHHHCCCCDO.\",\".OChChChChChDDO.\",\"..OCDCDCDCDDO...\",\"...OOOOOOOOO....\",\"................\",\"................\"]}")
PALETTE = {
    ".":"00000000", "O":"44303d", "H":"ffce7c", "h":"eea556", "t":"ffe3a3",
    "S":"a9573e", "L":"fff1b7", "s":"c47042", "r":"a93e4d",
    "C":"c57546", "D":"98523d", "R":"db564d", "p":"f7a685", "m":"823954",
    "K":"304b46", "g":"599751", "G":"397658", "y":"a5c96c", "Y":"f3c960",
    "W":"fff4de", "B":"a0c5c2", "b":"658b99", "c":"4e687d", "u":"576879",
}
NAMES = {
    "bread_loaf": "Bánh mì",
    "salad_bowl": "Salad",
    "cooked_fish_dish": "Cá áp chảo",
    "fruit_tart": "Tart trái cây",
}

def rgba(key):
    value = PALETTE[key]
    return bytes.fromhex(value + ("ff" if len(value) == 6 else ""))

def png_chunk(name, payload):
    return struct.pack(">I", len(payload)) + name + payload + struct.pack(">I", zlib.crc32(name + payload))

def encode(rows):
    return b"\x89PNG\r\n\x1a\n" + png_chunk(b"IHDR", struct.pack(">IIBBBBB", 16, 16, 8, 6, 0, 0, 0)) + png_chunk(b"IDAT", zlib.compress(b"".join(b"\x00" + row for row in rows), 9)) + png_chunk(b"IEND", b"")

# Reviewed flour A. Keep earlier four source grids and PNG encoding unchanged.
FLOUR_ROWS=[
"................",
"................",
".....ffwff......",
"...ofwwwffdo....",
"..ohwwfffddso...",
"..ohhmmmmssso...",
"...ohhhhhso.....",
"...ohmmmmsso....",
"..ohhmmmmmso....",
"..ohhmmmmmsso...",
".ohhmmmmmmssso..",
".ohhmmmmsmmssso.",
".ohmmmmmsmsssso.",
"..ommsssssssso..",
"...oooooooooo...",
"................",
]
FLOUR_PALETTE={".":"00000000","o":"795035ff","s":"b97c47ff","m":"d8a25bff","h":"f6ce87ff","d":"cfba83ff","f":"f2e3b2ff","w":"fff4d8ff"}
FLOUR_FILTERS=(0,0,1,2,4,4,1,4,2,2,2,2,2,1,1,0)
def paeth(a,b,c):
    p=a+b-c
    da,db,dc=abs(p-a),abs(p-b),abs(p-c)
    return a if da<=db and da<=dc else (b if db<=dc else c)
def encode_flour():
    assert len(FLOUR_ROWS)==16 and all(len(row)==16 for row in FLOUR_ROWS)
    rows=[b"".join(bytes.fromhex(FLOUR_PALETTE[c]) for c in row) for row in FLOUR_ROWS]
    raw=bytearray()
    prev=bytes(64)
    for filt,row in zip(FLOUR_FILTERS,rows):
        raw.append(filt)
        for i,x in enumerate(row):
            a=row[i-4] if i>=4 else 0
            b=prev[i]
            c=prev[i-4] if i>=4 else 0
            predictor={0:0,1:a,2:b,4:paeth(a,b,c)}[filt]
            raw.append((x-predictor)&255)
        prev=row
    compressor=zlib.compressobj(9,zlib.DEFLATED,15,8,zlib.Z_FILTERED)
    payload=compressor.compress(raw)+compressor.flush()
    return b"\x89PNG\r\n\x1a\n"+png_chunk(b"IHDR",struct.pack(">IIBBBBB",16,16,8,6,0,0,0))+png_chunk(b"IDAT",payload)+png_chunk(b"IEND",b"")

if __name__ == "__main__":
    output = Path(sys.argv[1]) if len(sys.argv) > 1 else None
    if output is None or not output.is_dir():
        raise SystemExit("usage: python3 generate.py EXISTING_OUTPUT_DIRECTORY")
    for key, grid in DESIGNS.items():
        rows = [b"".join(rgba(c) for c in row) for row in grid]
        (output / f"{key}.png").write_bytes(encode(rows))

    (output / "flour_sack.png").write_bytes(encode_flour())
