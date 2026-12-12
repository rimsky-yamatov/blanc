package asm

import (
	"strings"
	"testing"
)

// matrix は 65C816 のオペコード表(行 = 上位ニブル、列 = 下位ニブル)を、
// opcodes.go とは別に手で書き起こしたもの。生成コードの取り違えを検出するための突き合わせ用。
var matrix = []string{
	/*0x*/ "BRK ORA COP ORA TSB ORA ASL ORA PHP ORA ASL PHD TSB ORA ASL ORA",
	/*1x*/ "BPL ORA ORA ORA TRB ORA ASL ORA CLC ORA INC TCS TRB ORA ASL ORA",
	/*2x*/ "JSR AND JSL AND BIT AND ROL AND PLP AND ROL PLD BIT AND ROL AND",
	/*3x*/ "BMI AND AND AND BIT AND ROL AND SEC AND DEC TSC BIT AND ROL AND",
	/*4x*/ "RTI EOR WDM EOR MVP EOR LSR EOR PHA EOR LSR PHK JMP EOR LSR EOR",
	/*5x*/ "BVC EOR EOR EOR MVN EOR LSR EOR CLI EOR PHY TCD JML EOR LSR EOR",
	/*6x*/ "RTS ADC PER ADC STZ ADC ROR ADC PLA ADC ROR RTL JMP ADC ROR ADC",
	/*7x*/ "BVS ADC ADC ADC STZ ADC ROR ADC SEI ADC PLY TDC JMP ADC ROR ADC",
	/*8x*/ "BRA STA BRL STA STY STA STX STA DEY BIT TXA PHB STY STA STX STA",
	/*9x*/ "BCC STA STA STA STY STA STX STA TYA STA TXS TXY STZ STA STZ STA",
	/*Ax*/ "LDY LDA LDX LDA LDY LDA LDX LDA TAY LDA TAX PLB LDY LDA LDX LDA",
	/*Bx*/ "BCS LDA LDA LDA LDY LDA LDX LDA CLV LDA TSX TYX LDY LDA LDX LDA",
	/*Cx*/ "CPY CMP REP CMP CPY CMP DEC CMP INY CMP DEX WAI CPY CMP DEC CMP",
	/*Dx*/ "BNE CMP CMP CMP PEI CMP DEC CMP CLD CMP PHX STP JML CMP DEC CMP",
	/*Ex*/ "CPX SBC SEP SBC CPX SBC INC SBC INX SBC NOP XBA CPX SBC INC SBC",
	/*Fx*/ "BEQ SBC SBC SBC PEA SBC INC SBC SED SBC PLX XCE JSR SBC INC SBC",
}

func TestOpcodeMatrix(t *testing.T) {
	for hi, row := range matrix {
		cols := strings.Fields(row)
		if len(cols) != 16 {
			t.Fatalf("行 %X の列数が %d です", hi, len(cols))
		}
		for lo, want := range cols {
			op := byte(hi<<4 | lo)
			if got, _ := Decode(op); got != want {
				t.Errorf("オペコード %02X: %s, want %s", op, got, want)
			}
		}
	}
}

// 実在する命令の既知のエンコーディング(ニーモニック・モード・オペコード)。
func TestKnownEncodings(t *testing.T) {
	cases := []struct {
		mn   string
		mode Mode
		op   byte
	}{
		{"LDA", Imm8, 0xA9}, {"LDA", Imm16, 0xA9}, {"LDA", Abs, 0xAD}, {"LDA", Long, 0xAF},
		{"LDA", DpX, 0xB5}, {"LDA", AbsX, 0xBD}, {"LDA", AbsY, 0xB9}, {"LDA", LongX, 0xBF},
		{"LDA", DpIndY, 0xB1}, {"LDA", DpIndLY, 0xB7}, {"LDA", SR, 0xA3}, {"LDA", SRIndY, 0xB3},
		{"STA", Abs, 0x8D}, {"STA", Long, 0x8F}, {"STA", DpInd, 0x92}, {"STA", AbsX, 0x9D},
		{"STZ", Abs, 0x9C}, {"STZ", Dp, 0x64}, {"STX", DpY, 0x96}, {"LDX", DpY, 0xB6},
		{"ADC", Imm8, 0x69}, {"SBC", Imm8, 0xE9}, {"CMP", Imm8, 0xC9}, {"AND", Imm8, 0x29},
		{"ORA", Imm8, 0x09}, {"EOR", Imm8, 0x49}, {"BIT", Imm8, 0x89},
		{"CPX", Imm16, 0xE0}, {"CPY", Imm8, 0xC0}, {"LDX", Imm16, 0xA2}, {"LDY", Imm16, 0xA0},
		{"ASL", Acc, 0x0A}, {"LSR", Acc, 0x4A}, {"ROL", Acc, 0x2A}, {"ROR", Acc, 0x6A},
		{"INC", Acc, 0x1A}, {"DEC", Acc, 0x3A},
		{"JSR", Abs, 0x20}, {"JSL", Long, 0x22}, {"JMP", Abs, 0x4C}, {"JML", Long, 0x5C},
		{"RTS", Imp, 0x60}, {"RTL", Imp, 0x6B}, {"RTI", Imp, 0x40},
		{"BRA", Rel8, 0x80}, {"BNE", Rel8, 0xD0}, {"BEQ", Rel8, 0xF0}, {"BRL", Rel16, 0x82},
		{"REP", Imm8, 0xC2}, {"SEP", Imm8, 0xE2}, {"XCE", Imp, 0xFB}, {"SEI", Imp, 0x78},
		{"CLC", Imp, 0x18}, {"SEC", Imp, 0x38}, {"WAI", Imp, 0xCB}, {"NOP", Imp, 0xEA},
		{"PHA", Imp, 0x48}, {"PLA", Imp, 0x68}, {"PHP", Imp, 0x08}, {"PLP", Imp, 0x28},
		{"TCS", Imp, 0x1B}, {"TCD", Imp, 0x5B}, {"TXS", Imp, 0x9A}, {"PHK", Imp, 0x4B}, {"PLB", Imp, 0xAB},
		{"MVN", Block, 0x54}, {"MVP", Block, 0x44}, {"PEA", Imm16, 0xF4},
		{"JMP", Ind, 0x6C}, {"JMP", IndX, 0x7C}, {"JML", IndL, 0xDC}, {"JSR", IndX, 0xFC},
	}
	for _, c := range cases {
		got, ok := Opcode(c.mn, c.mode)
		if !ok || got != c.op {
			t.Errorf("%s %s: got %02X (ok=%v), want %02X", c.mn, c.mode, got, ok, c.op)
		}
	}
}

func TestInvalidCombinations(t *testing.T) {
	bad := []struct {
		mn   string
		mode Mode
	}{
		{"STA", Imm8}, {"STZ", Imm8}, {"LDX", DpX}, {"LDY", DpY}, {"JSR", Long}, {"JMP", Long},
		{"INX", Acc}, {"ASL", Imp}, {"BNE", Rel16}, {"STX", AbsX},
	}
	for _, c := range bad {
		if _, ok := Opcode(c.mn, c.mode); ok {
			t.Errorf("%s %s が有効になっています", c.mn, c.mode)
		}
	}
}

func TestModeOperandSizes(t *testing.T) {
	// 表のモードごとの命令長が、既知の命令長と一致すること
	cases := map[byte]int{
		0xA9: 1, 0xAD: 2, 0xAF: 3, 0xA5: 1, 0x6C: 2, 0xDC: 2, 0x44: 2, 0xF4: 2,
		0x82: 2, 0x62: 2, 0xEA: 0, 0x0A: 0, 0xC2: 1, 0xD4: 1,
	}
	for op, want := range cases {
		_, mode := Decode(op)
		if got := mode.OperandSize(); got != want {
			t.Errorf("オペコード %02X のオペランド長: %d, want %d", op, got, want)
		}
	}
}

func TestEveryEntryRoundTrips(t *testing.T) {
	for op := 0; op < 256; op++ {
		mn, mode := Decode(byte(op))
		got, ok := Opcode(mn, mode)
		if !ok || got != byte(op) {
			t.Errorf("%02X (%s %s) が往復できません: %02X", op, mn, mode, got)
		}
	}
}

func TestMnemonicQueries(t *testing.T) {
	if !IsMnemonic("LDA") || IsMnemonic("FOO") {
		t.Error("IsMnemonic")
	}
	if n := len(Modes("LDA")); n != 15 { // 即値 + ALU の 14 モード
		t.Errorf("LDA のモード数: %d", n)
	}
}
