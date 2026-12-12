#!/bin/sh
# snestest をビルドする。LakeSnes(MIT ライセンス)のコアを取得して使う。
#
#   tools/snestest/build.sh [出力先(既定: tools/snestest/snestest)]
#
# 環境変数 LAKESNES_DIR で、取得済みの LakeSnes のディレクトリを指定できる。
set -eu

here=$(cd "$(dirname "$0")" && pwd)
out=${1:-$here/snestest}
src=${LAKESNES_DIR:-}

if [ -z "$src" ]; then
  src=$here/.lakesnes
  if [ ! -d "$src/snes" ]; then
    git clone --depth 1 https://github.com/elzo-d/LakeSnes.git "$src"
  fi
fi

${CC:-cc} -O2 -I "$src/snes" -o "$out" "$here/snestest.c" \
  "$src/snes/spc.c" "$src/snes/dsp.c" "$src/snes/apu.c" "$src/snes/cpu.c" \
  "$src/snes/dma.c" "$src/snes/ppu.c" "$src/snes/cart.c" "$src/snes/input.c" \
  "$src/snes/statehandler.c" "$src/snes/snes.c" "$src/snes/snes_other.c"
echo "ビルドしました: $out"
