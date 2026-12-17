package examples

import (
	"os"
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
	res, errs := codegen.Compile(info, pkg.Manifest, codegen.WithAssets(pkg.ReadAsset))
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

func TestExampleCounter(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "counter"), startupFrames+130)
	if row := tilemapRow(r, 2); !strings.HasPrefix(row[2:], "FRAMES") {
		t.Errorf("2 行目 = %q", row)
	}
	// 秒数(12 列目から)は 2 になっている。フレーム数は 100 を超えている
	secs := strings.TrimSpace(tilemapRow(r, 4)[12:18])
	frames := strings.TrimSpace(tilemapRow(r, 2)[12:18])
	if secs != "2" {
		t.Errorf("秒 = %q", secs)
	}
	if n := atoi(frames); n < 100 || n > 135 {
		t.Errorf("フレーム数 = %q", frames)
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return -1
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func TestExampleRecursion(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "recursion"), startupFrames+60)
	for _, w := range []struct {
		row  int
		want string
	}{{2, "610"}, {4, "46368"}, {6, "21"}, {8, "255"}} {
		if got := strings.TrimSpace(tilemapRow(r, w.row)[20:26]); got != w.want {
			t.Errorf("%d 行目の値 = %q, want %q", w.row, got, w.want)
		}
	}
}

func TestExamplePointers(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "pointers"), startupFrames+10)
	if row := tilemapRow(r, 2); !strings.HasPrefix(row[2:], "POINTERS!") {
		t.Errorf("2 行目 = %q", row)
	}
}

func TestExampleModules(t *testing.T) {
	const RIGHT = 0x0100
	r := emutest.Run(t, buildExample(t, "modules"), startupFrames+30, emutest.JoyEvent{Frame: startupFrames + 2, Mask: RIGHT})
	if row := tilemapRow(r, 27)[2:8]; strings.TrimSpace(row) == "0" || strings.TrimSpace(row) == "" {
		t.Errorf("歩数 = %q", row)
	}
}

func TestExampleSpritesAndFixed(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "sprites"), startupFrames+30)
	// 16 個のスプライトが動いて、OAM に Y 座標が入っている
	moved := 0
	for i := 0; i < 16; i++ {
		if r.OAM[i*4+1] != 0xF0 {
			moved++
		}
	}
	if moved != 16 {
		t.Errorf("動いているスプライト = %d", moved)
	}
	a := emutest.Run(t, buildExample(t, "fixed_point"), startupFrames+20)
	b := emutest.Run(t, buildExample(t, "fixed_point"), startupFrames+90)
	rows := func(r *emutest.Result) string {
		var s string
		for y := 2; y < 27; y++ {
			if strings.Contains(tilemapRow(r, y)[15:16], "O") {
				s += string(rune('a' + y))
			}
		}
		return s
	}
	if rows(a) == "" || rows(a) == rows(b) {
		t.Errorf("ボールが動いていません: %q → %q", rows(a), rows(b))
	}
}

func TestExampleTables(t *testing.T) {
	rom := buildExample(t, "tables")
	a := emutest.Run(t, rom, startupFrames+5)
	b := emutest.Run(t, rom, startupFrames+25)
	if a.LitAll() == 0 || string(a.Frame) == string(b.Frame) {
		t.Error("文字が表示されていない、または揺れていません")
	}
}

// banks:embed したデータをバンク 2 / 3 から読み、バンク 4 のコードで展開して、画面に描く。
func TestExampleBanks(t *testing.T) {
	rom := buildExample(t, "banks")
	l1, err := os.ReadFile("banks/assets/level1.bin")
	if err != nil {
		t.Fatal(err)
	}
	rle, err := os.ReadFile("banks/assets/level2.rle")
	if err != nil {
		t.Fatal(err)
	}
	var l2 []byte
	for i := 0; i+1 < len(rle) && rle[i] != 0; i += 2 {
		for k := 0; k < int(rle[i]); k++ {
			l2 = append(l2, rle[i+1])
		}
	}
	check := func(r *emutest.Result, want []byte, name string) {
		for y := 0; y < 28; y++ {
			if got, w := tilemapRow(r, y), string(want[y*32:y*32+32]); got != w {
				t.Errorf("%s: %d 行目 = %q, want %q", name, y, got, w)
				return
			}
		}
	}
	check(emutest.Run(t, rom, startupFrames+20), l1, "level1")
	check(emutest.Run(t, rom, startupFrames+200), l2, "level2")
}

func TestExampleInlineAsm(t *testing.T) {
	r := emutest.Run(t, buildExample(t, "inline_asm"), startupFrames+60)
	if row := tilemapRow(r, 12); !strings.HasPrefix(row[6:], "INLINE ASSEMBLY") {
		t.Errorf("12 行目 = %q", row)
	}
	if r.LitAll() == 0 {
		t.Error("何も表示されていません(フェードインが終わっていない)")
	}
}

// tetris:ハードドロップで図形が底に落ちて固定され、次の図形が出てくる。
func TestExampleTetris(t *testing.T) {
	const UP = 0x0800
	rom := buildExample(t, "tetris")
	r0 := emutest.Run(t, rom, startupFrames+20)
	if row := tilemapRow(r0, 1); !strings.Contains(row, "BLANC TETRIS") {
		t.Errorf("1 行目 = %q", row)
	}
	// 壁(タイル 1)とブロック(タイル 2)。落下中の図形がフィールドの上のほうにある
	blocks := func(r *emutest.Result, from, to int) int {
		n := 0
		for y := from; y < to; y++ {
			n += strings.Count(tilemapRow(r, y)[11:21], "\x02")
		}
		return n
	}
	if n := blocks(r0, 4, 24); n != 4 {
		t.Errorf("落下中の図形のブロック数 = %d", n)
	}
	if n := blocks(r0, 20, 24); n != 0 {
		t.Errorf("最初から底にブロックがある: %d", n)
	}
	r1 := emutest.Run(t, rom, startupFrames+60, emutest.JoyEvent{Frame: startupFrames + 25, Mask: UP}, emutest.JoyEvent{Frame: startupFrames + 27, Mask: 0})
	if n := blocks(r1, 20, 24); n != 4 {
		t.Errorf("ハードドロップ後、底(4 行)のブロック数 = %d, want 4\n%s", n, tilemapRow(r1, 23))
	}
	if n := blocks(r1, 4, 24); n != 8 {
		t.Errorf("固定した図形と次の図形で 8 ブロックのはず: %d", n)
	}
}

// cube:ワイヤーフレームのキューブが描かれ、回って、A ボタンで止まる。
func TestExampleCube(t *testing.T) {
	const A = 0x0080 // joy.A(JOY1 レジスタの bit 7)
	rom := buildExample(t, "cube")
	r0 := emutest.Run(t, rom, startupFrames+30)
	if row := tilemapRow(r0, 2); !strings.Contains(row, "ROTATING CUBE") {
		t.Errorf("2 行目 = %q", row)
	}
	if r0.LitAll() < 100 {
		t.Errorf("キューブが描かれていません(点灯 %d)", r0.LitAll())
	}
	r1 := emutest.Run(t, rom, startupFrames+60)
	if string(r0.Frame) == string(r1.Frame) {
		t.Error("回っていません")
	}
	// A ボタンで止まる:止めたあと、さらに待っても画面が変わらない
	press := []emutest.JoyEvent{{Frame: startupFrames + 20, Mask: A}, {Frame: startupFrames + 24, Mask: 0}}
	s1 := emutest.Run(t, rom, startupFrames+60, press...)
	s2 := emutest.Run(t, rom, startupFrames+120, press...)
	if string(s1.Frame) != string(s2.Frame) {
		t.Error("A ボタンで止まっていません")
	}
}
