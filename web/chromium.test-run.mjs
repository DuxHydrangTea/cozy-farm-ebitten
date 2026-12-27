import assert from "node:assert/strict";
import {createHash} from "node:crypto";
import {createServer} from "node:http";
import {spawn} from "node:child_process";
import {readFile, mkdir, mkdtemp, writeFile} from "node:fs/promises";
import {join} from "node:path";
import {setTimeout as wait} from "node:timers/promises";

const [dist, assets, chrome, artifacts] = process.argv.slice(2);
if (!dist || !assets || !chrome || !artifacts) throw new Error("Usage: node chromium.test-run.mjs DIST ASSETS CHROME ARTIFACTS");
await mkdir(artifacts, {recursive: true});
const profile = await mkdtemp(join(artifacts, "profile-"));
const allowed = new Map([
  ["/", ["index.html", "text/html"]], ["/index.html", ["index.html", "text/html"]],
  ["/main.js", ["main.js", "text/javascript"]], ["/runtime.js", ["runtime.js", "text/javascript"]],
  ["/wasm_exec.js", ["wasm_exec.js", "text/javascript"]], ["/styles.css", ["styles.css", "text/css"]],
  ["/cozyfarm.wasm", ["cozyfarm.wasm", "application/wasm"]],
]);
let manifest;
try {
  // For deployment candidates exercise the exact manifest and SRI from the
  // package builder; never regenerate hashes that could hide a bad bundle.
  manifest = JSON.parse(await readFile(join(dist, "build.json"), "utf8"));
} catch (error) {
  if (error.code !== "ENOENT") throw error;
  // Local development builds have no manifest.
  manifest = {revision: "0000000000000000000000000000000000000000", format: "cozy-farm-web-code-only-v1", files: {}};
  for (const name of ["cozyfarm.wasm", "wasm_exec.js"]) {
    const bytes = await readFile(join(dist, name));
    manifest.files[name] = {bytes: bytes.length, sha256: createHash("sha256").update(bytes).digest("hex")};
  }
}
const requests = [];
const web = createServer(async (req, res) => {
  requests.push([req.method, req.url]);
  const pathname = new URL(req.url, "http://127.0.0.1").pathname;
  if (req.method === "GET" && pathname === "/build.json") {
    res.writeHead(200, {"Content-Type": "application/json"}).end(JSON.stringify(manifest));
    return;
  }
  const entry = allowed.get(pathname);
  if (req.method !== "GET" || !entry) { res.writeHead(404).end(); return; }
  try { res.writeHead(200, {"Content-Type": entry[1]}).end(await readFile(join(dist, entry[0]))); }
  catch (e) { res.end(String(e)); }
});
await new Promise((done) => web.listen(0, "127.0.0.1", done));
const uri = "http://127.0.0.1:" + web.address().port + "/";
const browser = spawn(chrome, [
  "--headless=new", "--remote-debugging-port=0", "--enable-unsafe-swiftshader",
  "--no-first-run", "--no-default-browser-check", "--disable-background-timer-throttling",
  "--disable-renderer-backgrounding", "--window-size=1280,800", "--user-data-dir="+profile, "about:blank",
], {windowsHide: true, stdio: ["ignore", "ignore", "pipe"]});
let dump = "";
browser.stderr.on("data", (buf) => { dump += buf.toString(); });
let port;
for (let i = 0; i < 50 && !port; i++) {
  port = /^DevTools listening on ws:\/\/127\.0\.0\.1:(\d+)\//m.exec(dump)?.[1];
  if (!port) await wait(200);
}
if (!port) {
  browser.kill();
  browser.stderr.destroy();
  web.closeAllConnections();
  web.close();
  throw new Error("Chrome did not start: " + dump);
}
const client = async (target) => {
  const ws = new WebSocket(target.webSocketDebuggerUrl);
  const log = [];
  const pending = new Map();
  let seq = 0;
  await new Promise((done, reject) => {ws.addEventListener("open", done); ws.addEventListener("error", reject);});
  ws.addEventListener("message", ({data}) => {
    const reply = JSON.parse(data);
    if (reply.id) {
      const {done, reject} = pending.get(reply.id);
      pending.delete(reply.id);
      if (reply.error) reject(new Error(JSON.stringify(reply.error)));
      else done(reply.result);
    }
    if (reply.method === "Runtime.exceptionThrown") {
      const e = reply.params.exceptionDetails;
      log.push(e.exception?.description || e.text);
    }
    if (reply.method === "Runtime.consoleAPICalled" && reply.params.type === "error") {
      log.push(reply.params.args.map((a) => a.value ?? a.description).join(" "));
    }
  });
  const call = (method, params = {}) => new Promise((done, reject) => {
    const id = ++seq; pending.set(id, {done, reject}); ws.send(JSON.stringify({id, method, params}));
  });
  const value = async (expression) => {
    const x = await call("Runtime.evaluate", {expression, returnByValue: true, awaitPromise: true});
    if (x.exceptionDetails) throw new Error(x.exceptionDetails.exception?.description || x.exceptionDetails.text);
    return x.result.value;
  };
  const until = async (expression, timeout = 40000, allowError = false) => {
    const end = Date.now() + timeout;
    while (Date.now() < end) {
      try { if (await value(expression)) return; } catch {}
      const problem = await value("document.querySelector('#error:not([hidden])')?.textContent || ''").catch(()=>null);
      if (problem && !allowError) throw new Error(problem + "; " + log.join(" | "));
      await wait(200);
    }
    throw new Error("Timeout: "+expression+"; "+(await value("document.body.innerText"))+"; "+log.join("\n"));
  };
  const click = async (selector) => {
    const {x, y} = await value("(()=>{const b=document.querySelector("+JSON.stringify(selector)+").getBoundingClientRect();return {x:b.x+b.width/2,y:b.y+b.height/2}})()");
    await call("Input.dispatchMouseEvent",{type:"mousePressed",x,y,button:"left",clickCount:1});
    await call("Input.dispatchMouseEvent",{type:"mouseReleased",x,y,button:"left",clickCount:1});
  };
  const key = async (key, code, vk) => {
    await call("Input.dispatchKeyEvent",{type:"keyDown",key,code,windowsVirtualKeyCode:vk});
    await wait(key === "w" ? 450 : 120);
    await call("Input.dispatchKeyEvent",{type:"keyUp",key,code,windowsVirtualKeyCode:vk});
  };
  await call("Runtime.enable");
  return {call,value,until,click,key,log,close:()=>ws.close()};
};
const allClients = [];
const storeRead = "(async()=>{const m=await import('./runtime.js');const s=await m.saveStore(indexedDB,'/');return (await s.read()).primary?JSON.parse(new TextDecoder().decode((await s.read()).primary)):null;})()";
try {
  const tabs = await (await fetch("http://127.0.0.1:"+port+"/json/list")).json();
  const tab = await client(tabs[0]);
  allClients.push(tab);
  await tab.call("Page.navigate",{url:uri});
  await tab.until("document.querySelector('#art') && !document.querySelector('#art').disabled");
  const tree = await tab.call("DOM.getDocument");
  const input = await tab.call("DOM.querySelector",{nodeId:tree.root.nodeId,selector:"#art"});
  await tab.call("DOM.setFileInputFiles",{nodeId:input.nodeId,files:[assets]});
  await tab.until("!document.querySelector('#play').disabled",90000);
  console.log("IMPORTED "+await tab.value("document.querySelector('#status').textContent"));
  await tab.click("#play");
  await tab.until("document.querySelector('canvas')?.width>0",90000);
  await wait(1800);
  const launchShot = await tab.call("Page.captureScreenshot",{format:"png"});
  await writeFile(join(artifacts,"browser-launch.png"),Buffer.from(launchShot.data,"base64"));
  await tab.call("Runtime.evaluate",{expression:"document.querySelector('canvas')?.focus()"});
  await tab.key("F5","F5",116);
  await tab.until("(async()=>!!(await ("+storeRead+")))()");
  const save = await tab.value(storeRead);
  assert.ok(save);
  console.log("GAME SAVE "+ JSON.stringify({keys:Object.keys(save).length, minutes:save.Minutes, coins:save.Coins}));
  const ss = await tab.call("Page.captureScreenshot",{format:"png"});
  await writeFile(join(artifacts,"browser-saved.png"),Buffer.from(ss.data,"base64"));
  await tab.call("Page.reload");
  await tab.until("document.querySelector('#play') && !document.querySelector('#play').disabled");
  assert.deepEqual(await tab.value(storeRead),save);
  console.log("RELOAD preserved full game save and asset cache.");
  await tab.click("#play");
  await tab.until("document.querySelector('canvas')?.width>0",90000);
  const peer = await client(await (await fetch("http://127.0.0.1:"+port+"/json/new?"+encodeURIComponent(uri),{method:"PUT"})).json());
  allClients.push(peer);
  await peer.until("document.querySelector('#play') && !document.querySelector('#play').disabled");
  await peer.click("#play");
  await peer.until("document.querySelector('canvas')?.width>0",90000);
  await wait(1300);
  await tab.call("Page.bringToFront");
  await tab.call("Runtime.evaluate",{expression:"document.querySelector('canvas')?.focus()"});
  assert.equal(await tab.value("document.activeElement.tagName"),"CANVAS");
  await wait(550);
  await tab.key("w","KeyW",87);
  await tab.key("F5","F5",116);
  const expected = JSON.stringify(save.Player);
  await tab.until("(async()=>JSON.stringify((await ("+storeRead+")).Player)!=="+JSON.stringify(expected)+")()",12000);
  const moved = await tab.value(storeRead);
  assert.notDeepEqual(moved.Player,save.Player);
  console.log("KEYBOARD movement saved after focus transfer: "+expected+" → "+JSON.stringify(moved.Player));
  await peer.call("Page.bringToFront");
  await peer.call("Runtime.evaluate",{expression:"document.querySelector('canvas')?.focus()"});
  await wait(550);
  await peer.key("F5","F5",116);
  await wait(650);
  assert.deepEqual(await peer.value(storeRead),moved);
  const conflict = await peer.call("Page.captureScreenshot",{format:"png"});
  await writeFile(join(artifacts,"browser-conflict.png"),Buffer.from(conflict.data,"base64"));
  console.log("OLDER PLAYING TAB could not overwrite newer in-game progress.");
  const crossTab = await tab.value(String.raw`(async()=>{
    const {saveStore}=await import('./runtime.js');
    const s=await saveStore(indexedDB,'qa-stale');
    const a=await s.read();
    window.__stale=a.primary;
    await s.save(a.primary,new Uint8Array([1]),null);
    return (await s.read()).primary[0]===1;
  })()`);
  assert.equal(crossTab,true);
  assert.equal(await peer.value(String.raw`(async()=>{
    const {saveStore}=await import('./runtime.js');
    const s=await saveStore(indexedDB,'qa-stale');
    const fromSecondTab=await s.read();
    await s.save(fromSecondTab.primary,new Uint8Array([2]),null);
    try { await s.save(new Uint8Array([1]),new Uint8Array([3]),null); }
    catch(e) { return e.kind==='conflict' && (await s.read()).primary[0]===2; }
    return false;
  })()`),true);
  console.log("CROSS-TAB CAS rejected stale observed save without replacing the winner.");

  assert.equal(await tab.value(String.raw`(async()=>{
    const {saveStore}=await import('./runtime.js');
    const s=await saveStore(indexedDB,'qa-realtime-backup');
    const v1=new Uint8Array([1,2]), v9=new Uint8Array([9,2]), v10=new Uint8Array([10,2]);
    await s.save(null,v1,null);
    await s.save(v1,v9,v1); // existing legacy-format 3-arg caller
    const before=await s.read();
    if(before.realtimeBackup!==null||before.legacy[0]!==1) return false;
    try {await s.save(v9,v10,null,v1); return false;} catch(e) {if(e.kind!=='protected')return false;}
    if((await s.read()).primary[0]!==9) return false;
    await s.save(v9,v10,null,v9);
    try {await s.save(v9,new Uint8Array([88]),null,v9);return false;} catch(e){if(e.kind!=='conflict')return false;}
    await s.save(v10,new Uint8Array([10,3]),null);
    const after=await s.read();
    return after.primary[1]===3&&after.legacy[0]===1&&after.realtimeBackup[0]===9&&after.realtimeBackup[1]===2;
  })()`),true);
  console.log("REALTIME BACKUP CAS preserved both pre-upgrade byte archives through 3/4-argument browser writes.");

  await tab.call("Page.bringToFront");
  await tab.call("Runtime.evaluate",{expression:"document.querySelector('canvas')?.focus()"});
  await wait(350);
  await tab.key("i","KeyI",73);
  await tab.key("ArrowRight","ArrowRight",39);
  await tab.key("ArrowRight","ArrowRight",39);
  await tab.key("ArrowDown","ArrowDown",40);
  await tab.key("Enter","Enter",13);
  await tab.key("ArrowRight","ArrowRight",39);
  await tab.key("Enter","Enter",13);
  await tab.until("document.querySelector('#play') && !document.querySelector('#play').disabled && !document.querySelector('canvas')");
  const afterExit = await tab.value(storeRead);
  assert.equal(afterExit.Player.X,moved.Player.X);
  assert.ok(Math.abs(afterExit.Player.Y - moved.Player.Y) < 4); // movement inertia can settle after F5
  await tab.click("#play");
  await tab.until("document.querySelector('canvas')?.width>0",90000);
  console.log("SAVE AND EXIT reloaded the launcher and started a fresh Ebitengine session.");
  await tab.value((async()=>{
    const {artStore}=await import("./runtime.js");
    const store=await artStore(indexedDB,"/");
    const pack=await store.read();
    await store.write(pack.slice(0,1));
  }).toString().replace(/^/,"(")+")()");
  const incomplete = await client(await (await fetch("http://127.0.0.1:"+port+"/json/new?"+encodeURIComponent(uri),{method:"PUT"})).json());
  allClients.push(incomplete);
  await incomplete.until("document.querySelector('#play') && !document.querySelector('#play').disabled");
  await incomplete.click("#play");
  await incomplete.until("!document.querySelector('#error').hidden",90000,true);
  assert.match(await incomplete.value("document.querySelector('#error').textContent"),/no such file|assets|PNG/i);
  assert.deepEqual(await incomplete.value(storeRead),afterExit);
  console.log("MISSING ART prevented launch and did not change the prior saved farm.");
  assert.ok(requests.every(([method,url])=>method==="GET" && (allowed.has(url.split("?")[0]) || ["/build.json","/favicon.ico"].includes(url))));
  console.log("HTTP requests solely static launcher and WASM. No local artwork was uploaded.");
  if (tab.log.length) console.log("Browser log:\n"+tab.log.join("\n"));
  console.log("E2E PASS "+uri);
} finally {
  if (allClients.length) {
    // Ask the isolated browser to exit normally so its storage and child
    // processes are closed; Browser.close may drop the CDP reply.
    await Promise.race([
      allClients[0].call("Browser.close").catch(() => {}),
      wait(1000),
    ]);
  }
  for (const t of allClients) t.close();
  if (browser.exitCode === null) browser.kill();
  browser.stderr.destroy();
  web.closeAllConnections();
  await new Promise((done) => web.close(done));
}
