#!/bin/sh
# LakeSnes のコアを WebAssembly にビルドして internal/webui/lakesnes.wasm に出力する。
# clang(wasm32 対応)、lld、wasi-libc が必要。
#
#   tools/lakesnes-wasm/build.sh [出力先]
#
# 環境変数 LAKESNES_DIR で、取得済みの LakeSnes のディレクトリを指定できる。
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
out=${1:-$root/internal/webui/lakesnes.wasm}
src=${LAKESNES_DIR:-$root/tools/snestest/.lakesnes}
if [ ! -d "$src/snes" ]; then
  git clone --depth 1 https://github.com/elzo-d/LakeSnes.git "$src"
fi

${CLANG:-clang} --target=wasm32-wasi -O2 -flto -I "$src/snes" \
  -Wl,--export-dynamic -Wl,--no-entry -mexec-model=reactor \
  -Wl,--strip-all \
  -o "$out" "$here/blanc_emu.c" \
  "$src/snes/spc.c" "$src/snes/dsp.c" "$src/snes/apu.c" "$src/snes/cpu.c" \
  "$src/snes/dma.c" "$src/snes/ppu.c" "$src/snes/cart.c" "$src/snes/input.c" \
  "$src/snes/statehandler.c" "$src/snes/snes.c" "$src/snes/snes_other.c"
echo "ビルドしました: $out ($(wc -c <"$out") バイト)"
