# Blanc のサンプル

それぞれが独立したパッケージです。ディレクトリに入って `blc build` / `blc run` で動かせます
(`blc build` で、すべて ROM になります)。

上から順に読むと、言語の機能を少しずつ追えるように並べています。

| サンプル | 内容 | 主な機能 |
|---|---|---|
| [hello](hello) | 文字を表示する最小のプログラム | `use`、`fn main`、`ppu.print`、`loop` |
| [backdrop](backdrop) | 背景色をゆっくり変える | `reg`、`on vblank`、ビット演算、明示キャスト |
| [counter](counter) | フレーム数と秒数を表示する | 10 進変換(`/` `%`)、ローカル配列、near → far キャスト |
| [joypad](joypad) | 十字キーで文字を動かす | `joy.held`、`bool`、`&&`、押した瞬間の判定 |
| [sprites](sprites) | 16 個のスプライトを跳ねさせる | `struct`、構造体の配列、`for`、OAM 転送 |
| [fixed_point](fixed_point) | 重力で跳ねるボール | `fx8_8`、小数リテラル、`const` |
| [recursion](recursion) | フィボナッチ・GCD・ハノイの塔 | `rec fn`、戻り値、ループ版との比較 |
| [pointers](pointers) | 値の入れ替えや文字列コピー | `*T`、`far *T`、`&`、`*`、構造体ポインタ |
| [tables](tables) | サイン表で文字を揺らす | 配列リテラル、`rom i8[]`、2 回書きレジスタ |
| [modules](modules) | 3 ファイルに分けたプログラム | 複数モジュール、`モジュール名.名前` |
| [banks](banks) | 2 つのマップを切り替える | `embed`、`@bank`、`wram far`、RLE 展開 |
| [inline_asm](inline_asm) | フェードインとモザイク | `asm { }`、割り込み禁止区間 |
| [cube](cube) | 回転する 3D のワイヤーフレームのキューブ | 固定小数点の回転行列と透視投影、フレームバッファ + DMA、WRAM への DMA でバッファ消去、`reg`、DDA の線分 |
| [tetris](tetris) | テトリス(落下・回転・ライン消去・スコア) | タイルマップの影と `dma.vram`、自作タイルとパレット、`u24`、`rom` の表、xorshift |

tetris と cube の `tools/record.mjs` は、エミュレータ(WebAssembly 版)で動かして動画にするスクリプトです(手順はファイルの先頭。部品は `tools/wasmrun/lib.mjs`)。
