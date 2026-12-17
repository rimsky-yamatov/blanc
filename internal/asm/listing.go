package asm

import (
	"fmt"
	"strings"
)

// 逆アセンブル風のリスト(デバッグ用)。Trace を true にして命令を出力すると、アドレスと命令の
// 行を Listing で取り出せる。コンパイラのコード生成を人が読んで確かめるために使う。

type listLine struct {
	addr uint32
	text string
}

// Listing は出力した命令とラベルを、アドレス順に整形した文字列で返す(Trace が false なら空)。
func (a *Asm) Listing() string {
	var b strings.Builder
	for _, l := range a.trace {
		if strings.HasSuffix(l.text, ":") {
			fmt.Fprintf(&b, "%s\n", l.text)
		} else {
			fmt.Fprintf(&b, "  %06X  %s\n", l.addr, l.text)
		}
	}
	return b.String()
}

func (a *Asm) traceLine(text string) {
	if a.Trace {
		a.trace = append(a.trace, listLine{a.PC(), text})
	}
}

// String は 65816 アセンブラ風の表記(例: `LDA #$1234`、`STA $2100`、`LDA label,X`)。
func (op Operand) String() string { return formatOperand(op) }

func formatOperand(op Operand) string {
	val := func(width int) string {
		if op.Label != "" {
			s := op.Label
			if op.Value > 0 {
				s += fmt.Sprintf("+%d", op.Value)
			} else if op.Value < 0 {
				s += fmt.Sprintf("%d", op.Value)
			}
			switch op.pick {
			case pickHigh:
				return ">" + s
			case pickBank:
				return "^" + s
			}
			return s
		}
		return fmt.Sprintf("$%0*X", width, op.Value&(1<<(uint(width)*4)-1))
	}
	switch op.Mode {
	case Imp:
		return ""
	case Acc:
		return "A"
	case Imm8:
		return "#" + val(2)
	case Imm16:
		return "#" + val(4)
	case Dp:
		return val(2)
	case DpX:
		return val(2) + ",X"
	case DpY:
		return val(2) + ",Y"
	case Abs:
		return val(4)
	case AbsX:
		return val(4) + ",X"
	case AbsY:
		return val(4) + ",Y"
	case Long:
		return val(6)
	case LongX:
		return val(6) + ",X"
	case Ind:
		return "(" + val(4) + ")"
	case IndX:
		return "(" + val(4) + ",X)"
	case IndL:
		return "[" + val(4) + "]"
	case DpInd:
		return "(" + val(2) + ")"
	case DpIndX:
		return "(" + val(2) + ",X)"
	case DpIndY:
		return "(" + val(2) + "),Y"
	case DpIndL:
		return "[" + val(2) + "]"
	case DpIndLY:
		return "[" + val(2) + "],Y"
	case SR:
		return val(2) + ",S"
	case SRIndY:
		return "(" + val(2) + ",S),Y"
	case Rel8, Rel16:
		return val(4)
	case Block:
		return fmt.Sprintf("$%02X,$%02X", op.Value&0xFF, op.Value2&0xFF)
	}
	return ""
}
