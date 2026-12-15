// blc run のページ。LakeSnes(WebAssembly)で ROM を実行して、canvas に描く。
const WIDTH = 512, TOP = 16, ROWS = 448; // 画面は 512x448(縦は 16 行目から)

const $ = (id) => document.getElementById(id);
const canvas = $('canvas'), ctx = canvas.getContext('2d');
canvas.width = WIDTH; canvas.height = ROWS;
const image = ctx.createImageData(WIDTH, ROWS);
const out32 = new Uint32Array(image.data.buffer);

let emu = null, mem = null, running = true, version = -1, romLoaded = false;

// ---- WebAssembly の読み込み ----
async function loadEmu() {
  const resp = await fetch('lakesnes.wasm');
  const wasi = {
    // コアは起動時のメッセージを printf する。標準出力は捨てる(書いたことにする)
    fd_write(fd, iovs, n, nwritten) {
      const dv = new DataView(emu.memory.buffer);
      let total = 0;
      for (let i = 0; i < n; i++) total += dv.getUint32(iovs + i * 8 + 4, true);
      dv.setUint32(nwritten, total, true);
      return 0;
    },
  };
  const imports = { wasi_snapshot_preview1: new Proxy(wasi, { get: (t, k) => t[k] || (() => 0) }) };
  const { instance } = await WebAssembly.instantiate(await resp.arrayBuffer(), imports);
  emu = instance.exports;
  emu._initialize();
}

async function loadRom() {
  const resp = await fetch('rom.sfc?' + Date.now());
  if (!resp.ok) { romLoaded = false; return false; }
  const rom = new Uint8Array(await resp.arrayBuffer());
  const p = emu.blanc_alloc(rom.length);
  new Uint8Array(emu.memory.buffer, p, rom.length).set(rom);
  romLoaded = emu.blanc_load(p, rom.length) === 1;
  return romLoaded;
}

// ---- 描画 ----
function draw() {
  const px = new Uint32Array(emu.memory.buffer, emu.blanc_pixels() + TOP * WIDTH * 4, WIDTH * ROWS);
  for (let i = 0; i < px.length; i++) out32[i] = px[i] | 0xFF000000; // 先頭バイトの X を不透明にする
  ctx.putImageData(image, 0, 0);
}

// ---- 入力(SNES のシリアル順:bit0 = B, Y, Select, Start, 上, 下, 左, 右, A, X, L, R)----
const KEYS = {
  KeyZ: 1 << 0, KeyA: 1 << 1, ShiftRight: 1 << 2, ShiftLeft: 1 << 2, Enter: 1 << 3,
  ArrowUp: 1 << 4, ArrowDown: 1 << 5, ArrowLeft: 1 << 6, ArrowRight: 1 << 7,
  KeyX: 1 << 8, KeyS: 1 << 9, KeyQ: 1 << 10, KeyW: 1 << 11,
};
let keyState = 0;
addEventListener('keydown', (e) => {
  if (e.code in KEYS) { keyState |= KEYS[e.code]; e.preventDefault(); return; }
  if (e.repeat || e.ctrlKey || e.metaKey || e.altKey) return;
  if (e.code === 'KeyP') togglePause();
  else if (e.code === 'KeyR') doReset();
  else if (e.code === 'KeyF') toggleFull();
});
addEventListener('keyup', (e) => { if (e.code in KEYS) { keyState &= ~KEYS[e.code]; e.preventDefault(); } });
addEventListener('blur', () => { keyState = 0; });

function padState() {
  let s = keyState;
  const pad = (navigator.getGamepads ? navigator.getGamepads() : []).find((p) => p && p.connected);
  if (pad) {
    const b = (i) => pad.buttons[i] && pad.buttons[i].pressed;
    // 標準配置:0 = 下ボタン(B)、1 = 右(A)、2 = 左(Y)、3 = 上(X)、4/5 = L/R、8 = Select、9 = Start、12-15 = 十字
    if (b(0)) s |= 1 << 0; if (b(2)) s |= 1 << 1; if (b(8)) s |= 1 << 2; if (b(9)) s |= 1 << 3;
    if (b(12)) s |= 1 << 4; if (b(13)) s |= 1 << 5; if (b(14)) s |= 1 << 6; if (b(15)) s |= 1 << 7;
    if (b(1)) s |= 1 << 8; if (b(3)) s |= 1 << 9; if (b(4)) s |= 1 << 10; if (b(5)) s |= 1 << 11;
    const x = pad.axes[0] || 0, y = pad.axes[1] || 0;
    if (y < -0.5) s |= 1 << 4; if (y > 0.5) s |= 1 << 5; if (x < -0.5) s |= 1 << 6; if (x > 0.5) s |= 1 << 7;
  }
  return s;
}

// ---- 操作 ----
function togglePause() { running = !running; $('pause').textContent = running ? '一時停止' : '再開'; }
function doReset() { if (romLoaded) emu.blanc_reset(); }
function toggleFull() {
  document.body.classList.toggle('full');
  if (document.body.classList.contains('full')) document.documentElement.requestFullscreen?.().catch(() => {});
  else if (document.fullscreenElement) document.exitFullscreen();
}
$('pause').onclick = togglePause;
$('reset').onclick = doReset;
$('full').onclick = toggleFull;
document.addEventListener('fullscreenchange', () => { if (!document.fullscreenElement) document.body.classList.remove('full'); });
$('scale').onchange = () => { const k = +$('scale').value; canvas.style.width = 256 * k + 'px'; canvas.style.height = 224 * k + 'px'; };
$('scale').onchange();

// ---- ビルドの状態(--watch で変わる)----
function showStatus(st) {
  $('name').textContent = st.name || 'Blanc';
  document.title = (st.name || 'Blanc') + ' - Blanc';
  const status = $('status'), errors = $('errors');
  if (st.ok) {
    status.textContent = '実行中' + (st.watch ? '(保存すると自動で再読み込み)' : '');
    status.className = 'ok';
    errors.hidden = true;
  } else {
    status.textContent = 'ビルドエラー' + (romLoaded ? '(直前の ROM を実行中)' : '');
    status.className = 'bad';
    errors.textContent = st.errors || '';
    errors.hidden = !st.errors;
  }
}

async function poll() {
  try {
    const st = await (await fetch('status?' + Date.now())).json();
    if (st.version !== version) {
      version = st.version;
      if (st.ok && emu) { await loadRom(); }
    }
    showStatus(st);
  } catch (e) {
    $('status').textContent = 'blc run との接続が切れました';
    $('status').className = 'bad';
  }
}

// ---- メインループ(60Hz。表示が 120Hz などでも 1/60 秒ごとに進める)----
let last = 0, acc = 0;
function tick(now) {
  requestAnimationFrame(tick);
  if (!last) last = now;
  acc += Math.min(now - last, 100);
  last = now;
  if (!romLoaded || !running) { acc = 0; return; }
  emu.blanc_set_pad(0, padState());
  let drew = false;
  while (acc >= 1000 / 60) { emu.blanc_frame(); acc -= 1000 / 60; drew = true; }
  if (drew) draw();
}

(async () => {
  await loadEmu();
  await poll();
  if (!romLoaded) await loadRom();
  setInterval(poll, 500);
  requestAnimationFrame(tick);
})();
