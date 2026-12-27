import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";
import test from "node:test";
import {safeArtPath, pngDimensions, validatePack, readArtFolder, mountReadOnlyArt} from "./runtime.js";

// Synthetic PNG header. Full image frame validation is performed by Go.
const header = () => Uint8Array.from([
  137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 73, 72, 68, 82,
  0, 0, 0, 16, 0, 0, 0, 32, 8, 6, 0, 0, 0, 0, 0, 0, 0,
]);
const document = () => ({path: "Animals/Sample.png", bytes: header(), dimensions: [16, 32]});
const call = (fs, key, ...args) => new Promise((resolve, reject) =>
  fs[key](...args, (error, out) => error ? reject(error) : resolve(out)));

test("folder import bounds and restricts files to the approved artwork namespace", async () => {
  const bytes = header();
  const file = (path) => ({webkitRelativePath: path, size: bytes.length, arrayBuffer: async () => bytes.buffer});
  assert.equal((await readArtFolder([file("assets/Animals/Sample.png"), file("assets/private.txt")])).length, 1);
  assert.equal(safeArtPath("Animals/../../Users/secret.png"), false);
  assert.equal(safeArtPath("Animals\\secret.png"), false);
  assert.equal(safeArtPath("Other//Monsters.png"), false);
  await assert.rejects(readArtFolder([file("project/assets/Animals/Sample.png")]));
  assert.throws(() => validatePack([document(), document()]), /duplicate/);
  assert.throws(() => validatePack([{...document(), dimensions: [16, 16]}]), /metadata/);
  assert.throws(() => pngDimensions(bytes.slice(1)), /Invalid PNG/);
  const oversized = header(); oversized[18] = 17;
  assert.throws(() => pngDimensions(oversized), /dimensions/);
});

test("all forestry growth sheets are imported into the local read-only Trees mount", async () => {
  const registry = JSON.parse(await readFile(new URL("../content/river/objects.v1.json", import.meta.url), "utf8"));
  const stages = registry.sprites.filter(({id}) => id.startsWith("forestry."));
  assert.equal(stages.length, 6);
  const entries = await readArtFolder(stages.map(({path, source: [x, y, w, h]}) => {
    const bytes = header();
    const view = new DataView(bytes.buffer);
    view.setUint32(16, x + w);
    view.setUint32(20, y + h);
    return {webkitRelativePath: "assets/" + path, size: bytes.length, arrayBuffer: async () => bytes.buffer};
  }));
  assert.deepEqual(entries.map(({path}) => path), stages.map(({path}) => path));
  const names = ["fs", "path", "process"], prior = names.map((name) => globalThis[name]);
  try {
    mountReadOnlyArt(entries);
    const fs = globalThis.fs;
    for (const {path} of entries) {
      const full = "/cozyfarm-assets/" + path;
      const fd = await call(fs, "open", full, 0, 0);
      await call(fs, "close", fd);
      await assert.rejects(call(fs, "open", full, fs.constants.O_WRONLY, 0), {code: "EROFS"});
    }
  } finally {
    names.forEach((name, i) => {
      if (prior[i] === undefined) delete globalThis[name];
      else globalThis[name] = prior[i];
    });
  }
});

test("filesystem serves only imported PNG bytes and keeps the mount read-only", async () => {
  const names = ["fs", "path", "process"];
  const prior = names.map((name) => globalThis[name]);
  try {
    mountReadOnlyArt([document()]);
    const fs = globalThis.fs;
    const base = "/cozyfarm-assets/Animals";
    assert.deepEqual(await call(fs, "readdir", base), ["Sample.png"]);
    const fd = await call(fs, "open", base + "/Sample.png", 0, 0);
    const info = await call(fs, "fstat", fd);
    assert.equal(info.size, 33);
    const out = new Uint8Array(5);
    assert.equal(await call(fs, "read", fd, out, 0, 5, null), 5);
    assert.deepEqual([...out], [...header().slice(0, 5)]);
    assert.equal(await call(fs, "read", fd, out, 0, 5, 30), 3);
    await call(fs, "close", fd);
    await assert.rejects(call(fs, "fstat", fd), {code: "EBADF"});
    await assert.rejects(call(fs, "open", base + "/Sample.png", fs.constants.O_WRONLY, 0), {code: "EROFS"});
    await assert.rejects(call(fs, "open", "/Users/example/personal.png", 0, 0), {code: "ENOENT"});
  } finally {
    names.forEach((name, i) => {
      if (prior[i] === undefined) delete globalThis[name];
      else globalThis[name] = prior[i];
    });
  }
});

test("interior atlas paths remain in the user-owned read-only Buildings mount", async () => {
  // Metadata only, not licensed PNG bytes. Browser file input remains local.
  const atlases = [
    ["Buildings/House_Decor/Beds.png",112,192],
    ["Buildings/House_Decor/Chairs.png",224,448],
    ["Buildings/House_Decor/Tables.png",336,896],
    ["Buildings/House_Decor/Furniture_Other.png",192,352],
    ["Buildings/House_Decor/House_Plants.png",208,640],
    ["Buildings/House_Decor/Kitchen_Furniture.png",112,96],
    ["Buildings/Houses_Interiors/Interior_Walls.png",224,96],
    ["Buildings/Houses_Interiors/Wood_Floor_Tiles.png",128,128],
  ];
  const sources = atlases.map(([path,w,h]) => {
    const bytes=header();const view=new DataView(bytes.buffer);
    view.setUint32(16,w);view.setUint32(20,h);
    assert.ok(safeArtPath(path));
    return {webkitRelativePath:"assets/"+path,size:bytes.length,arrayBuffer:async()=>bytes.buffer};
  });
  const entries=await readArtFolder(sources);
  assert.equal(entries.length,8);
  const names=["fs","path","process"], prior=names.map(name=>globalThis[name]);
  try {
    mountReadOnlyArt(entries);
    const fs=globalThis.fs;
    for(const [path,w,h] of atlases){
      const full="/cozyfarm-assets/"+path;
      const fd=await call(fs,"open",full,0,0);
      const out=new Uint8Array(33);
      assert.equal(await call(fs,"read",fd,out,0,out.length,null),33);
      assert.deepEqual(pngDimensions(out),[w,h]);
      await call(fs,"close",fd);
      await assert.rejects(call(fs,"open",full,fs.constants.O_WRONLY,0),{code:"EROFS"});
    }
  } finally {
    names.forEach((name,i)=>{if(prior[i]===undefined)delete globalThis[name];else globalThis[name]=prior[i]});
  }
});

test("old cached art omits optional fauna; header-valid wrong sizes reach Go but bad headers fail import", async () => {
  const previous = validatePack([document()]);
  assert.equal(previous.length, 1);
  const oldBytes = previous[0].bytes.slice();
  const missing = "Animals/QA/OptionalFauna.png";
  const names = ["fs","path","process"], prior = names.map(name => globalThis[name]);
  try {
    mountReadOnlyArt(previous);
    await assert.rejects(call(globalThis.fs,"open","/cozyfarm-assets/"+missing,0,0),{code:"ENOENT"});
    // JS cannot know the authored expected atlas dimensions; accept the
    // well-formed header and leave exact sheet checking to Go's rooted loader.
    const wrong = {path:missing, bytes:header(), dimensions:[16,32]};
    assert.equal(validatePack([...previous,wrong]).length,2);
    mountReadOnlyArt([...previous,wrong]);
    const fs = globalThis.fs;
    const fd = await call(fs,"open","/cozyfarm-assets/"+missing,0,0);
    const bytes = new Uint8Array(33);
    assert.equal(await call(fs,"read",fd,bytes,0,33,null),33);
    await call(fs,"close",fd);
    assert.deepEqual(pngDimensions(bytes),[16,32]);
    const file = {webkitRelativePath:"assets/"+missing,size:32,arrayBuffer:async()=>header().slice(1).buffer};
    await assert.rejects(readArtFolder([file]),/Invalid PNG header/);
    assert.deepEqual(previous[0].bytes,oldBytes);
  } finally {
    names.forEach((name,i)=>{if(prior[i]===undefined)delete globalThis[name];else globalThis[name]=prior[i]});
  }
});
