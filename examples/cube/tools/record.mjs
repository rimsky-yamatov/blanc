// キューブをエミュレータ(WebAssembly 版 LakeSnes)で動かして、動画や PNG にする。
//
//   blc build --map          (build/cube.sfc と build/cube.map.json を作る)
//   node tools/record.mjs <lakesnes.wasm> build/cube.sfc build/cube.map.json <出力.mp4|出力ディレクトリ> [PNG にするフレーム ...]
//
// lakesnes.wasm は internal/webui/lakesnes.wasm。動画にするには ffmpeg が必要。
// 操作は台本どおり:しばらく眺めて、十字キーで回転を速くし、A で止めて、また動かし、START で戻す。
import fs from 'fs';
import path from 'path';
import { BTN, loadEmulator, startVideo, writePng } from '../../../tools/wasmrun/lib.mjs';

const [wasmPath, romPath, mapPath, outPath, ...snaps] = process.argv.slice(2);
const map = JSON.parse(fs.readFileSync(mapPath, 'utf8'));
const emu = await loadEmulator(wasmPath, romPath);

// 台本:[フレーム, ボタン](押して 4 フレーム後に離す)
const SCRIPT = [
  [600, BTN.RIGHT], [660, BTN.RIGHT], [720, BTN.DOWN],          // Y 軸と X 軸の回転を速くする
  [1000, BTN.A],                                                 // 止める
  [1180, BTN.A],                                                 // 動かす
  [1400, BTN.LEFT], [1440, BTN.LEFT], [1480, BTN.LEFT], [1520, BTN.LEFT], // 逆回転にする
  [1800, BTN.START],                                             // はじめに戻す
];
const FRAMES = 2100; // 35 秒

const isVideo = /\.(mp4|mov|webm)$/i.test(outPath);
const video = isVideo ? startVideo(outPath) : null;
if (!isVideo) fs.mkdirSync(outPath, { recursive: true });
const snapSet = new Set(snaps.map(Number));

for (let f = 0; f < FRAMES; f++) {
  let pad = 0;
  for (const [at, btn] of SCRIPT) if (f >= at && f < at + 4) pad |= btn;
  emu.pad(pad);
  emu.frame();
  const img = emu.rgba();
  if (snapSet.has(f)) writePng(path.join(isVideo ? path.dirname(outPath) : outPath, `snap_${f}.png`), img);
  if (video) await video.write(img);
  if (f % 300 === 0) console.log(`frame ${f} 更新 ${emu.wram(map, 'frames', 2)} 回`);
}
console.log(`終了(更新 ${emu.wram(map, 'frames', 2)} 回 / ${FRAMES} フレーム)`);
if (video) await video.end();
