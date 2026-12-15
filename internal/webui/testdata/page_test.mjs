// ページ(app.js)を、DOM を模した環境の Node で動かして、ROM が実行されて画面に描かれることを確かめる。
//   node page_test.mjs <サーバーの URL>
const base = process.argv[2];
let failed = false;
const fail = (m) => { console.error('NG: ' + m); failed = true; };

const els = {};
const makeEl = (id) => ({
  id, hidden: false, textContent: '', className: '', value: '2', style: {}, width: 0, height: 0,
  classList: { toggle() {}, remove() {}, contains: () => false },
  getContext: () => ctx,
});
const puts = [];
const ctx = {
  createImageData: (w, h) => ({ width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }),
  putImageData: (img) => puts.push(Uint8ClampedArray.from(img.data)),
};
globalThis.document = {
  getElementById: (id) => (els[id] ||= makeEl(id)),
  title: '', body: { classList: { toggle() {}, remove() {}, contains: () => false } },
  documentElement: {}, addEventListener() {},
};
const listeners = {};
globalThis.addEventListener = (t, f) => { (listeners[t] ||= []).push(f); };
Object.defineProperty(globalThis, 'navigator', { value: { getGamepads: () => [] }, configurable: true });
globalThis.location = { href: base };
const realFetch = fetch;
globalThis.fetch = (u, o) => realFetch(new URL(u, base), o);
let rafCb = null;
globalThis.requestAnimationFrame = (cb) => { rafCb = cb; };
const timers = [];
globalThis.setInterval = (f) => { timers.push(f); return 0; };

await import(new URL('../app.js', import.meta.url));
// 起動(wasm の読み込み・ROM の取得)が終わるのを待つ
for (let i = 0; i < 100 && !rafCb; i++) await new Promise((r) => setTimeout(r, 20));
if (!rafCb) { fail('メインループが始まらない'); process.exit(1); }

// 60Hz で 30 フレームぶん進める
let now = 1000;
for (let i = 0; i < 40; i++) { now += 1000 / 60; const cb = rafCb; cb(now); }

if (!puts.length) fail('画面に何も描かれない');
else {
  const last = puts[puts.length - 1];
  let lit = 0;
  for (let i = 0; i < last.length; i += 4) if (last[i] | last[i + 1] | last[i + 2]) lit++;
  if (lit < 500) fail('描かれた点が少ない: ' + lit);
  let white = 0;
  for (let i = 0; i < last.length; i += 4) if (last[i] > 200 && last[i + 1] > 200 && last[i + 2] > 200) white++;
  if (white < 200) fail('白い文字が白く描かれていない(色の並びが違う?): ' + white);
  if (last[3] !== 255) fail('アルファが不透明でない');
  console.log('描画 ' + puts.length + ' 回、点灯 ' + lit + ' 画素');
}
if (els.status.className !== 'ok' || !els.status.textContent.includes('実行中')) fail('状態表示: ' + els.status.className + ' ' + els.status.textContent);
if (els.name.textContent !== 'game') fail('名前: ' + els.name.textContent);

// キー入力が通ること(例外にならない)
for (const f of listeners.keydown || []) f({ code: 'ArrowRight', preventDefault() {}, repeat: false });
for (let i = 0; i < 3; i++) { now += 17; rafCb(now); }
for (const f of listeners.keyup || []) f({ code: 'ArrowRight', preventDefault() {} });

process.exit(failed ? 1 : 0);
