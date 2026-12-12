# Blanc

Blanc はスーパーファミコン(SNES)用の ROM(`.sfc`)を直接生成するプログラミング言語です。
65816 アセンブリでいちばん手間のかかる部分、つまりレジスタ幅(M/X フラグ)の管理、
ROM ヘッダとベクタの作成、バンク配置をコンパイラが受け持ちます。

```
use ppu

fn main() {
  ppu.mode(0)
  ppu.print(2, 2, "HELLO, WORLD!")
  ppu.screen_on()
  loop {
    wait_vblank()
  }
}
```

## 特徴

- **.sfc を直接出力**:外部のアセンブラやリンカを使いません。
- **Go/C 寄りの文法**:文は改行で区切り、ブロックは `{}`、条件に `()` は不要です。
- **整数中心の型と全明示キャスト**:`u8` `i8` `u16` `i16` `u24` `bool` `fx8_8`。`u8` から `u16` への拡大も `u16(x)` と書きます。
- **配置を明示**:`zp`(ダイレクトページ)・`wram`・`wram far`・`rom` で変数の置き場所を選びます。ヒープはありません。
- **非再入がデフォルト**:関数の引数とローカル変数は静的領域に置かれます。再帰が必要な関数だけ `rec fn` にします。
- **ハードウェアに近い**:`reg` でレジスタに名前を付け、`on vblank` で割り込みを書き、`asm { }` で 65816 を直接書けます。

## 状態

開発中です。

| 段階 | 状態 |
|---|---|
| 字句解析・構文解析 | ✅ |
| パッケージ(`blanc.toml`)・モジュール解決 | ✅ |
| `blc new` / `blc init` | ✅ |
| 型検査(型の規則・定数畳み込み・再帰と割り込み競合の検出・メモリ上限) | ✅ |
| 65816 コード生成・ROM 出力(`blc build`) | ⏳ |
| ブラウザ実行(`blc run`、LakeSnes の WASM 版を同梱予定) | ⏳ |
| 標準モジュール(`ppu` `dma` `joy`) | ⏳ |

現在の `blc build` は型検査までで、ROM はまだ出力しません。

## インストール

Go 1.22 以降が必要です。

```
go install github.com/rimsky-yamatov/blanc/cmd/blc@latest
```

## 使い方

```
blc new mygame     # パッケージを作る
cd mygame
blc build          # build/mygame.sfc を出力する
blc run            # ブラウザのエミュレータで実行する
```

パッケージの構成:

```
mygame/
  blanc.toml        マニフェスト(パッケージ名・ROM ヘッダの設定)
  src/main.blc      エントリポイント(fn main)
  src/*.blc         そのほかのモジュール(use 名前 で読み込む)
  assets/           embed で埋め込むファイル
  build/            出力先
```

## サンプル

[examples/](examples) に、言語の機能を順に追える 12 個のサンプルがあります。

## リポジトリ構成

```
cmd/blc/            コマンドラインツール
internal/token/     トークンの定義
internal/lexer/     字句解析
internal/ast/       構文木
internal/parser/    構文解析
internal/types/     型検査で使う型の定義
internal/check/    型検査
internal/asm/      65816 のアセンブラ(命令エンコード・ラベル解決)
internal/rom/      ROM イメージの組み立て(ヘッダ・ベクタ・チェックサム)
internal/stdlib/   標準モジュールのデータ(組み込みフォント)
internal/emutest/  エミュレータで ROM を動かすテスト用ヘルパー
tools/snestest/    ヘッドレスのエミュレータ(LakeSnes を使うテスト用ツール)
docs/              標準モジュールの仕様
internal/manifest/  blanc.toml の読み込み
internal/project/   パッケージの読み込み・雛形作成
examples/           サンプル
```

## 開発

```
go test ./...
go run ./cmd/blc ast examples/hello/src/main.blc   # 構文木を表示

# 生成した ROM をエミュレータで実際に動かすテストを有効にする(C コンパイラが必要)
tools/snestest/build.sh
go test ./...
```

snestest をビルドしていない環境では、エミュレータを使うテストはスキップされます。
