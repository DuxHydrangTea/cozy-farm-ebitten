"use strict";
// Original okra, 16x32 native. Codixel only; no source images or sampling.
const path=require("node:path");
const tool=process.env.CODIXEL_DIR||path.join(__dirname,"../../../../tools/art/codixel-pixel-art/scripts");
const P=require(path.join(tool,"pixel.cjs"));
const {exportFrames}=require(path.join(tool,"export.cjs"));
const C={
 O:[19,76,76], S:[30,111,80], M:[51,152,75], L:[90,197,79],
 H:[141,211,91], D:[39,105,62],
 p:[62,124,59], q:[112,170,66], r:[161,204,95],
 F:[191,135,71], Y:[245,208,132], W:[249,230,175], X:[137,69,55]
};
const stamp=(b,x,y,rows,flip=false)=>{
 let w=rows[0].length;
 if(!rows.every(s=>s.length===w))throw Error("invalid stamp");
 for(let j=0;j<rows.length;j++)for(let i=0;i<w;i++){
  let c=rows[j][i];if(c===".")continue;
  let px=x+(flip?w-1-i:i),py=y+j;
  if(px<0||px>=16||py<0||py>=32)throw Error("clipping");
  b.pset(px,py,C[c]);
 }
};
const leaf=[
 "...O....",
 "..OLO.O.",
 ".OMLOMO.",
 "OLLLMMO.",
 ".OLMMSSO",
 "OMMMMSO.",
 ".OSMSSO.",
 "...OO..."
];
const smallLeaf=[
 "..O...",
 ".OMO..",
 "OLMMO.",
 ".OMSSO",
 "..OSO.",
 "...O.."
];
const pod=[
 "...O..",
 "..Oq..",
 "..OrO.",
 "..OrqO",
 ".OqrqO",
 ".OqrpO",
 ".OqrpO",
 ".OqrpO",
 ".OqqpO",
 "..OqO.",
 "...O.."
];
const tinyPod=[
 ".O.",
 ".qO",
 "OqO",
 "OpO",
 ".O."
];
const flower=[
 "..Y..",
 ".WYW.",
 "YWWWY",
 ".WXY.",
 "..F.."
];
const frames=[];
let b=new P.Buf(16,32);
// stage1: true seedling, paired cotyledons; foot at y27/28.
b.line(7,25,8,28,C.O); b.pset(8,27,C.M);
stamp(b,4,21,["..OO..."," .OLMO..".trim(), "OLMMOO."," .OSOO..".trim(),"..OO..."],false);
stamp(b,8,20,["...OO","..OMO",".OLMO","OLMO.","OOO.."],false);
frames.push(b);
// stage2: young plant, first characteristic lobed leaves.
b=new P.Buf(16,32);
b.line(8,16,8,28,C.O);b.line(7,19,7,27,C.S);
b.line(8,23,3,21,C.O);b.line(8,20,12,17,C.O);
stamp(b,1,19,smallLeaf);stamp(b,7,14,leaf,true);
stamp(b,2,14,smallLeaf);b.pset(7,17,C.M);b.pset(8,26,C.M);frames.push(b);
// stage3: flowering, forming tiny pods; broad lobed leaf, warm pale blossom.
b=new P.Buf(16,32);
b.line(8,9,8,28,C.O);b.line(7,12,7,27,C.S);
b.line(8,17,3,14,C.O);b.line(8,21,12,19,C.O);b.line(8,12,12,10,C.O);
stamp(b,1,12,leaf);stamp(b,7,17,leaf,true);
stamp(b,10,7,tinyPod,true);stamp(b,4,6,flower);stamp(b,7,11,smallLeaf,true);
stamp(b,2,21,smallLeaf);b.pset(7,26,C.M);frames.push(b);
// stage4: narrow ridged pointed pods, upright habit; distinct shape from pepper.
b=new P.Buf(16,32);
b.line(8,6,8,28,C.S);b.line(7,15,7,27,C.M);b.pset(8,28,C.O);
b.line(7,17,3,14,C.O);b.line(8,20,12,17,C.O);b.line(8,12,12,10,C.O);
stamp(b,1,13,leaf);stamp(b,7,18,leaf,true);
stamp(b,9,6,pod,true);stamp(b,3,9,pod,false);
stamp(b,2,21,smallLeaf);stamp(b,9,14,smallLeaf,true);
b.pset(7,25,C.M);b.pset(7,26,C.M);
frames.push(b);
// V7 shadow-only: same V6 mask moved down 2 native pixels. native semi-transparent contact silhouette. The source
// category uses alpha100 ground-contact shadows of increasing width with growth.
// Feather outer pixels at alpha65 and retain the original opaque plant verbatim.
const shadows=[
 {x:6,y:26,rows:[".eee.","eccc."," .eee.".trim()]},
 {x:4,y:24,rows:["..eeee..",".ecccce.","ecccccce",".ecccce.","..eeee.."]},
 {x:3,y:23,rows:["...eeee...","..ecccce..",".ecccccce.","ecccccccce",".ecccccce.","..eeeeee.."]},
 {x:3,y:23,rows:["...eeee...","..ecccce..",".ecccccce.","ecccccccce","ecccccccce",".eeeeeeee."]}
];
for(let i=0;i<frames.length;i++){
 const f=frames[i];
 if(i===0) for(let y=0;y<32;y++)for(let x=0;x<16;x++)if(f.get(x,y)===P.col(C.O))f.pset(x,y,C.S);
 const sh=shadows[i];
 for(let y=0;y<sh.rows.length;y++)for(let x=0;x<sh.rows[y].length;x++){
  const k=sh.rows[y][x],px=sh.x+x,py=sh.y+y+2;
  if(k!== "." && !(f.get(px,py)>>>24)) f.pset(px,py,((k==="c"?100:65)<<24)>>>0);
 }
}
for(let i=0;i<frames.length;i++){
 const f=frames[i]; let minX=16,minY=32,maxX=-1,maxY=-1,n=0;
 for(let y=0;y<32;y++)for(let x=0;x<16;x++)if(f.get(x,y)>>>24){minX=Math.min(minX,x);minY=Math.min(minY,y);maxX=Math.max(maxX,x);maxY=Math.max(maxY,y);n++}
 if(minX<1||maxX>14||maxY!==30||minY<2||!(f.get(8,28)>>>24))throw Error("bad bounds stage"+(i+1)+" "+[minX,minY,maxX,maxY,n]);
 console.log("stage",i+1,"bbox inclusive",[minX,minY,maxX,maxY],"pixels",n);
}
exportFrames(frames,{outDir:process.argv[2],name:"okra",cols:4,pad:0,pivot:[8,29],delayMs:1000});
