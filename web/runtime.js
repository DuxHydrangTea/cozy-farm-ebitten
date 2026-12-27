// Browser-owned files only. Nothing from the folder picker is uploaded.
const ART_ROOT = "/cozyfarm-assets";
const GROUPS = new Set([
  "Animals", "Buildings", "Crops", "Icons", "NPCs (Premade)", "Other",
  "Outdoor decoration", "Player", "Tiles", "Trees", "Weather effects",
]);
const SAVE_LIMIT = 16 * 1024 * 1024;
const PACK_LIMIT = 64 * 1024 * 1024;
const TILE_LIMIT = 4096;
const MAX_FILES = 2048;
const PNG = [137, 80, 78, 71, 13, 10, 26, 10, 0, 0, 0, 13, 73, 72, 68, 82];

export function safeArtPath(path) {
  if (typeof path !== "string" || path.length > 512 || /[\u0000-\u001f\u007f\\:#?]/u.test(path)) {
    return false;
  }
  const pieces = path.split("/");
  return pieces.length >= 2 && GROUPS.has(pieces[0]) &&
    pieces.every((part) => part !== "" && part !== "." && part !== "..") &&
    /\.png$/i.test(pieces.at(-1));
}

export function pngDimensions(bytes) {
  if (!(bytes instanceof Uint8Array) || bytes.length < 33 || bytes.length > 8 * 1024 * 1024 ||
      !PNG.every((value, index) => value === bytes[index])) {
    throw new Error("Invalid PNG header or size.");
  }
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const w = data.getUint32(16);
  const h = data.getUint32(20);
  if (!w || !h || w > TILE_LIMIT || h > TILE_LIMIT || w * h > 4 * 1024 * 1024) {
    throw new Error("PNG dimensions are outside the gameplay sheet limit.");
  }
  return [w, h];
}

export function validatePack(entries) {
  if (!Array.isArray(entries) || !entries.length || entries.length > MAX_FILES) {
    throw new Error("Select the Cozy Farm assets directory, not the project or download directory.");
  }
  const names = new Set();
  let size = 0;
  for (const item of entries) {
    if (!item || !safeArtPath(item.path) || names.has(item.path)) {
      throw new Error("Invalid or duplicate path in the artwork folder.");
    }
    let dimensions;
    try { dimensions = pngDimensions(item.bytes); }
    catch (error) { throw new Error(item.path + ": " + error.message); }
    if (!Array.isArray(item.dimensions) || dimensions[0] !== item.dimensions[0] ||
        dimensions[1] !== item.dimensions[1]) {
      throw new Error("Invalid cached PNG metadata: " + item.path);
    }
    names.add(item.path);
    size += item.bytes.length;
    if (size > PACK_LIMIT) throw new Error("The selected artwork is too large (64 MiB maximum).");
  }
  return entries;
}

export async function readArtFolder(files) {
  const entries = [];
  let total = 0;
  for (const file of files) {
    const rel = file.webkitRelativePath || "";
    if (!rel.includes("/")) continue;
    const path = rel.slice(rel.indexOf("/") + 1);
    if (!safeArtPath(path)) continue;
    total += file.size;
    if (total > PACK_LIMIT || entries.length >= MAX_FILES || file.size > 8 * 1024 * 1024) {
      throw new Error("The selected artwork exceeds the import size limit.");
    }
    const bytes = new Uint8Array(await file.arrayBuffer());
    let dimensions;
    try { dimensions = pngDimensions(bytes); }
    catch (error) { throw new Error(path + ": " + error.message); }
    entries.push({path, bytes, dimensions});
  }
  return validatePack(entries);
}

function fileError(code) {
  return Object.assign(new Error(code), {code});
}

function pathResolve(...parts) {
  const result = [];
  for (const part of parts) {
    if (part.startsWith("/")) result.length = 0;
    for (const name of part.split("/")) {
      if (name === "..") result.pop();
      else if (name && name !== ".") result.push(name);
    }
  }
  return "/" + result.join("/");
}

// Go's fs_js uses the Node callback API. This small immutable mount is not a
// host filesystem, parser for archives, writable disk, or save implementation.
export function mountReadOnlyArt(entries, output = () => {}) {
  const nodes = new Map();
  const dirs = new Map();
  const handles = new Map();
  let nextFD = 3;
  let inode = 1;
  const addDir = (path) => {
    if (nodes.has(path)) {
      if (!dirs.has(path)) throw new Error("Conflicting artwork path.");
      return;
    }
    if (path !== "/") {
      const end = path.lastIndexOf("/");
      const parent = path.slice(0, end) || "/";
      addDir(parent);
      dirs.get(parent).push(path.slice(end + 1));
    }
    dirs.set(path, []);
    nodes.set(path, metadata(true, 0, inode++));
  };
  const metadata = (directory, size, ino) => ({
    dev: 1, ino, mode: directory ? 0o40555 : 0o100444, size,
    nlink: 1, uid: 0, gid: 0, rdev: 0, blksize: 4096,
    blocks: Math.ceil(size / 512), atimeMs: 0, mtimeMs: 0, ctimeMs: 0,
    isDirectory: () => directory,
  });
  addDir("/");
  addDir(ART_ROOT);
  for (const {path, bytes} of validatePack(entries)) {
    const full = ART_ROOT + "/" + path;
    if (nodes.has(full)) throw new Error("Conflicting artwork path.");
    const end = full.lastIndexOf("/");
    addDir(full.slice(0, end));
    dirs.get(full.slice(0, end)).push(full.slice(end + 1));
    nodes.set(full, {...metadata(false, bytes.length, inode++), bytes});
  }

  const lookup = (path) => nodes.get(pathResolve(path));
  const decoder = new TextDecoder();
  const userOutput = ({fd, bytes}) => output(fd, decoder.decode(bytes, {stream: true}));
  const readonly = (...args) => args.at(-1)(fileError("EROFS"));
  const constants = {
    O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128,
    O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536,
  };
  const stat = (path, callback) => {
    const node = lookup(path);
    if (!node) return callback(fileError("ENOENT"));
    callback(null, node);
  };
  globalThis.fs = {
    constants,
    stat, lstat: stat,
    open(path, flags, mode, callback) {
      if ((flags & ~constants.O_DIRECTORY) !== 0) return callback(fileError("EROFS"));
      const node = lookup(path);
      if (!node) return callback(fileError("ENOENT"));
      if ((flags & constants.O_DIRECTORY) && !node.isDirectory()) return callback(fileError("ENOTDIR"));
      const fd = nextFD++;
      handles.set(fd, {node, offset: 0});
      callback(null, fd);
    },
    close(fd, callback) {
      callback(handles.delete(fd) ? null : fileError("EBADF"));
    },
    fstat(fd, callback) {
      const handle = handles.get(fd);
      if (!handle) return callback(fileError("EBADF"));
      callback(null, handle.node);
    },
    readdir(path, callback) {
      const full = pathResolve(path);
      if (!nodes.has(full)) return callback(fileError("ENOENT"));
      const children = dirs.get(full);
      if (!children) return callback(fileError("ENOTDIR"));
      callback(null, children.slice().sort());
    },
    read(fd, dst, offset, length, position, callback) {
      const handle = handles.get(fd);
      if (!handle) return callback(fileError("EBADF"));
      if (handle.node.isDirectory()) return callback(fileError("EISDIR"));
      const start = position ?? handle.offset;
      if (!Number.isSafeInteger(start) || start < 0 || offset < 0 || length < 0 || offset + length > dst.length) {
        return callback(fileError("EINVAL"));
      }
      const bytes = handle.node.bytes.subarray(start, start + length);
      dst.set(bytes, offset);
      if (position === null) handle.offset += bytes.length;
      callback(null, bytes.length);
    },
    readlink(path, callback) { callback(fileError(lookup(path) ? "EINVAL" : "ENOENT")); },
    writeSync(fd, bytes) {
      if (fd === 1 || fd === 2) userOutput({fd, bytes});
      return bytes.length;
    },
    write(fd, bytes, offset, length, position, callback) {
      if (fd !== 1 && fd !== 2) return callback(fileError("EROFS"));
      callback(null, this.writeSync(fd, bytes.subarray(offset, offset + length)));
    },
    chmod: readonly, chown: readonly, fchmod: readonly, fchown: readonly,
    lchown: readonly, link: readonly, mkdir: readonly, rename: readonly,
    rmdir: readonly, symlink: readonly, truncate: readonly, unlink: readonly,
    utimes: readonly, fsync: readonly, ftruncate: readonly,
  };
  globalThis.path = {resolve: pathResolve};
  globalThis.process = {
    cwd: () => "/", chdir: () => { throw fileError("EROFS"); },
    getuid: () => -1, getgid: () => -1, geteuid: () => -1, getegid: () => -1,
    getgroups: () => [], pid: -1, ppid: -1, umask: () => 0o077,
  };
}

const failure = (kind, message) => Object.assign(new Error(message), {kind});
function errorKind(error) {
  const names = new Set(["QuotaExceededError", "SecurityError", "NotAllowedError"]);
  return error?.kind || (names.has(error?.name) ? "permission" : "storage");
}

function openDB(indexedDB, namespace, store) {
  return new Promise((resolve, reject) => {
    if (!indexedDB) {
      reject(failure("permission", "IndexedDB is not available in this browser."));
      return;
    }
    const request = indexedDB.open("cozy-farm:" + namespace + ":" + store, 1);
    let blocked = false;
    request.onupgradeneeded = () => request.result.createObjectStore(store);
    request.onblocked = () => {
      blocked = true;
      reject(failure("storage", "Close another Cozy Farm tab and try again."));
    };
    request.onerror = () => reject(request.error);
    request.onsuccess = () => {
      if (blocked) { request.result.close(); return; }
      request.result.onversionchange = () => request.result.close();
      resolve(request.result);
    };
  });
}

function transaction(db, store, mode, action) {
  return new Promise((resolve, reject) => {
    let result;
    let reason;
    const opts = mode === "readwrite" ? {durability: "strict"} : undefined;
    const tx = db.transaction(store, mode, opts);
    tx.oncomplete = () => resolve(result);
    tx.onabort = () => reject(reason || tx.error || failure("storage", "Storage transaction aborted."));
    const abort = (error) => {
      reason = error;
      tx.abort();
    };
    action(tx.objectStore(store), (value) => { result = value; }, abort);
  });
}

export async function artStore(indexedDB, namespace) {
  const store = "art";
  const db = await openDB(indexedDB, namespace, store);
  const key = "folder-v1";
  return {
    read: () => transaction(db, store, "readonly", (table, done, abort) => {
      const req = table.get(key);
      req.onsuccess = () => {
        try { done(req.result === undefined ? null : validatePack(req.result)); } catch (error) { abort(error); }
      };
    }),
    write: (entries) => transaction(db, store, "readwrite", (table) => {
      table.put(validatePack(entries), key);
    }),
    clear: () => transaction(db, store, "readwrite", (table) => table.delete(key)),
  };
}

function saveBytes(bytes, nullable) {
  if (bytes === null && nullable) return bytes;
  if (!(bytes instanceof Uint8Array) || !bytes.length || bytes.length > SAVE_LIMIT) {
    throw failure("protected", "Invalid or oversized browser save.");
  }
  return bytes;
}

function saveRecord(value) {
  if (value === undefined) return {primary: null, legacy: null, realtimeBackup: null};
  if (!value || typeof value !== "object") throw failure("protected", "Invalid browser save record.");
  const primary = saveBytes(value.primary, false);
  return {primary, legacy: saveBytes(value.legacy, true), realtimeBackup: saveBytes(value.realtimeBackup === undefined ? null : value.realtimeBackup, true)};
}

function equalBytes(a, b) {
  if (a === null || b === null) return a === b;
  return a.length === b.length && a.every((value, index) => value === b[index]);
}

export async function saveStore(indexedDB, namespace) {
  const store = "river";
  const db = await openDB(indexedDB, namespace, store);
  const key = "record-v1";
  return {
    read: () => transaction(db, store, "readonly", (table, done, abort) => {
      const req = table.get(key);
      req.onsuccess = () => {
        try { done(saveRecord(req.result)); } catch (error) { abort(error); }
      };
    }),
    save: (observed, next, newLegacy, newRealtime = null) => transaction(db, store, "readwrite", (table, done, abort) => {
      const req = table.get(key);
      req.onsuccess = () => {
        try {
          saveBytes(observed, true);
          saveBytes(next, false);
          saveBytes(newLegacy, true);
          saveBytes(newRealtime, true);
          const old = saveRecord(req.result);
          if (!equalBytes(old.primary, observed)) {
            abort(failure("conflict", "This farm changed in another tab. Reload before saving."));
            return;
          }
          if (newRealtime !== null && (!equalBytes(newRealtime, observed) ||
              (old.realtimeBackup !== null && !equalBytes(old.realtimeBackup, newRealtime)))) {
            abort(failure("protected", "Pre-realtime backup differs from the observed farm."));
            return;
          }
          table.put({primary: next, legacy: old.legacy ?? newLegacy,
            realtimeBackup: old.realtimeBackup ?? newRealtime}, key);
        } catch (error) { abort(error); }
      };
    }),
  };
}

export function installBrowserBridge(store, ready) {
  globalThis.cozyFarmBrowser = {
    ready,
    invoke(op, callback, ...args) {
      Promise.resolve().then(() => {
        switch (op) {
          case "read": return store.read();
          case "save": return store.save(...args);
          default: throw failure("protected", "Unknown save operation.");
        }
      }).then(
        (result) => callback(null, "", result ?? null),
        (error) => callback(errorKind(error), error?.message || String(error), null),
      );
    },
  };
}
