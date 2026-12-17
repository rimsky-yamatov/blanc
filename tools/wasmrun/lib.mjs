// LakeSnes(WebAssembly 版)を Node から動かして、画面を動画や PNG にするための部品。
// examples/*/tools/record.mjs が使う。ffmpeg が必要(動画にするとき)。
import fs from 'fs';
import zlib from 'zlib';
import { spawn } from 'child_process';

export const WIDTH = 512, TOP = 16, HEIGHT = 448; // 画面は 512x480 のうち 16 行目からの 512x448

// SNES のボタンのビット(シリアルの順)
export const BTN = { B: 1 << 0, Y: 1 << 1, SELECT: 1 << 2, START: 1 << 3, UP: 1 << 4, DOWN: 1 << 5, LEFT: 1 << 6, RIGHT: 1 << 7, A: 1 << 8, X: 1 << 9, L: 1 << 10, R: 1 << 11 };

// エミュレータを読み込んで ROM を起動する。
export async function loadEmulator(wasmPath, romPath) {
  let mem;
  const wasi = new Proxy({
    // コアは起動時に printf する。書いたことにして捨てる
    fd_write(fd, iovs, n, nw) {
      const dv = new DataView(mem.buffer); let t = 0;
      for (let i = 0; i < n; i++) t += dv.getUint32(iovs + i * 8 + 4, true);
      dv.setUint32(nw, t, true); return 0;
    },
  }, { get: (t, k) => t[k] || (() => 0) });
  const { instance } = await WebAssembly.instantiate(fs.readFileSync(wasmPath), { wasi_snapshot_preview1: wasi });
  const e = instance.exports; mem = e.memory; e._initialize();
  const rom = fs.readFileSync(romPath);
  const p = e.blanc_alloc(rom.length);
  new Uint8Array(mem.buffer, p, rom.length).set(rom);
  if (!e.blanc_load(p, rom.length)) throw new Error('ROM を読めません: ' + romPath);
  return {
    e,
    pad: (state) => e.blanc_set_pad(0, state),
    frame: () => e.blanc_frame(),
    // 画面(512x448、RGBA、アルファは 255)。呼ぶたびに新しい Buffer
    rgba: () => Buffer.from(new Uint8Array(mem.buffer, e.blanc_pixels() + TOP * WIDTH * 4, WIDTH * HEIGHT * 4)),
    // WRAM の変数。map は `blc build --map` が出す表
    wram: (map, name, size = 1, offset = 0) => {
      const b = new Uint8Array(mem.buffer); const a = e.blanc_wram() + map[name].addr + offset;
      let v = 0; for (let i = size - 1; i >= 0; i--) v = v * 256 + b[a + i]; return v;
    },
  };
}

// ffmpeg に画面を渡して mp4 にする(2 倍に拡大。ドットはぼかさない)。
export function startVideo(outPath, { fps = 60, scale = 2 } = {}) {
  const ff = spawn('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'rawvideo', '-pix_fmt', 'rgba', '-s', `${WIDTH}x${HEIGHT}`, '-r', String(fps), '-i', '-',
    '-vf', `scale=${WIDTH * scale}:${HEIGHT * scale}:flags=neighbor`, '-c:v', 'libx264', '-pix_fmt', 'yuv420p', '-crf', '16', '-preset', 'medium', '-movflags', '+faststart', outPath],
    { stdio: ['pipe', 'inherit', 'inherit'] });
  return {
    async write(buf) { if (!ff.stdin.write(buf)) await new Promise((r) => ff.stdin.once('drain', r)); },
    async end() { ff.stdin.end(); await new Promise((r) => ff.on('close', r)); },
  };
}

// RGBA(512x448)を PNG にして書く。
export function writePng(path, rgba) {
  const raw = Buffer.alloc((WIDTH * 4 + 1) * HEIGHT);
  for (let y = 0; y < HEIGHT; y++) rgba.copy(raw, y * (WIDTH * 4 + 1) + 1, y * WIDTH * 4, (y + 1) * WIDTH * 4);
  const table = Array.from({ length: 256 }, (_, n) => { let c = n; for (let k = 0; k < 8; k++) c = c & 1 ? 0xEDB88320 ^ (c >>> 1) : c >>> 1; return c >>> 0; });
  const crc = (b) => { let c = 0xFFFFFFFF; for (const x of b) c = table[(c ^ x) & 255] ^ (c >>> 8); return (c ^ 0xFFFFFFFF) >>> 0; };
  const chunk = (t, d) => { const len = Buffer.alloc(4); len.writeUInt32BE(d.length); const td = Buffer.concat([Buffer.from(t), d]); const c = Buffer.alloc(4); c.writeUInt32BE(crc(td)); return Buffer.concat([len, td, c]); };
  const ihdr = Buffer.alloc(13); ihdr.writeUInt32BE(WIDTH, 0); ihdr.writeUInt32BE(HEIGHT, 4); ihdr[8] = 8; ihdr[9] = 6;
  fs.writeFileSync(path, Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', ihdr), chunk('IDAT', zlib.deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]));
}
