"use strict";
const fs = require("node:fs");
const path = require("node:path");
const P = require("./pixel.cjs");

function bounded(n, min, max, label) {
  if (!Number.isInteger(n) || n < min || n > max) throw new Error(label + " out of range");
  return n;
}

function exportFrames(frames, { outDir, name, cols, pad = 0, delayMs = 100, staticFrame, pivot } = {}) {
  if (typeof outDir !== "string" || !outDir || typeof name !== "string" || !/^[a-z0-9][a-z0-9-]{0,59}$/.test(name)) {
    throw new Error("Specify a new output directory and a lowercase asset label.");
  }
  if (!Array.isArray(frames)) throw new Error("Frames must be an array.");
  const count = bounded(frames.length, 1, 32, "Frame count");
  if (!frames.every(f => f instanceof P.Buf)) throw new Error("Expected Codixel buffers.");
  const w = bounded(frames[0].w, 1, 256, "Frame width");
  const h = bounded(frames[0].h, 1, 256, "Frame height");
  if (!frames.every(f => f.w === w && f.h === h && f.px.length === w * h && f.px.some(c => c >>> 24))) {
    throw new Error("Frames must be nonempty and share dimensions.");
  }
  cols = bounded(cols ?? Math.min(8, count), 1, count, "Columns");
  bounded(pad, 0, 16, "Padding");
  if (staticFrame !== undefined) bounded(staticFrame, 0, count - 1, "Static frame");
  if (pivot !== undefined && (!Array.isArray(pivot) || pivot.length !== 2
    || !pivot.every((p, i) => Number.isInteger(p) && p >= 0 && p <= (i ? h : w)))) {
    throw new Error("Pivot must be a pair of integer coordinates on the frame grid.");
  }
  const delays = Array.isArray(delayMs) ? delayMs.slice() : Array(count).fill(delayMs);
  if (delays.length !== count || delays.some(d => !Number.isInteger(d) || d < 20 || d > 60000 || d % 10)) {
    throw new Error("Frame delays must be 10 ms multiples, 20–60000 ms.");
  }
  const packed = P.pack(frames, { cols, pad });
  const scale = Math.max(1, Math.min(4, Math.floor(96 / Math.max(w, h))));
  const preview = P.sheet(frames.map((buf, i) => ({ buf, label: (i + 1) + " / " + count })),
    { cols: Math.min(6, count), scale });
  const image = name + (count > 1 ? "-sheet" : "") + ".png";
  const meta = { image, frame: packed.frame,
    ...(count > 1 ? { delayMs: delays, durationMs: delays.reduce((a,b) => a+b,0) } : {}),
    ...(pivot === undefined ? {} : { pivot }),
    ...(staticFrame === undefined ? {} : { staticFrame }) };
  const png = P.png(packed), previewPng = P.png(preview);
  const gif = count > 1 ? P.gif(frames, { delay: delays, scale, loop: 0 }) : null;
  fs.mkdirSync(outDir);
  const write = (file, bytes) => fs.writeFileSync(path.join(outDir, file), bytes, { flag: "wx" });
  write(image, png);
  write(name + "-preview.png", previewPng);
  if (gif) write(name + "-preview.gif", gif);
  if (staticFrame !== undefined) write(name + "-static.png", P.png(frames[staticFrame]));
  write(name + ".json", JSON.stringify(meta, null, 2) + "\n");
  return meta;
}

module.exports = { exportFrames };
