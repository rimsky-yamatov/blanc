# internal/webui

`blc run` が配るブラウザ用のページと、エミュレータ。

| ファイル | 内容 |
|---|---|
| `index.html` `app.css` `app.js` | ページ。WebAssembly の読み込み、60Hz のメインループ、キーボード・ゲームパッドの入力、ビルドエラーの表示 |
| `lakesnes.wasm` | [LakeSnes](https://github.com/elzo-d/LakeSnes)(MIT)のコアを WebAssembly にしたもの(約 110 KB)。ライセンスは `LICENSE-LakeSnes.txt` |
| `testdata/page_test.mjs` | ページを Node で動かして、ROM が実行されて画面に描かれることを確かめるテスト(`go test ./cmd/blc` から呼ばれる) |

`lakesnes.wasm` は `tools/lakesnes-wasm/build.sh` で作り直せる(clang・lld・wasi-libc・compiler-rt が必要。
Ubuntu なら `apt install clang lld wasi-libc libclang-rt-18-dev-wasm32`)。
エミュレータへの入口は `tools/lakesnes-wasm/blanc_emu.c`。

## サーバーの仕組み(`cmd/blc/run.go`)

| パス | 内容 |
|---|---|
| `/` `/app.js` … | 上の埋め込みファイル |
| `/rom.sfc` | 直近にビルドに成功した ROM(エラー中も直前のものを配る) |
| `/status` | `{name, ok, errors, version, watch}`。ページが 0.5 秒ごとに見て、`version` が変わったら ROM を読み直す |

`--watch` は `src/`・`assets/`・`blanc.toml` の更新を 0.3 秒ごとに調べて、変わったらリビルドする。
ビルドエラーはページの上にも表示される。127.0.0.1 だけで待ち受ける。
画面は 512×480 のうち 16 行目からの 512×448 を canvas に描く。
