package emutest

import (
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/rom"
)

// buildROM は bank 0 の $8000 に code を置き、リセットベクタをそこに向けた 32KB の ROM を作る。
func buildROM(t *testing.T, code []byte) []byte {
	t.Helper()
	im, err := rom.New(0x8000)
	if err != nil {
		t.Fatal(err)
	}
	if err := im.Write(0, 0x8000, code); err != nil {
		t.Fatal(err)
	}
	if err := im.SetHeader(rom.Header{Title: "EMUTEST"}); err != nil {
		t.Fatal(err)
	}
	// NMI/IRQ などは使わないので、リセットと同じ場所に向けておく
	im.SetVectors(rom.Vectors{Reset: 0x8000, NMI: 0x8000, IRQ: 0x8000, COP: 0x8000, BRK: 0x8000, Abort: 0x8000})
	return im.Finalize()
}

// 手で組んだ最小のプログラムが、エミュレータ上で実際に動くことの確認。
// asm / rom / snestest の 3 つがつながっていることを保証する、最初の土台のテスト。
func TestHandAssembledProgramRuns(t *testing.T) {
	a := asm.New(0x008000)
	a.Op("SEI")
	a.Op("CLC")
	a.Op("XCE")                 // ネイティブモードへ
	a.Emit("REP", asm.I8(0x30)) // A, X, Y を 16 ビットに
	a.Emit("LDA", asm.I16(0x1234))
	a.Emit("STA", asm.LongAt(0x7E0100))
	a.Emit("SEP", asm.I8(0x20)) // A を 8 ビットに
	a.Emit("LDA", asm.I8(0xAB))
	a.Emit("STA", asm.LongAt(0x7E0110))
	// ループで 5 回足し算する
	a.Emit("LDX", asm.I16(5)) // X は 16 ビットのまま
	a.Emit("LDA", asm.I8(0))
	a.Label("loop")
	a.Emit("CLC", asm.None)
	a.Emit("ADC", asm.I8(3))
	a.Op("DEX")
	a.Emit("BNE", asm.Branch("loop"))
	a.Emit("STA", asm.LongAt(0x7E0120))
	a.Label("halt")
	a.Emit("BRA", asm.Branch("halt"))
	code, err := a.Finish()
	if err != nil {
		t.Fatal(err)
	}

	res := Run(t, buildROM(t, code), 3)
	if got := res.Word(0x100); got != 0x1234 {
		t.Errorf("$7E:0100 = %04X, want 1234", got)
	}
	if got := res.Byte(0x110); got != 0xAB {
		t.Errorf("$7E:0110 = %02X, want AB", got)
	}
	if got := res.Byte(0x120); got != 15 {
		t.Errorf("$7E:0120 = %d, want 15 (3 × 5)", got)
	}
}

// ハーネスのボタン対応が、docs/stdlib.md の joy 定数(B=0x8000 ... R=0x0010)と
// 実機の $4218/$4219 の並びに一致していることの確認。
func TestJoypadBitLayoutMatchesStdlib(t *testing.T) {
	a := asm.New(0x008000)
	a.Op("SEI")
	a.Op("CLC")
	a.Op("XCE")
	a.Emit("SEP", asm.I8(0x20))
	a.Emit("LDA", asm.I8(0x01)) // 自動ジョイパッド読み取りを有効にする
	a.Emit("STA", asm.AbsAt(0x4200))
	a.Emit("REP", asm.I8(0x20))
	a.Label("loop")
	a.Emit("LDA", asm.AbsAt(0x4218)) // 16 ビットで読むと、$4218 が下位、$4219 が上位
	a.Emit("STA", asm.AbsAt(0x0100))
	a.Emit("BRA", asm.Branch("loop"))
	code, err := a.Finish()
	if err != nil {
		t.Fatal(err)
	}
	const B, UP, A, R = 0x8000, 0x0800, 0x0080, 0x0010
	res := Run(t, buildROM(t, code), 12,
		JoyEvent{Frame: 3, Mask: B | UP | A | R},
		JoyEvent{Frame: 8, Mask: 0x0100}, // RIGHT だけ
	)
	if got := res.Word(0x100); got != 0x0100 {
		t.Errorf("最後に読んだ値 = %04X, want 0100(RIGHT)", got)
	}
	res = Run(t, buildROM(t, code), 6, JoyEvent{Frame: 3, Mask: B | UP | A | R})
	if got := res.Word(0x100); got != B|UP|A|R {
		t.Errorf("読んだ値 = %04X, want %04X", got, B|UP|A|R)
	}
}
