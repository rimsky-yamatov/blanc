// Package emutest は、生成した ROM をエミュレータ(tools/snestest)で実際に動かして
// メモリの内容を確かめるためのテスト用ヘルパー。
//
// snestest は tools/snestest/build.sh でビルドする。見つからない環境(エミュレータを
// ビルドしていないとき)では、テストはスキップされる。
//
// 探す場所の順番:環境変数 BLANC_SNESTEST、リポジトリの tools/snestest/snestest。
package emutest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Result は実行後のメモリの内容。
type Result struct {
	WRAM  []byte // 128KB($7E:0000〜$7F:FFFF)
	VRAM  []byte // 64KB(ワード単位の VRAM をリトルエンディアンで並べたもの)
	CGRAM []byte // 512 バイト
	OAM   []byte // 544 バイト
	Frame []byte // 最後に描画された画面(512x480、1 ピクセル 4 バイト)
	Log   string // snestest の標準出力(CPU の状態)
}

// JoyEvent は、frame フレーム目からコントローラ 1 の状態を Mask にする。
type JoyEvent struct {
	Frame int
	Mask  int // joy モジュールの定数と同じビット配置
}

// Path は snestest の実行ファイルの場所を返す。見つからなければ空文字。
func Path() string {
	if p := os.Getenv("BLANC_SNESTEST"); p != "" {
		return p
	}
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	root := filepath.Join(filepath.Dir(file), "..", "..")
	p := filepath.Join(root, "tools", "snestest", "snestest")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// Run は ROM を frames フレーム実行してメモリを取り出す。エミュレータがなければテストをスキップする。
func Run(t *testing.T, rom []byte, frames int, joy ...JoyEvent) *Result {
	t.Helper()
	bin := Path()
	if bin == "" {
		t.Skip("snestest が見つかりません(tools/snestest/build.sh でビルドしてください)")
	}
	dir := t.TempDir()
	romPath := filepath.Join(dir, "test.sfc")
	if err := os.WriteFile(romPath, rom, 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{romPath, dir, fmt.Sprint(frames)}
	for _, e := range joy {
		args = append(args, fmt.Sprintf("joy1=0x%X@%d", e.Mask, e.Frame))
	}
	out, err := exec.Command(bin, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("snestest が失敗しました: %v\n%s", err, out)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return &Result{
		WRAM: read("wram.bin"), VRAM: read("vram.bin"), CGRAM: read("cgram.bin"), OAM: read("oam.bin"),
		Frame: read("frame.bin"),
		Log:   strings.TrimSpace(string(out)),
	}
}

// Byte は WRAM の $7E:addr の 1 バイト(addr は 0〜0x1FFFF)。
func (r *Result) Byte(addr int) byte { return r.WRAM[addr] }

// Word は WRAM の 16 ビット値(リトルエンディアン)。
func (r *Result) Word(addr int) uint16 {
	return uint16(r.WRAM[addr]) | uint16(r.WRAM[addr+1])<<8
}

// VRAMWord は VRAM のワードアドレス addr の値。
func (r *Result) VRAMWord(addr int) uint16 {
	return uint16(r.VRAM[addr*2]) | uint16(r.VRAM[addr*2+1])<<8
}

// CGRAMColor は CGRAM の色番号 i の 15 ビットカラー。
func (r *Result) CGRAMColor(i int) uint16 {
	return uint16(r.CGRAM[i*2]) | uint16(r.CGRAM[i*2+1])<<8
}

// 画面バッファの寸法。SNES の 256x224 の画面が、横は 2 倍(512)、縦は 2 倍(448 行)で入る。
// 最初のタイル行は、上に 14 行の余白(オーバースキャン)を挟んで始まる。
const (
	FrameWidth = 512
	FrameRows  = 480
	tileSize   = 16 // タイル 1 枚(8 ドット)は、バッファ上で 16x16
	frameTop   = 14
)

// Lit は指定した矩形(バッファの座標、右下は含まない)に、黒以外のピクセルがいくつあるか。
func (r *Result) Lit(x0, y0, x1, y1 int) int {
	n := 0
	for y := y0; y < y1 && y < FrameRows; y++ {
		for x := x0; x < x1 && x < FrameWidth; x++ {
			o := (y*FrameWidth + x) * 4
			if r.Frame[o] != 0 || r.Frame[o+1] != 0 || r.Frame[o+2] != 0 {
				n++
			}
		}
	}
	return n
}

// LitAll は画面全体の、黒以外のピクセルの数。
func (r *Result) LitAll() int { return r.Lit(0, 0, FrameWidth, FrameRows) }

// LitTile は BG のタイル (tx, ty) の範囲にある、黒以外のピクセルの数。
func (r *Result) LitTile(tx, ty int) int {
	x, y := tx*tileSize, frameTop+ty*tileSize
	return r.Lit(x, y, x+tileSize, y+tileSize)
}
