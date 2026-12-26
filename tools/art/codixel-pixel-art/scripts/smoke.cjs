"use strict";
const P = require("./pixel.cjs");
const { exportFrames } = require("./export.cjs");
if (process.argv.length !== 3) {
  console.error("Usage: node scripts/smoke.cjs <new-output-directory>");
  process.exit(2);
}
// Original copper wind bell: six poses around a fixed hook.
const frames = [0,1,2,0,-2,-1].map((s,i) => {
  const b = new P.Buf(24,24);
  const outline = [58,42,50], shade = [117,64,64], copper = [189,106,72];
  const light = [239,169,102], ring = [115,170,148], cord = [81,108,109];
  b.line(11,2,12,2,ring); b.line(10,3,10,4,ring);
  b.line(13,3,13,4,ring); b.line(11,5,12,5,ring);
  b.line(11,6,11+s,8,cord);
  const offset = ([x,y]) => [x+s,y];
  b.poly([[9,8],[13,8],[15,10],[16,14],[18,16],[18,18],[5,18],[5,16],[7,14],[8,10]].map(offset),outline);
  b.poly([[10,9],[13,9],[14,11],[15,15],[17,17],[6,17],[8,15],[9,11]].map(offset),copper);
  b.line(9+s,12,8+s,15,light); b.line(10+s,10,12+s,10,light);
  b.line(14+s,13,15+s,16,shade); b.line(7+s,17,16+s,17,light);
  const clapper = 11 + 2*s + (i === 3 ? 1 : 0);
  b.line(11+s,18,clapper,20,cord);
  b.rect(clapper-1,20,clapper+2,22,outline);
  b.pset(clapper,20,light);
  return b;
});
exportFrames(frames,{outDir:process.argv[2],name:"copper-windbell",cols:3,
  delayMs:[100,90,110,100,110,90],pivot:[11,3],staticFrame:0});
