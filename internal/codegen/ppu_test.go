package codegen

import (
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/emutest"
	"github.com/rimsky-yamatov/blanc/internal/stdlib"
)

// tilemapWord は BG1 のタイルマップ(VRAM ワード $0400〜)の (x, y) のワード値。
func tilemapWord(r *ran, x, y int) uint16 { return r.em.VRAMWord(0x400 + y*32 + x) }

func tilemapString(r *ran, x, y, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(tilemapWord(r, x+i, y))
	}
	return string(b)
}

func TestPPUModeSetsUpTextDisplay(t *testing.T) {
	r := runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.screen_on()
  loop { wait_vblank() }
}
`, 3)
	// フォントタイルが VRAM ワード $0000 から入っている(タイル番号 = ASCII コード)
	font := stdlib.Font2BPP()
	for _, c := range []byte{'A', 'z', '0', '~', ' '} {
		for i := 0; i < stdlib.FontTileBytes; i++ {
			if got, want := r.em.VRAM[int(c)*stdlib.FontTileBytes+i], font[int(c)*stdlib.FontTileBytes+i]; got != want {
				t.Fatalf("タイル %q のバイト %d = %02X, want %02X", c, i, got, want)
			}
		}
	}
	// タイルマップは空白で埋まっている
	for _, pos := range [][2]int{{0, 0}, {31, 0}, {0, 31}, {31, 31}, {10, 10}} {
		if w := tilemapWord(r, pos[0], pos[1]); w != 0x0020 {
			t.Errorf("タイルマップ (%d, %d) = %04X, want 0020", pos[0], pos[1], w)
		}
	}
	// パレット:色 0 = 黒、色 1〜3 = 白
	if c := r.em.CGRAMColor(0); c != 0 {
		t.Errorf("色 0 = %04X", c)
	}
	for i := 1; i <= 3; i++ {
		if c := r.em.CGRAMColor(i); c != 0x7FFF {
			t.Errorf("色 %d = %04X", i, c)
		}
	}
	// screen_on の後なので画面状態は 0(強制ブランクではない)
	if r.em.WRAM[zpScreenState] != 0 {
		t.Errorf("画面状態 = %02X", r.em.WRAM[zpScreenState])
	}
}

func TestPPUPrintWritesTilemapAndDrawsPixels(t *testing.T) {
	r := runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.print(2, 3, "HELLO")
  ppu.print(0, 0, "A")
  ppu.screen_on()
  loop { wait_vblank() }
}
`, 4)
	if got := tilemapString(r, 2, 3, 5); got != "HELLO" {
		t.Errorf("(2,3) = %q", got)
	}
	if got := tilemapString(r, 0, 0, 2); got != "A " {
		t.Errorf("(0,0) = %q", got)
	}
	// 実際の画面にも出ている:文字のあるタイルは光り、ないタイルは黒い
	for i := 0; i < 5; i++ {
		if n := r.em.LitTile(2+i, 3); n == 0 {
			t.Errorf("タイル (%d, 3) に何も描画されていません", 2+i)
		}
	}
	if n := r.em.LitTile(0, 0); n == 0 {
		t.Error("タイル (0, 0) の A が描画されていません")
	}
	for _, pos := range [][2]int{{1, 0}, {7, 3}, {2, 4}, {20, 20}} {
		if n := r.em.LitTile(pos[0], pos[1]); n != 0 {
			t.Errorf("空白のはずのタイル (%d, %d) に %d ピクセル描画されています", pos[0], pos[1], n)
		}
	}
}

func TestPPUPrintEdgeCases(t *testing.T) {
	r := runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.print(30, 5, "ABCD")
  ppu.print(33, 8, "XY")
  ppu.print(2, 41, "WRAP")
  ppu.print(28, 31, "123456789")
  ppu.print(1, 10, "a\x01b\x7Fc\x80d")
  ppu.print(5, 12, "")
  ppu.screen_on()
}
`, 4)
	if got := tilemapString(r, 30, 5, 2); got != "AB" {
		t.Errorf("行末 = %q", got)
	}
	if got := tilemapString(r, 0, 6, 2); got != "CD" {
		t.Errorf("次の行に続くはず: %q", got)
	}
	if got := tilemapString(r, 1, 8, 2); got != "XY" { // x = 33 → 1
		t.Errorf("x の剰余: %q", got)
	}
	if got := tilemapString(r, 2, 9, 4); got != "WRAP" { // y = 41 → 9
		t.Errorf("y の剰余: %q", got)
	}
	if got := tilemapString(r, 28, 31, 4); got != "1234" {
		t.Errorf("最終行の右端: %q", got)
	}
	// タイルマップの外($0800 以降)には何も書かれていない
	for w := 0x800; w < 0x810; w++ {
		if v := r.em.VRAMWord(w); v != 0 {
			t.Errorf("タイルマップの外の VRAM[$%04X] = %04X", w, v)
		}
	}
	// 制御文字・DEL・0x80 以上は空白になる
	if got := tilemapString(r, 1, 10, 6); got != "a b c " {
		t.Errorf("制御文字: %q", got)
	}
	if w := tilemapWord(r, 5, 12); w != 0x0020 {
		t.Errorf("空文字列がタイルを書き換えました: %04X", w)
	}
	// 属性(上位バイト)は書き換えられない
	for x := 0; x < 32; x++ {
		if w := tilemapWord(r, x, 10); w>>8 != 0 {
			t.Errorf("(%d, 10) の属性が壊れています: %04X", x, w)
		}
	}
}

func TestPPUClear(t *testing.T) {
	r := runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.print(2, 2, "GONE")
  ppu.print(10, 20, "ALSO")
  ppu.clear()
  ppu.print(1, 1, "KEEP")
  ppu.screen_on()
}
`, 4)
	if got := tilemapString(r, 2, 2, 4); got != "    " {
		t.Errorf("clear の後に残っています: %q", got)
	}
	if got := tilemapString(r, 10, 20, 4); got != "    " {
		t.Errorf("clear の後に残っています: %q", got)
	}
	if got := tilemapString(r, 1, 1, 4); got != "KEEP" {
		t.Errorf("clear の後の print: %q", got)
	}
	// 属性も 0 のまま、タイルマップの外は無傷
	for w := 0x400; w < 0x800; w++ {
		if v := r.em.VRAMWord(w); v>>8 != 0 {
			t.Fatalf("VRAM[$%04X] = %04X", w, v)
		}
	}
}

func TestScreenOnOff(t *testing.T) {
	r := runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.print(2, 2, "HI")
}
`, 3)
	// ppu.mode の後は強制ブランクのまま → 何も表示されない
	if n := r.em.LitAll(); n != 0 {
		t.Errorf("強制ブランクなのに %d ピクセル表示されています", n)
	}
	if r.em.WRAM[zpScreenState] != 0x80 {
		t.Errorf("画面状態 = %02X", r.em.WRAM[zpScreenState])
	}
	r = runProgram(t, `
use ppu
fn main() {
  ppu.mode(0)
  ppu.print(2, 2, "HI")
  ppu.screen_on()
  ppu.screen_off()
}
`, 3)
	if n := r.em.LitAll(); n != 0 || r.em.WRAM[zpScreenState] != 0x80 {
		t.Errorf("screen_off の後: %d ピクセル、状態 %02X", n, r.em.WRAM[zpScreenState])
	}
	r = runProgram(t, "use ppu\nfn main() {\n ppu.mode(0)\n ppu.print(2, 2, \"HI\")\n ppu.screen_on()\n}\n", 3)
	if n := r.em.LitAll(); n == 0 {
		t.Error("screen_on の後も何も表示されません")
	}
}

// 画面表示中に ppu.print を呼んでも、VBlank を待って書くので、表示が崩れず、
// 毎フレームの書き換えが正しく反映される。
func TestPPUPrintWhileScreenOnWaitsForVBlank(t *testing.T) {
	r := runProgram(t, `
use ppu
zp u16 n
fn main() {
  ppu.mode(0)
  ppu.screen_on()
  loop {
    n += 1
    ppu.print(4, 4, "LOOP")
    ppu.print(4, 5, "FRAME")
  }
}
`, 8)
	if got := tilemapString(r, 4, 4, 4); got != "LOOP" {
		t.Errorf("%q", got)
	}
	if got := tilemapString(r, 4, 5, 5); got != "FRAME" {
		t.Errorf("%q", got)
	}
	// print は VBlank の間にしか書かないので、ループは VBlank の間だけ回る(1 フレームに数回〜十数回)。
	// 待たずに空回りすると、1 フレームに数千回回る。
	if n := r.get("n"); n < 3 || n > 400 {
		t.Errorf("ループ回数 = %d", n)
	}
	if r.em.LitTile(4, 4) == 0 {
		t.Error("画面に表示されていません")
	}
}

func TestJoyStateAndHeld(t *testing.T) {
	src := `
use joy
zp u16 st0
zp u16 st1
zp bool a
zp bool b
zp bool both
zp bool dir
zp bool none
fn main() {
  loop {
    wait_vblank()
    st0 = joy.state(0)
    st1 = joy.state(1)
    a = joy.held(0, joy.A)
    b = joy.held(0, joy.B)
    both = joy.held(0, joy.A | joy.START)
    dir = joy.held(0, joy.LEFT)
    none = joy.held(1, joy.A)
  }
}
`
	// ボタンを押さない
	r := runProgram(t, src, 4)
	r.expectVars(map[string]int{"st0": 0, "st1": 0, "a": 0, "b": 0, "both": 0, "dir": 0, "none": 0})
	// A と LEFT を押す(キーを押すのは起動後)
	const A, B, LEFT, START = 0x0080, 0x8000, 0x0200, 0x1000
	r = runProgram(t, src, 4, emutest.JoyEvent{Frame: startupFrames + 1, Mask: A | LEFT})
	r.expectVars(map[string]int{"st0": A | LEFT, "st1": 0, "a": 1, "b": 0, "both": 0, "dir": 1, "none": 0})
	// A と START を押すと、「A かつ START」が成り立つ
	r = runProgram(t, src, 4, emutest.JoyEvent{Frame: startupFrames + 1, Mask: A | START})
	r.expectVars(map[string]int{"a": 1, "b": 0, "both": 1, "dir": 0})
	// B だけ
	r = runProgram(t, src, 4, emutest.JoyEvent{Frame: startupFrames + 1, Mask: B})
	r.expectVars(map[string]int{"st0": B, "a": 0, "b": 1, "both": 0})
}

func TestPPUAndJoyInLocalVariablesAndExpressions(t *testing.T) {
	// 引数に式や呼び出しを渡しても、zp の引数領域が壊れずに正しい位置へ書かれる
	r := runProgram(t, `
use ppu
zp u8 col = 3
fn row() -> u8 { return 7 }
fn main() {
  u8 x = col + 1
  ppu.mode(0)
  ppu.print(x, row(), "AB")
  ppu.print(col, row() - 6, "C")
  ppu.screen_on()
}
`, 4)
	if got := tilemapString(r, 4, 7, 2); got != "AB" {
		t.Errorf("(4,7) = %q", got)
	}
	if got := tilemapString(r, 3, 1, 1); got != "C" {
		t.Errorf("(3,1) = %q", got)
	}
}
