import assert from "node:assert/strict";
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
