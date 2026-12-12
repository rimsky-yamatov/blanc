package examples

import (
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/codegen"
	"github.com/rimsky-yamatov/blanc/internal/emutest"
	"github.com/rimsky-yamatov/blanc/internal/project"
)

// startupFrames は起動時の WRAM クリアにかかるフレーム数(codegen のテストと同じ)。
const startupFrames = 4

// buildExample はサンプルをコンパイルして ROM を返す。未対応の構文があればテストを失敗させる。
func buildExample(t *testing.T, name string) []byte {
	t.Helper()
	pkg, errs := project.Load(name)
	for _, e := range errs {
		t.Fatal(e)
	}
	info, errs := pkg.Check()
	for _, e := range errs {
		t.Fatal(e)
	}
	res, errs := codegen.Compile(info, pkg.Manifest)
	for _, e := range errs {
		t.Error(e)
	}
	if res == nil {
		t.FailNow()
	}
	return res.ROM
}

func tilemapRow(r *emutest.Result, y int) string {
	b := make([]byte, 32)
	for x := range b {
		b[x] = byte(r.VRAMWord(0x400 + y*32 + x))
	}
	return string(b)
}

func TestExampleHello(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "hello"), startupFrames+4)
	if row := tilemapRow(r, 2); !strings.HasPrefix(row[2:], "HELLO, WORLD!") {
		t.Errorf("2 行目 = %q", row)
	}
	if row := tilemapRow(r, 4); !strings.HasPrefix(row[2:], "THIS IS BLANC.") {
		t.Errorf("4 行目 = %q", row)
	}
	// 画面にも出ている
	for x := 2; x < 15; x++ {
		if x == 8 { // "HELLO, WORLD!" の 7 文字目は空白
			continue
		}
		if r.LitTile(x, 2) == 0 {
			t.Errorf("タイル (%d, 2) が描画されていません", x)
		}
	}
	if r.LitTile(0, 0) != 0 || r.LitTile(20, 10) != 0 {
		t.Error("文字のない場所が描画されています")
	}
}

func TestExampleBackdrop(t *testing.T) {
	rom := buildExample(t, "backdrop")
	a := emutest.Run(t, rom, startupFrames+5)
	b := emutest.Run(t, rom, startupFrames+25)
	if a.CGRAMColor(0) == b.CGRAMColor(0) {
		t.Errorf("背景色が変化していません: %04X → %04X", a.CGRAMColor(0), b.CGRAMColor(0))
	}
	// 色は赤(下位 5 ビット)と青(上位 5 ビット)だけが変わり、緑は常に 0
	for _, r := range []*emutest.Result{a, b} {
		c := r.CGRAMColor(0)
		if g := (c >> 5) & 0x1F; g != 0 {
			t.Errorf("緑成分 = %d(色 %04X)", g, c)
		}
		red, blue := c&0x1F, (c>>10)&0x1F
		if red+blue != 31 {
			t.Errorf("赤 %d + 青 %d = %d(色 %04X)", red, blue, red+blue, c)
		}
	}
	// 画面は背景色で塗られている(黒ではない)
	if b.LitAll() == 0 {
		t.Error("画面が真っ黒です")
	}
}

func TestExampleJoypad(t *testing.T) {
	rom := buildExample(t, "joypad")
	const RIGHT, LEFT, A = 0x0100, 0x0200, 0x0080
	cursor := func(r *emutest.Result) (x, count int) {
		row := tilemapRow(r, 13)
		return strings.IndexByte(row, '@'), strings.Count(row, "@")
	}
	// 何も押さない:初期位置 (16, 13)
	r := emutest.Run(t, rom, startupFrames+6)
	if x, n := cursor(r); x != 16 || n != 1 {
		t.Errorf("初期位置: x=%d, 個数=%d", x, n)
	}
	if !strings.HasPrefix(tilemapRow(r, 1)[2:], "MOVE: D-PAD") {
		t.Errorf("1 行目 = %q", tilemapRow(r, 1))
	}
	// 右を押し続ける:カーソルは右へ動き、残像は消える
	r = emutest.Run(t, rom, startupFrames+12, emutest.JoyEvent{Frame: startupFrames + 2, Mask: RIGHT})
	if x, n := cursor(r); x <= 18 || x > 30 || n != 1 {
		t.Errorf("右へ移動: x=%d, 個数=%d", x, n)
	}
	// 左
	r = emutest.Run(t, rom, startupFrames+12, emutest.JoyEvent{Frame: startupFrames + 2, Mask: LEFT})
	if x, n := cursor(r); x >= 14 || x < 1 || n != 1 {
		t.Errorf("左へ移動: x=%d, 個数=%d", x, n)
	}
	// 右へ長く押し続けても、右端(30)で止まる
	r = emutest.Run(t, rom, startupFrames+60, emutest.JoyEvent{Frame: startupFrames + 2, Mask: RIGHT})
	if x, n := cursor(r); x != 30 || n != 1 {
		t.Errorf("右端: x=%d, 個数=%d", x, n)
	}
	// A ボタンで「PALETTE CHANGED」が出る(押した瞬間だけ)
	r = emutest.Run(t, rom, startupFrames+8, emutest.JoyEvent{Frame: startupFrames + 3, Mask: A})
	if !strings.Contains(tilemapRow(r, 27), "PALETTE CHANGED") {
		t.Errorf("27 行目 = %q", tilemapRow(r, 27))
	}
	r = emutest.Run(t, rom, startupFrames+8)
	if strings.Contains(tilemapRow(r, 27), "PALETTE") {
		t.Errorf("A を押していないのに表示されています: %q", tilemapRow(r, 27))
	}
}
