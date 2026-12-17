package asm

import (
	"fmt"
	"sort"
	"strings"
)

// Operand は命令のオペランド。値は数値かラベル(+ 加算値)で指定する。
type Operand struct {
	Mode   Mode
	Value  int    // 数値、またはラベルに足す値
	Label  string // 空でなければ、ラベルのアドレス + Value を値とする
	Value2 int    // Block モードの 2 つ目の値(src が Value、dst が Value2)
	pick   pick   // ラベルの値のどのバイトを使うか(即値用)
}

// 数値オペランドのコンストラクタ。
func I8(v int) Operand    { return Operand{Mode: Imm8, Value: v} }
func I16(v int) Operand   { return Operand{Mode: Imm16, Value: v} }
func Dir(v int) Operand   { return Operand{Mode: Dp, Value: v} }
func DirX(v int) Operand  { return Operand{Mode: DpX, Value: v} }
func DirY(v int) Operand  { return Operand{Mode: DpY, Value: v} }
func AbsAt(v int) Operand { return Operand{Mode: Abs, Value: v} }
func AbsXAt(v int) Operand {
	return Operand{Mode: AbsX, Value: v}
}
func AbsYAt(v int) Operand {
	return Operand{Mode: AbsY, Value: v}
}
func LongAt(v int) Operand  { return Operand{Mode: Long, Value: v} }
func LongXAt(v int) Operand { return Operand{Mode: LongX, Value: v} }
func StackRel(v int) Operand {
	return Operand{Mode: SR, Value: v}
}
func StackRelIndY(v int) Operand {
	return Operand{Mode: SRIndY, Value: v}
}
func DirInd(v int) Operand   { return Operand{Mode: DpInd, Value: v} }
func DirIndX(v int) Operand  { return Operand{Mode: DpIndX, Value: v} }
func DirIndY(v int) Operand  { return Operand{Mode: DpIndY, Value: v} }
func DirIndL(v int) Operand  { return Operand{Mode: DpIndL, Value: v} }
func DirIndLY(v int) Operand { return Operand{Mode: DpIndLY, Value: v} }
func BlockMove(src, dst int) Operand {
	return Operand{Mode: Block, Value: src, Value2: dst}
}

// None と A は、オペランドのない命令とアキュムレータ指定。
var (
	None = Operand{Mode: Imp}
	A    = Operand{Mode: Acc}
)

// ラベルを値とするオペランド。off はラベルに足すバイト数。
func Branch(label string) Operand     { return Operand{Mode: Rel8, Label: label} }
func BranchLong(label string) Operand { return Operand{Mode: Rel16, Label: label} }
func AbsLabel(label string, off int) Operand {
	return Operand{Mode: Abs, Label: label, Value: off}
}
func AbsXLabel(label string, off int) Operand {
	return Operand{Mode: AbsX, Label: label, Value: off}
}
func AbsYLabel(label string, off int) Operand {
	return Operand{Mode: AbsY, Label: label, Value: off}
}
func LongLabel(label string, off int) Operand {
	return Operand{Mode: Long, Label: label, Value: off}
}
func LongXLabel(label string, off int) Operand {
	return Operand{Mode: LongX, Label: label, Value: off}
}

// Imm16Label はラベルのアドレス(下位 16 ビット)を 16 ビット即値にする。
func Imm16Label(label string, off int) Operand {
	return Operand{Mode: Imm16, Label: label, Value: off}
}

// Imm8Low はラベルのアドレスの下位バイト(bit 0〜7)を 8 ビット即値にする。
func Imm8Low(label string, off int) Operand {
	return Operand{Mode: Imm8, Label: label, Value: off}
}

// Imm8High はラベルのアドレスの bit 8〜15 を 8 ビット即値にする。
func Imm8High(label string, off int) Operand {
	return Operand{Mode: Imm8, Label: label, Value: off, pick: pickHigh}
}

// Imm16Bank はラベルのアドレスのバンクバイトを 16 ビット即値(上位バイトは 0)にする。
// LDX #bank / STX で、A を使わずにバンクを zp へ書くのに使う。
func Imm16Bank(label string, off int) Operand {
	return Operand{Mode: Imm16, Label: label, Value: off, pick: pickBank}
}

// Imm8Bank はラベルのアドレスのバンクバイト(bit 16〜23)を 8 ビット即値にする。
func Imm8Bank(label string, off int) Operand {
	return Operand{Mode: Imm8, Label: label, Value: off, pick: pickBank}
}

// fixup は、ラベルの解決を待っている書き込み位置。
type fixup struct {
	pos    int // buf 内の書き込み位置
	size   int // 書き込むバイト数
	label  string
	addend int
	pick   pick   // どのバイトを取り出すか(即値用)
	rel    bool   // 相対分岐か
	next   uint32 // 相対分岐の基準(命令の次のアドレス)
	line   string // エラー表示用の命令の説明
}

type pick int

const (
	pickAll  pick = iota // size バイトぶんの値をそのまま
	pickHigh             // bit 8〜15
	pickBank             // bit 16〜23
)

// Asm は 1 つの連続したコード領域(1 バンク内)を組み立てる。
type Asm struct {
	origin uint32 // buf[0] の CPU アドレス(24 ビット)
	buf    []byte
	labels map[string]uint32
	fixups []fixup
	errs   []error

	// Trace が true のあいだに出力した命令とラベルは、Listing で取り出せる。
	Trace bool
	trace []listLine

	// Extern は、この領域にないラベル(別のバンクのラベル)のアドレスを引く。nil なら引かない。
	Extern func(name string) (uint32, bool)
}

// New は origin(24 ビットの CPU アドレス)から始まる領域を作る。
func New(origin uint32) *Asm {
	return &Asm{origin: origin, labels: map[string]uint32{}}
}

// PC は次に出力するバイトの CPU アドレス。
func (a *Asm) PC() uint32 { return a.origin + uint32(len(a.buf)) }

// Len は出力済みのバイト数。
func (a *Asm) Len() int { return len(a.buf) }

func (a *Asm) errorf(format string, args ...any) {
	a.errs = append(a.errs, fmt.Errorf("asm %06X: "+format, append([]any{a.PC()}, args...)...))
}

// Label は現在位置にラベルを定義する。
func (a *Asm) Label(name string) {
	if _, dup := a.labels[name]; dup {
		a.errorf("ラベル %q が重複しています", name)
		return
	}
	a.labels[name] = a.PC()
	a.traceLine(name + ":")
}

// Address はラベルの CPU アドレスを返す(Finish の前でも、定義済みなら引ける)。
func (a *Asm) Address(name string) (uint32, bool) {
	v, ok := a.labels[name]
	return v, ok
}

// Byte / Word / Long は生のデータを出力する(リトルエンディアン)。
func (a *Asm) Byte(bs ...byte) { a.buf = append(a.buf, bs...) }
func (a *Asm) Word(ws ...uint16) {
	for _, w := range ws {
		a.buf = append(a.buf, byte(w), byte(w>>8))
	}
}
func (a *Asm) Long(ls ...uint32) {
	for _, l := range ls {
		a.buf = append(a.buf, byte(l), byte(l>>8), byte(l>>16))
	}
}

// WordLabel は、ラベルのアドレス(下位 16 ビット)を 2 バイトのデータとして出力する(ジャンプ表など)。
func (a *Asm) WordLabel(label string, off int) {
	a.fixups = append(a.fixups, fixup{pos: len(a.buf), size: 2, label: label, addend: off, line: ".word " + label})
	a.buf = append(a.buf, 0, 0)
}

// Align は PC が n の倍数になるまで fill で埋める。
func (a *Asm) Align(n int, fill byte) {
	for int(a.PC())%n != 0 {
		a.buf = append(a.buf, fill)
	}
}

// Emit は命令を 1 つ出力する。
func (a *Asm) Emit(mn string, op Operand) {
	opcode, ok := Opcode(mn, op.Mode)
	if !ok {
		a.errorf("%s は %s のオペランドを取れません(使えるモード: %v)", mn, op.Mode, Modes(mn))
		return
	}
	desc := fmt.Sprintf("%s %s", mn, op.Mode)
	a.traceLine(strings.TrimSpace(mn + " " + op.String()))
	start := len(a.buf)
	a.buf = append(a.buf, opcode)
	size := op.Mode.OperandSize()
	next := a.origin + uint32(start) + uint32(1+size)

	if op.Mode == Block {
		// MVN/MVP はオブジェクトコード上 dst, src の順に並ぶ
		a.buf = append(a.buf, byte(op.Value2), byte(op.Value))
		if op.Value < 0 || op.Value > 0xFF || op.Value2 < 0 || op.Value2 > 0xFF {
			a.errorf("%s: バンク番号は 0〜255 です", desc)
		}
		return
	}
	if op.Label != "" {
		f := fixup{pos: len(a.buf), size: size, label: op.Label, addend: op.Value, pick: op.pick,
			rel: op.Mode == Rel8 || op.Mode == Rel16, line: desc, next: next}
		a.fixups = append(a.fixups, f)
		a.buf = append(a.buf, make([]byte, size)...)
		return
	}
	if size > 0 && !fits(op.Value, op.Mode) {
		a.errorf("%s: 値 %d は %d バイトに収まりません", desc, op.Value, size)
	}
	for i := 0; i < size; i++ {
		a.buf = append(a.buf, byte(op.Value>>(8*uint(i))))
	}
}

// fits は値がモードのオペランドに収まるかどうか。符号付き(負の数)も許す。
func fits(v int, mode Mode) bool {
	switch mode.OperandSize() {
	case 1:
		return v >= -0x80 && v <= 0xFF
	case 2:
		return v >= -0x8000 && v <= 0xFFFF
	case 3:
		return v >= -0x800000 && v <= 0xFFFFFF
	}
	return true
}

// Op は Emit の短縮形。
func (a *Asm) Op(mn string) { a.Emit(mn, None) }

// Finish はラベルを解決して機械語を返す。未定義ラベルや範囲外の分岐はエラー。
func (a *Asm) Finish() ([]byte, error) {
	for _, f := range a.fixups {
		target, ok := a.labels[f.label]
		if !ok && a.Extern != nil {
			target, ok = a.Extern(f.label)
		}
		if !ok {
			a.errs = append(a.errs, fmt.Errorf("asm: ラベル %q が定義されていません(%s)", f.label, f.line))
			continue
		}
		if f.rel {
			off := int64(target) + int64(f.addend) - int64(f.next)
			if f.size == 1 && (off < -128 || off > 127) {
				a.errs = append(a.errs, fmt.Errorf("asm: %s: ラベル %q への分岐が範囲外です(%d バイト)", f.line, f.label, off))
				continue
			}
			if f.size == 2 && (off < -32768 || off > 32767) {
				a.errs = append(a.errs, fmt.Errorf("asm: %s: ラベル %q への分岐が範囲外です(%d バイト)", f.line, f.label, off))
				continue
			}
			for i := 0; i < f.size; i++ {
				a.buf[f.pos+i] = byte(off >> (8 * uint(i)))
			}
			continue
		}
		v := int64(target) + int64(f.addend)
		switch f.pick {
		case pickHigh:
			v >>= 8
		case pickBank:
			v >>= 16
		}
		for i := 0; i < f.size; i++ {
			a.buf[f.pos+i] = byte(v >> (8 * uint(i)))
		}
	}
	if len(a.errs) > 0 {
		return nil, a.errs[0]
	}
	return a.buf, nil
}

// Errors は蓄積したエラーをすべて返す(Finish の後に呼ぶと、解決時のエラーも含む)。
func (a *Asm) Errors() []error { return a.errs }

// Labels はラベル名とアドレスを、アドレス順に返す(デバッグ・マップ出力用)。
func (a *Asm) Labels() []LabelAddr {
	out := make([]LabelAddr, 0, len(a.labels))
	for n, ad := range a.labels {
		out = append(out, LabelAddr{n, ad})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Addr != out[j].Addr {
			return out[i].Addr < out[j].Addr
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// LabelAddr はラベルとそのアドレス。
type LabelAddr struct {
	Name string
	Addr uint32
}
