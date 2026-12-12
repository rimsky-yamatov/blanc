package asm

import (
	"bytes"
	"strings"
	"testing"
)

func assemble(t *testing.T, origin uint32, f func(a *Asm)) []byte {
	t.Helper()
	a := New(origin)
	f(a)
	out, err := a.Finish()
	if err != nil {
		t.Fatalf("Finish: %v", err)
	}
	return out
}

func expect(t *testing.T, got []byte, want ...byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Errorf("\n got:  % X\n want: % X", got, want)
	}
}

func TestBasicEncodings(t *testing.T) {
	got := assemble(t, 0x008000, func(a *Asm) {
		a.Emit("SEI", None)
		a.Emit("CLC", None)
		a.Emit("XCE", None)
		a.Emit("REP", I8(0x30))
		a.Emit("LDA", I16(0x1234))
		a.Emit("SEP", I8(0x20))
		a.Emit("LDA", I8(0x0F))
		a.Emit("STA", AbsAt(0x2100))
		a.Emit("STA", LongAt(0x7E2000))
		a.Emit("LDA", DirIndY(0x10))
		a.Emit("ASL", A)
		a.Emit("PEA", I16(0xBEEF))
		a.Emit("MVN", BlockMove(0x7E, 0x00))
	})
	expect(t, got,
		0x78, 0x18, 0xFB,
		0xC2, 0x30,
		0xA9, 0x34, 0x12,
		0xE2, 0x20,
		0xA9, 0x0F,
		0x8D, 0x00, 0x21,
		0x8F, 0x00, 0x20, 0x7E,
		0xB1, 0x10,
		0x0A,
		0xF4, 0xEF, 0xBE,
		0x54, 0x00, 0x7E, // MVN は dst, src の順に並ぶ
	)
}

func TestNegativeAndWideValues(t *testing.T) {
	got := assemble(t, 0, func(a *Asm) {
		a.Emit("LDA", I8(-1))
		a.Emit("LDX", I16(-2))
		a.Emit("STA", StackRel(3))
	})
	expect(t, got, 0xA9, 0xFF, 0xA2, 0xFE, 0xFF, 0x83, 0x03)
}

func TestValueRangeErrors(t *testing.T) {
	cases := []func(a *Asm){
		func(a *Asm) { a.Emit("LDA", I8(256)) },
		func(a *Asm) { a.Emit("STA", AbsAt(0x10000)) },
		func(a *Asm) { a.Emit("STA", LongAt(0x1000000)) },
		func(a *Asm) { a.Emit("STA", Dir(-129)) },
		func(a *Asm) { a.Emit("MVN", BlockMove(256, 0)) },
	}
	for i, f := range cases {
		a := New(0)
		f(a)
		if _, err := a.Finish(); err == nil || !strings.Contains(err.Error(), "収まりません") && !strings.Contains(err.Error(), "0〜255") {
			t.Errorf("ケース %d: err = %v", i, err)
		}
	}
}

func TestInvalidMode(t *testing.T) {
	a := New(0)
	a.Emit("STA", I8(1))
	if _, err := a.Finish(); err == nil || !strings.Contains(err.Error(), "オペランドを取れません") {
		t.Errorf("err = %v", err)
	}
	a = New(0)
	a.Emit("FOO", None)
	if _, err := a.Finish(); err == nil {
		t.Error("不明なニーモニックが通りました")
	}
}

func TestBranchesForwardAndBackward(t *testing.T) {
	got := assemble(t, 0x8000, func(a *Asm) {
		a.Label("top")
		a.Emit("DEX", None)          // 8000: CA
		a.Emit("BNE", Branch("top")) // 8001: D0 FD  (次の 8003 から -3)
		a.Emit("BRA", Branch("end")) // 8003: 80 01  (次の 8005 から +1)
		a.Emit("NOP", None)          // 8005: EA
		a.Label("end")
		a.Emit("RTS", None) // 8006: 60
	})
	expect(t, got, 0xCA, 0xD0, 0xFD, 0x80, 0x01, 0xEA, 0x60)
}

func TestBranchLong(t *testing.T) {
	got := assemble(t, 0x8000, func(a *Asm) {
		a.Emit("BRL", BranchLong("far")) // 8000: 82 lo hi → 次は 8003
		for i := 0; i < 300; i++ {
			a.Op("NOP")
		}
		a.Label("far") // 8003 + 300 = 812F
	})
	// オフセット = 300 = 0x012C
	expect(t, got[:3], 0x82, 0x2C, 0x01)
}

func TestBranchOutOfRange(t *testing.T) {
	a := New(0x8000)
	a.Emit("BRA", Branch("far"))
	for i := 0; i < 200; i++ {
		a.Op("NOP")
	}
	a.Label("far")
	if _, err := a.Finish(); err == nil || !strings.Contains(err.Error(), "範囲外") {
		t.Errorf("err = %v", err)
	}
	// 後方 -129 も範囲外、-128 は範囲内
	for _, c := range []struct {
		nops int
		ok   bool
	}{{126, true}, {127, false}} {
		a := New(0x8000)
		a.Label("top")
		for i := 0; i < c.nops; i++ {
			a.Op("NOP")
		}
		a.Emit("BRA", Branch("top"))
		_, err := a.Finish()
		if (err == nil) != c.ok {
			t.Errorf("後方分岐 NOP×%d: err = %v, ok=%v を期待", c.nops, err, c.ok)
		}
	}
}

func TestLabelAddressing(t *testing.T) {
	got := assemble(t, 0x018000, func(a *Asm) {
		a.Emit("JSL", LongLabel("sub", 0)) // 01:8000 → 22 + 3 バイト
		a.Emit("JSR", AbsLabel("sub", 0))  // 20 + 2 バイト(下位 16 ビット)
		a.Emit("LDA", AbsXLabel("tbl", 2)) // BD + 2 バイト
		a.Emit("LDX", Imm16Label("tbl", 0))
		a.Emit("LDA", Imm8Low("tbl", 0))
		a.Emit("LDA", Imm8High("tbl", 0))
		a.Emit("LDA", Imm8Bank("tbl", 0))
		a.Label("sub") // 01:8000 + 4 + 3 + 3 + 3 + 2 + 2 + 2 = 01:801F ... 後で確認
		a.Op("RTL")
		a.Label("tbl")
		a.WordLabel("sub", 0)
		a.Long(0x123456)
	})
	sub, tbl := uint32(0x018000+4+3+3+3+2+2+2), uint32(0x018000+4+3+3+3+2+2+2+1)
	if tbl != sub+1 {
		t.Fatal("テストの前提が違います")
	}
	expect(t, got,
		0x22, byte(sub), byte(sub>>8), byte(sub>>16),
		0x20, byte(sub), byte(sub>>8),
		0xBD, byte(tbl+2), byte(tbl>>8),
		0xA2, byte(tbl), byte(tbl>>8),
		0xA9, byte(tbl),
		0xA9, byte(tbl>>8),
		0xA9, byte(tbl>>16),
		0x6B,
		byte(sub), byte(sub>>8), // WordLabel(下位 16 ビット)
		0x56, 0x34, 0x12,
	)
}

func TestLabelErrors(t *testing.T) {
	a := New(0)
	a.Emit("JMP", AbsLabel("nowhere", 0))
	if _, err := a.Finish(); err == nil || !strings.Contains(err.Error(), "定義されていません") {
		t.Errorf("err = %v", err)
	}
	a = New(0)
	a.Label("x")
	a.Label("x")
	if _, err := a.Finish(); err == nil || !strings.Contains(err.Error(), "重複") {
		t.Errorf("err = %v", err)
	}
}

func TestNegativeLabelOffset(t *testing.T) {
	got := assemble(t, 0x8000, func(a *Asm) {
		a.Emit("LDA", AbsLabel("end", -1)) // 8000: AD lo hi
		a.Label("end")
	})
	// end = 8003、-1 → 8002
	expect(t, got, 0xAD, 0x02, 0x80)
}

func TestAlignAndData(t *testing.T) {
	got := assemble(t, 0x8001, func(a *Asm) {
		a.Byte(1)
		a.Align(4, 0xFF) // 8002 → 8004
		a.Word(0xBEEF)
	})
	expect(t, got, 0x01, 0xFF, 0xFF, 0xEF, 0xBE)
}

func TestLabelsSorted(t *testing.T) {
	a := New(0x8000)
	a.Label("b")
	a.Op("NOP")
	a.Label("a")
	ls := a.Labels()
	if len(ls) != 2 || ls[0].Name != "b" || ls[1].Name != "a" || ls[1].Addr != 0x8001 {
		t.Errorf("%+v", ls)
	}
}
