"use strict";
// Original whole okra produce icon, same green palette as the crop.
const path=require("node:path");
const tool=process.env.CODIXEL_DIR||path.join(__dirname,"../../../../tools/art/codixel-pixel-art/scripts");
const P=require(path.join(tool,"pixel.cjs"));
const {exportFrames}=require(path.join(tool,"export.cjs"));
const b=new P.Buf(16,16), O=[19,76,76], S=[30,111,80], M=[51,152,75], L=[90,197,79], Q=[112,170,66], R=[161,204,95], D=[62,124,59];
// Upright-to-right diagonal; stem at bottom-left, narrow angular tip at top-right.
const rows=[
"............O...",
"...........OQ...",
"..........OQR...",
".........OQRDO..",
"........OQRDDO..",
".......OQRDDO...",
"......OQRDDO....",
".....OQRDDO.....",
"....OQRDDO......",
"...OQRDDO.......",
"..OMRDDO........",
"..OSMOO.........",
"..OSO...........",
".OO.............",
"................",
"................"];
const palette={O,S,M,L,Q,R,D};
for(let y=0;y<16;y++)for(let x=0;x<16;x++)if(rows[y][x]!==".")b.pset(x,y+1,palette[rows[y][x]]);
exportFrames([b],{outDir:process.argv[2],name:"okra-produce",pivot:[8,8]});
