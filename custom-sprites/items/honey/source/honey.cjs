'use strict';
const path=require('node:path'); const {Buf}=require(path.join(__dirname,'../../../../tools/art/codixel-pixel-art/scripts/pixel.cjs'));const {exportFrames}=require(path.join(__dirname,'../../../../tools/art/codixel-pixel-art/scripts/export.cjs'));
// Original 16x16 honey jar. The mark is a centred honey droplet; warm glass
// with upper-left highlight. Distinct squat shape and wooden stopper, not the existing jam bottle.
const pal={O:[72,43,32],D:[119,65,37],C:[175,112,57],L:[237,190,119],G:[255,187,56],A:[225,137,31],S:[172,84,25],H:[255,223,122],W:[255,245,188],B:[252,227,156],P:[210,130,37]};
const rows=[
'................',
'......OOOO......',
'.....OLLLCO.....',
'.....OLCCDO.....',
'....OOOOOOOO....',
'...OHHGGGGASO...',
'..OHWGGGGGAASO..',
'..OHHGBBDBBASO..',
'..OHAGBDDBBASO..',
'..OGAGBDDDBASO..',
'..OAGGBDPDBASO..',
'..OAGGBBDBBASO..',
'..OAGGGGGGASSO..',
'...OAAASSSSO....',
'....OOOOOOOO....',
'................'];
const b=new Buf(16,16);for(let y=0;y<16;y++){if(rows[y].length!==16)throw Error(`row ${y} ${rows[y].length}`);for(let x=0;x<16;x++){let c=pal[rows[y][x]];if(c)b.pset(x,y,c)}}
exportFrames([b],{outDir:process.argv[2],name:'honey-jar-v3',pivot:[8,8],staticFrame:0});
