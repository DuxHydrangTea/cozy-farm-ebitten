"use strict";
// Original seed packet, category-compatible kraft paper and miniature okra label.
// No external image read or texture reuse.
const path=require("node:path");
const tool=process.env.CODIXEL_DIR||path.join(__dirname,"../../../../tools/art/codixel-pixel-art/scripts");
const P=require(path.join(tool,"pixel.cjs"));
const {exportFrames}=require(path.join(tool,"export.cjs"));
const b=new P.Buf(16,16);
const C={
 O:[54,37,33], D:[153,85,53], K:[206,131,75], T:[236,166,104],
 C:[246,205,156], W:[250,235,201], G:[19,76,76], M:[51,152,75], L:[141,195,80]
};
const rows=[
"............",
".OOOOOOOOOO.",
"OWWWWWWWWCO.",
"ODKTTTTTKDO.",
".OKKKKKKKO..",
".OCWWWWWCO..",
".OCWWWWGCO..",
".OCWWWGLGO..",
".OCWWGLGCO..",
".OCWGLGWCO..",
".OCGMGWWCO..",
".OCGGWWWCO..",
".OCWWWWCCO..",
".OKKTTTKDO..",
"..OOOOOOO...",
"............"
];
for(let y=0;y<16;y++)for(let x=0;x<12;x++){const c=rows[y][x];if(c!==".")b.pset(x+2,y,C[c])}
exportFrames([b],{outDir:process.argv[2],name:"okra-seed",pivot:[8,8]});
