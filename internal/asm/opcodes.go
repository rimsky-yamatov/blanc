// Package asm は WDC 65C816 の命令エンコーダ(アセンブラ)。
//
// コード生成が出力する命令列を機械語に変換する。ラベルと相対分岐の解決も行う。
package asm

import "fmt"

// Mode は命令のアドレッシングモード。
type Mode int

const (
	Imp     Mode = iota // 暗黙(PHA、RTS など)
	Acc                 // アキュムレータ(ASL A)
	Imm8                // #$nn(1 バイトの即値)
	Imm16               // #$nnnn(2 バイトの即値)
	Dp                  // $nn
	DpX                 // $nn,X
	DpY                 // $nn,Y
	Abs                 // $nnnn
	AbsX                // $nnnn,X
	AbsY                // $nnnn,Y
	Long                // $nnnnnn
	LongX               // $nnnnnn,X
	Ind                 // ($nnnn)       JMP のみ
	IndX                // ($nnnn,X)     JMP / JSR
	IndL                // [$nnnn]       JML のみ
	DpInd               // ($nn)
	DpIndX              // ($nn,X)
	DpIndY              // ($nn),Y
	DpIndL              // [$nn]
	DpIndLY             // [$nn],Y
	SR                  // $nn,S
	SRIndY              // ($nn,S),Y
	Rel8                // 8 ビット相対分岐
	Rel16               // 16 ビット相対分岐(BRL、PER)
	Block               // MVN / MVP の src,dst
)

var modeNames = [...]string{
	"imp", "A", "#imm8", "#imm16", "dp", "dp,X", "dp,Y", "abs", "abs,X", "abs,Y",
	"long", "long,X", "(abs)", "(abs,X)", "[abs]", "(dp)", "(dp,X)", "(dp),Y",
	"[dp]", "[dp],Y", "sr,S", "(sr,S),Y", "rel8", "rel16", "src,dst",
}

func (m Mode) String() string { return modeNames[m] }

// OperandSize はモードが続けるオペランドのバイト数。
func (m Mode) OperandSize() int {
	switch m {
	case Imp, Acc:
		return 0
	case Imm8, Dp, DpX, DpY, DpInd, DpIndX, DpIndY, DpIndL, DpIndLY, SR, SRIndY, Rel8:
		return 1
	case Imm16, Abs, AbsX, AbsY, Ind, IndX, IndL, Rel16, Block:
		return 2
	case Long, LongX:
		return 3
	}
	panic(fmt.Sprintf("asm: 不明なモード %d", int(m)))
}

// entry は 1 つのオペコード。
type entry struct {
	mnemonic string
	mode     Mode
}

// table は 256 個のオペコードの表(インデックスがオペコード)。
var table [256]entry

// encoding は (ニーモニック, モード) からオペコードを引く表。
var encoding = map[encKey]byte{}

type encKey struct {
	mnemonic string
	mode     Mode
}

func def(op byte, mn string, mode Mode) {
	if table[op].mnemonic != "" {
		panic(fmt.Sprintf("asm: オペコード %02X が重複しています(%s と %s)", op, table[op].mnemonic, mn))
	}
	table[op] = entry{mn, mode}
	encoding[encKey{mn, mode}] = op
}

// defImm は即値モードを Imm8 と Imm16 の両方で同じオペコードに結び付ける。
// 実際の幅(M/X フラグ)は呼び出し側が選ぶ。
func defImm(op byte, mn string) {
	def(op, mn, Imm8)
	encoding[encKey{mn, Imm16}] = op
}

func init() {
	// ===== ALU 命令:オペコード = 基準値 + モードごとの差 =====
	alu := []struct {
		mn   string
		base byte
	}{{"ORA", 0x00}, {"AND", 0x20}, {"EOR", 0x40}, {"ADC", 0x60}, {"STA", 0x80}, {"LDA", 0xA0}, {"CMP", 0xC0}, {"SBC", 0xE0}}
	aluModes := []struct {
		mode Mode
		off  byte
	}{
		{DpIndX, 0x01}, {SR, 0x03}, {Dp, 0x05}, {DpIndL, 0x07}, {Abs, 0x0D}, {Long, 0x0F},
		{DpIndY, 0x11}, {DpInd, 0x12}, {SRIndY, 0x13}, {DpX, 0x15}, {DpIndLY, 0x17},
		{AbsY, 0x19}, {AbsX, 0x1D}, {LongX, 0x1F},
	}
	for _, a := range alu {
		for _, m := range aluModes {
			def(a.base+m.off, a.mn, m.mode)
		}
		if a.mn != "STA" { // STA に即値はない(0x89 は BIT #)
			defImm(a.base+0x09, a.mn)
		}
	}

	// ===== シフト・ローテート・INC/DEC =====
	shifts := []struct {
		mn   string
		base byte
	}{{"ASL", 0x00}, {"ROL", 0x20}, {"LSR", 0x40}, {"ROR", 0x60}}
	for _, s := range shifts {
		def(s.base+0x06, s.mn, Dp)
		def(s.base+0x0A, s.mn, Acc)
		def(s.base+0x0E, s.mn, Abs)
		def(s.base+0x16, s.mn, DpX)
		def(s.base+0x1E, s.mn, AbsX)
	}
	def(0xE6, "INC", Dp)
	def(0x1A, "INC", Acc)
	def(0xEE, "INC", Abs)
	def(0xF6, "INC", DpX)
	def(0xFE, "INC", AbsX)
	def(0xC6, "DEC", Dp)
	def(0x3A, "DEC", Acc)
	def(0xCE, "DEC", Abs)
	def(0xD6, "DEC", DpX)
	def(0xDE, "DEC", AbsX)

	// ===== 分岐・ジャンプ・サブルーチン =====
	def(0x10, "BPL", Rel8)
	def(0x30, "BMI", Rel8)
	def(0x50, "BVC", Rel8)
	def(0x70, "BVS", Rel8)
	def(0x80, "BRA", Rel8)
	def(0x90, "BCC", Rel8)
	def(0xB0, "BCS", Rel8)
	def(0xD0, "BNE", Rel8)
	def(0xF0, "BEQ", Rel8)
	def(0x82, "BRL", Rel16)
	def(0x62, "PER", Rel16)
	def(0x4C, "JMP", Abs)
	def(0x6C, "JMP", Ind)
	def(0x7C, "JMP", IndX)
	def(0x5C, "JML", Long)
	def(0xDC, "JML", IndL)
	def(0x20, "JSR", Abs)
	def(0xFC, "JSR", IndX)
	def(0x22, "JSL", Long)
	def(0x60, "RTS", Imp)
	def(0x6B, "RTL", Imp)
	def(0x40, "RTI", Imp)

	// ===== ビットテスト・比較・ロード・ストア(ALU 以外) =====
	def(0x24, "BIT", Dp)
	def(0x2C, "BIT", Abs)
	def(0x34, "BIT", DpX)
	def(0x3C, "BIT", AbsX)
	defImm(0x89, "BIT")
	def(0x04, "TSB", Dp)
	def(0x0C, "TSB", Abs)
	def(0x14, "TRB", Dp)
	def(0x1C, "TRB", Abs)

	defImm(0xA0, "LDY")
	def(0xA4, "LDY", Dp)
	def(0xAC, "LDY", Abs)
	def(0xB4, "LDY", DpX)
	def(0xBC, "LDY", AbsX)
	defImm(0xA2, "LDX")
	def(0xA6, "LDX", Dp)
	def(0xAE, "LDX", Abs)
	def(0xB6, "LDX", DpY)
	def(0xBE, "LDX", AbsY)
	defImm(0xC0, "CPY")
	def(0xC4, "CPY", Dp)
	def(0xCC, "CPY", Abs)
	defImm(0xE0, "CPX")
	def(0xE4, "CPX", Dp)
	def(0xEC, "CPX", Abs)
	def(0x84, "STY", Dp)
	def(0x8C, "STY", Abs)
	def(0x94, "STY", DpX)
	def(0x86, "STX", Dp)
	def(0x8E, "STX", Abs)
	def(0x96, "STX", DpY)
	def(0x64, "STZ", Dp)
	def(0x74, "STZ", DpX)
	def(0x9C, "STZ", Abs)
	def(0x9E, "STZ", AbsX)

	// ===== レジスタ操作・スタック =====
	def(0xE8, "INX", Imp)
	def(0xC8, "INY", Imp)
	def(0xCA, "DEX", Imp)
	def(0x88, "DEY", Imp)
	def(0xAA, "TAX", Imp)
	def(0xA8, "TAY", Imp)
	def(0x8A, "TXA", Imp)
	def(0x98, "TYA", Imp)
	def(0x9A, "TXS", Imp)
	def(0xBA, "TSX", Imp)
	def(0x9B, "TXY", Imp)
	def(0xBB, "TYX", Imp)
	def(0x5B, "TCD", Imp)
	def(0x7B, "TDC", Imp)
	def(0x1B, "TCS", Imp)
	def(0x3B, "TSC", Imp)
	def(0xEB, "XBA", Imp)
	def(0xFB, "XCE", Imp)
	def(0x48, "PHA", Imp)
	def(0x68, "PLA", Imp)
	def(0xDA, "PHX", Imp)
	def(0xFA, "PLX", Imp)
	def(0x5A, "PHY", Imp)
	def(0x7A, "PLY", Imp)
	def(0x08, "PHP", Imp)
	def(0x28, "PLP", Imp)
	def(0x8B, "PHB", Imp)
	def(0xAB, "PLB", Imp)
	def(0x0B, "PHD", Imp)
	def(0x2B, "PLD", Imp)
	def(0x4B, "PHK", Imp)
	def(0xF4, "PEA", Imm16)
	def(0xD4, "PEI", DpInd)

	// ===== フラグ・その他 =====
	def(0x18, "CLC", Imp)
	def(0x38, "SEC", Imp)
	def(0x58, "CLI", Imp)
	def(0x78, "SEI", Imp)
	def(0xB8, "CLV", Imp)
	def(0xD8, "CLD", Imp)
	def(0xF8, "SED", Imp)
	def(0xC2, "REP", Imm8)
	def(0xE2, "SEP", Imm8)
	def(0xEA, "NOP", Imp)
	def(0xCB, "WAI", Imp)
	def(0xDB, "STP", Imp)
	def(0x00, "BRK", Imm8)
	def(0x02, "COP", Imm8)
	def(0x42, "WDM", Imm8)
	def(0x44, "MVP", Block)
	def(0x54, "MVN", Block)

	for op, e := range table {
		if e.mnemonic == "" {
			panic(fmt.Sprintf("asm: オペコード %02X が表にありません", op))
		}
	}
}

// Opcode は (ニーモニック, モード) に対するオペコードを返す。
func Opcode(mnemonic string, mode Mode) (byte, bool) {
	op, ok := encoding[encKey{mnemonic, mode}]
	return op, ok
}

// Decode はオペコードのニーモニックとモードを返す。
func Decode(op byte) (mnemonic string, mode Mode) {
	e := table[op]
	return e.mnemonic, e.mode
}

// Modes はニーモニックが取れるモードの一覧(オペコード順)を返す。エラーメッセージ用。
func Modes(mnemonic string) []Mode {
	var out []Mode
	for _, e := range table {
		if e.mnemonic == mnemonic {
			out = append(out, e.mode)
		}
	}
	return out
}

// IsMnemonic はニーモニックとして存在するかどうか。
func IsMnemonic(mn string) bool {
	for _, e := range table {
		if e.mnemonic == mn {
			return true
		}
	}
	return false
}
