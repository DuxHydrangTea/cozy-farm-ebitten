import {artStore, mountReadOnlyArt, readArtFolder, saveStore, installBrowserBridge} from "./runtime.js";

const form = document.querySelector("main");
const picker = document.querySelector("#art");
const start = document.querySelector("#play");
const forget = document.querySelector("#forget");
const status = document.querySelector("#status");
const errorBox = document.querySelector("#error");
const namespace = new URL(".", location.href).pathname;
let entries;
let art;
let running = false;
let fatalLog = "";
let reloadRequired = false;

function report(message, error = false) {
  status.textContent = error ? "" : message;
  errorBox.textContent = error ? message : "";
  errorBox.hidden = !error;
}

function buttons() {
  picker.disabled = running;
  start.disabled = running || !entries;
  forget.disabled = running || !entries;
}

try {
  art = await artStore(indexedDB, namespace);
  entries = await art.read();
  if (entries) report(entries.length + " ảnh đã lưu riêng trong trình duyệt này.");
  else report("Chưa chọn thư mục ảnh.");
} catch (error) {
  report("Không đọc được bộ ảnh đã lưu: " + error.message, true);
}
buttons();

picker.addEventListener("change", async () => {
  if (!picker.files.length || running) return;
  running = true;
  buttons();
  report("Đang đọc và kiểm tra ảnh trên thiết bị…");
  try {
    const next = await readArtFolder(picker.files);
    art ??= await artStore(indexedDB, namespace);
    await art.write(next);
    entries = next;
    report(entries.length + " ảnh đã lưu riêng trong trình duyệt này.");
  } catch (error) {
    report("Không nhập được ảnh: " + error.message, true);
  } finally {
    picker.value = "";
    running = false;
    buttons();
  }
});

forget.addEventListener("click", async () => {
  if (running || !art) return;
  running = true;
  buttons();
  try {
    await art.clear();
    entries = null;
    report("Đã bỏ ảnh lưu trên trình duyệt. Tiến độ nông trại không bị xoá.");
  } catch (error) {
    report(error.message, true);
  } finally {
    running = false;
    buttons();
  }
});

// Keep the game's original function keys (especially F5 save). Browser
// refresh still works from the toolbar or Ctrl+R; exit the game in its menu
// to save before leaving whenever necessary.
window.addEventListener("keydown", (event) => {
  if (running && form.hidden && !event.ctrlKey && !event.metaKey &&
      ["F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", " ", "ArrowUp", "ArrowDown"].includes(event.key)) {
    event.preventDefault();
  }
}, {capture: true});

async function webKernel() {
  const response = await fetch("./build.json", {cache: "no-store"});
  let manifest;
  if (response.ok) {
    manifest = await response.json();
    if (!manifest || manifest.format !== "cozy-farm-web-code-only-v1" ||
        !/^[0-9a-f]{40}$/.test(manifest.revision)) {
      throw new Error("Metadata phiên bản web không hợp lệ.");
    }
    for (const name of ["cozyfarm.wasm", "wasm_exec.js"]) {
      const entry = manifest.files?.[name];
      if (!entry || !/^[0-9a-f]{64}$/.test(entry.sha256) || !Number.isSafeInteger(entry.bytes) || entry.bytes <= 0) {
        throw new Error("Thiếu checksum của " + name + ".");
      }
    }
  } else if (response.status !== 404 || !["localhost", "127.0.0.1", "[::1]"].includes(location.hostname)) {
    throw new Error("Không tải được metadata phiên bản (" + response.status + ").");
  }
  const suffix = manifest ? "?rev=" + manifest.revision : "";
  const glue = document.createElement("script");
  glue.src = "./wasm_exec.js" + suffix;
  if (manifest) {
    const hex = manifest.files["wasm_exec.js"].sha256;
    glue.integrity = "sha256-" + btoa(String.fromCharCode(...hex.match(/../g).map((c) => parseInt(c, 16))));
  }
  const scriptReady = new Promise((resolve, reject) => {
    glue.onload = resolve;
    glue.onerror = () => reject(new Error("Không tải được Go runtime đúng phiên bản. Tải lại trang và thử lại."));
    document.head.append(glue);
  });
  const wasmReady = (async () => {
    const res = await fetch("./cozyfarm.wasm" + suffix, {cache: "no-store"});
    if (!res.ok) throw new Error("Không tải được bản game (" + res.status + ").");
    const bytes = await res.arrayBuffer();
    if (manifest) {
      const entry = manifest.files["cozyfarm.wasm"];
      const digest = await crypto.subtle.digest("SHA-256", bytes);
      const actual = Array.from(new Uint8Array(digest), (x) => x.toString(16).padStart(2, "0")).join("");
      if (bytes.byteLength !== entry.bytes || actual !== entry.sha256) {
        throw new Error("Bản game đang cập nhật. Tải lại trang và thử lại.");
      }
    }
    return bytes;
  })();
  try {
    const [, binary] = await Promise.all([scriptReady, wasmReady]);
    if (typeof Go !== "function") throw new Error("Thiếu Go WebAssembly loader.");
    return binary;
  } finally { glue.remove(); }
}
start.addEventListener("click", async () => {
  if (!entries || running) return;
  if (reloadRequired) { location.reload(); return; }
  running = true;
  buttons();
  report("Đang tải trò chơi…");
  let booted = false;
  let restarting = false;
  let code = 0;
  fatalLog = "";
  try {
    mountReadOnlyArt(entries, (fd, output) => {
      if (fd === 2) fatalLog = (fatalLog + output).slice(-4096);
      (fd === 2 ? console.error : console.log)(output);
    });
    const store = await saveStore(indexedDB, namespace);
    installBrowserBridge(store, () => {
      booted = true;
      report("Đang khởi tạo nông trại…");
    });
    const bytes = await webKernel();
    const go = new Go();
    go.exit = (status) => { code = status; };
    const binary = await WebAssembly.instantiate(bytes, go.importObject);
    // Ebitengine owns and sizes its canvas from the document body.
    form.hidden = true;
    document.body.classList.add("playing");
    reloadRequired = true;
    await go.run(binary.instance);
    if (code) throw new Error(fatalLog.trim() || "Game đã dừng (" + code + ").");
    if (booted) {
      // Ebitengine installs page-level handlers. Start a fresh document
      // after save-and-exit rather than reusing a stopped Go runtime.
      restarting = true;
      location.reload();
      return;
    }
    report("Game chưa khởi động.");
  } catch (error) {
    report("Không mở được nông trại: " + error.message, true);
  } finally {
    if (!restarting) {
      if (reloadRequired) {
        // The terminated Go instance may still have canvas focus/resize
        // listeners. Leave that canvas in place until the document reloads.
        document.body.classList.add("launch-failure");
        start.textContent = "Tải lại trang";
      } else {
        document.body.classList.remove("playing");
      }
      form.hidden = false;
      running = false;
      buttons();
    }
  }
});
