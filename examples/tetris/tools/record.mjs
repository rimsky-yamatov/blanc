// テトリスをエミュレータ(WebAssembly 版 LakeSnes)で動かし、ボットに遊ばせて動画にする。
//
//   blc build --map                                   (build/tetris.sfc と build/tetris.map.json を作る)
//   node tools/record.mjs <lakesnes.wasm> build/tetris.sfc build/tetris.map.json src/main.blc <フレーム数> <出力.mp4|出力ディレクトリ> [スナップショットのフレーム ...]
//
// lakesnes.wasm は internal/webui/lakesnes.wasm。ffmpeg が必要(動画にするとき)。
//
// ボットは、落下中の図形について、置き場所と回転をすべて試して評価し(穴・高さ・でこぼこ・消えるライン)、
// いちばんよい置き方になるように十字キーと A ボタンを押す。画面はエミュレータの出力を ffmpeg に渡して動画にする。
import fs from 'fs';
import { spawn } from 'child_process';

const [wasmPath, romPath, varsPath, srcPath, framesArg, outPath, ...snaps] = process.argv.slice(2);
const FRAMES = +framesArg;
const vars = JSON.parse(fs.readFileSync(varsPath, 'utf8'));

// ---- 図形の表をソースから読む ----
const src = fs.readFileSync(srcPath, 'utf8');
const m = /rom i8\[\] SHAPES = \[([\s\S]*?)\]/.exec(src)[1].replace(/\/\/.*$/gm, '');
const SH = m.split(',').map((s) => s.trim()).filter(Boolean).map(Number);
const cell = (k, r, i) => [SH[k * 32 + r * 8 + i * 2], SH[k * 32 + r * 8 + i * 2 + 1]];

// ---- エミュレータ ----
let mem;
const wasi = new Proxy({
  fd_write(fd, iovs, n, nw) {
    const dv = new DataView(mem.buffer); let t = 0;
    for (let i = 0; i < n; i++) t += dv.getUint32(iovs + i * 8 + 4, true);
    dv.setUint32(nw, t, true); return 0;
  },
}, { get: (t, n) => t[n] || (() => 0) });
const { instance } = await WebAssembly.instantiate(fs.readFileSync(wasmPath), { wasi_snapshot_preview1: wasi });
const e = instance.exports; mem = e.memory; e._initialize();
const rom = fs.readFileSync(romPath);
const p = e.blanc_alloc(rom.length);
new Uint8Array(mem.buffer, p, rom.length).set(rom);
if (!e.blanc_load(p, rom.length)) throw new Error('ROM を読めません');

const u8 = (name, off = 0) => new Uint8Array(mem.buffer)[e.blanc_wram() + vars[name].addr + off];
const i16 = (name) => { const v = u8(name) | (u8(name, 1) << 8); return v > 32767 ? v - 65536 : v; };
const u24v = (name) => u8(name) | (u8(name, 1) << 8) | (u8(name, 2) << 16);
const boardAt = (i) => u8('board', i);

// ---- ボット ----
const A = 1 << 8, LEFT = 1 << 6, RIGHT = 1 << 7, UP = 1 << 4, START = 1 << 3; // SNES のシリアル順
function collides(board, k, r, x, y) {
  for (let i = 0; i < 4; i++) {
    const [dx, dy] = cell(k, r, i); const cx = x + dx, cy = y + dy;
    if (cx < 0 || cx >= 10 || cy >= 20) return true;
    if (cy >= 0 && board[cy * 10 + cx]) return true;
  }
  return false;
}
function evaluate(board, k, r, x) {
  if (collides(board, k, r, x, 0)) return null;
  let y = 0; while (!collides(board, k, r, x, y + 1)) y++;
  const b = board.slice();
  for (let i = 0; i < 4; i++) { const [dx, dy] = cell(k, r, i); if (y + dy >= 0) b[(y + dy) * 10 + x + dx] = 1; }
  let lines = 0;
  for (let row = 19; row >= 0; row--) {
    if (b.slice(row * 10, row * 10 + 10).every(Boolean)) { b.splice(row * 10, 10); b.unshift(...Array(10).fill(0)); lines++; row++; }
  }
  const h = []; let holes = 0;
  for (let c = 0; c < 10; c++) {
    let top = 20; for (let row = 0; row < 20; row++) if (b[row * 10 + c]) { top = row; break; }
    h.push(20 - top);
    for (let row = top + 1; row < 20; row++) if (!b[row * 10 + c]) holes++;
  }
  const agg = h.reduce((a, v) => a + v, 0);
  let bump = 0; for (let c = 0; c < 9; c++) bump += Math.abs(h[c] - h[c + 1]);
  return -0.51 * agg + 0.76 * lines * 3 - 0.36 * holes * 2 - 0.18 * bump;
}
function plan() {
  const board = Array.from({ length: 200 }, (_, i) => boardAt(i));
  const k = u8('kind'); let best = null;
  for (let r = 0; r < 4; r++) for (let x = -3; x < 10; x++) {
    const s = evaluate(board, k, r, x);
    if (s !== null && (best === null || s > best.s)) best = { s, r, x };
  }
  return best;
}
let target = null, tick = 0, lastKey = 0, pieceId = -1;
function botInput() {
  if (u8('game_over')) return (tick % 2) ? START : 0;
  const k = u8('kind'), r = u8('rot'), x = i16('px'), y = i16('py');
  const id = u8('next_kind') * 8 + k + u24v('score') * 64 + (u8('lines') << 12); // 新しい図形の目印(固定時に変わる)
  const fresh = (y <= 0 && r === 0 && x === 3);
  if (fresh && id !== pieceId) { pieceId = id; target = plan(); }
  if (!target) return 0;
  let want = 0;
  if (r !== target.r) want = A;
  else if (x < target.x) want = RIGHT;
  else if (x > target.x) want = LEFT;
  else want = UP;
  // 同じボタンは 1 フレームおきに押し直す(エッジ判定のため)
  if (want === lastKey) { lastKey = 0; return 0; }
  lastKey = want; return want;
}

// ---- 実行と録画 ----
const W = 512, TOP = 16, H = 448;
const isDir = !/\.(mp4|mov|webm|gif)$/i.test(outPath);
let ff = null;
if (!isDir) {
  ff = spawn('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'rawvideo', '-pix_fmt', 'rgba', '-s', `${W}x${H}`, '-r', '60', '-i', '-',
    '-vf', 'scale=1024:896:flags=neighbor', '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-crf', '16', '-preset', 'medium', '-movflags', '+faststart', outPath], { stdio: ['pipe', 'inherit', 'inherit'] });
} else fs.mkdirSync(outPath, { recursive: true });
const snapSet = new Set(snaps.map(Number));

function frameBytes() {
  const px = new Uint8Array(mem.buffer, e.blanc_pixels() + TOP * W * 4, W * H * 4);
  return Buffer.from(px);
}
function writePng(path, rgba) {
  import('zlib').then(({ deflateSync }) => {
    const raw = Buffer.alloc((W * 4 + 1) * H);
    for (let y = 0; y < H; y++) { raw[y * (W * 4 + 1)] = 0; rgba.copy(raw, y * (W * 4 + 1) + 1, y * W * 4, (y + 1) * W * 4); }
    const crcT = (() => { const t = []; for (let n = 0; n < 256; n++) { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xEDB88320 ^ (c >>> 1) : c >>> 1; t[n] = c >>> 0; } return t; })();
    const crc = (b) => { let c = 0xFFFFFFFF; for (const x of b) c = crcT[(c ^ x) & 255] ^ (c >>> 8); return (c ^ 0xFFFFFFFF) >>> 0; };
    const chunk = (t, d) => { const len = Buffer.alloc(4); len.writeUInt32BE(d.length); const td = Buffer.concat([Buffer.from(t), d]); const c = Buffer.alloc(4); c.writeUInt32BE(crc(td)); return Buffer.concat([len, td, c]); };
    const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(W, 0); ihdr.writeUInt32BE(H, 4); ihdr[8] = 8; ihdr[9] = 6;
    fs.writeFileSync(path, Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]));
  });
}

let startFrame = 90; // 起動してから START を押すまでは何もしない
for (let f = 0; f < FRAMES; f++) {
  tick++;
  const pad = f < 30 ? 0 : botInput();
  e.blanc_set_pad(0, pad);
  e.blanc_frame();
  if (snapSet.has(f)) writePng(`${isDir ? outPath : '/tmp'}/snap_${f}.png`, frameBytes());
  if (ff && !(ff.stdin.write(frameBytes()))) await new Promise((r) => ff.stdin.once('drain', r));
  if (f % 600 === 0) console.log(`frame ${f} score=${u24v('score')} lines=${i16('lines')} level=${u8('level')} over=${u8('game_over')}`);
}
console.log(`終了 score=${u24v('score')} lines=${i16('lines')} level=${u8('level')} over=${u8('game_over')}`);
if (ff) { ff.stdin.end(); await new Promise((r) => ff.on('close', r)); }
