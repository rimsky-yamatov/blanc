// Package webui は blc run が配る、ブラウザ実行用のページとエミュレータ(LakeSnes の WebAssembly 版)。
package webui

import "embed"

// Files は index.html・app.js・app.css・lakesnes.wasm。
//
//go:embed index.html app.js app.css lakesnes.wasm
var Files embed.FS
