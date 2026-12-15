package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/token"
)

// temp は式の途中結果の置き場。
//
// 通常の関数では、関数ごとの静的な一時スロットを使う。rec 関数では、同じ関数が再帰で
// 呼ばれても値が壊れないよう、スタックに積む(2 バイト)。スタックに積んだ値は、
// 積んだ順の逆(後入れ先出し)でしか取り出せない。
type temp struct {
	addr  int // 静的な一時スロットのアドレス
	depth int // スタックに積んだ直後の g.pushed(rec 関数)
}

func (g *gen) inRec() bool { return g.fn != nil && g.fn.Rec }

// saveTemp は A の値を一時領域に退避する。呼び出し側は、値の幅に合わせて M を設定しておく
// (8 ビットの値は下位バイトだけが保存され、あとで同じ幅で読む)。
func (g *gen) saveTemp(pos token.Pos) temp {
	if g.inRec() {
		g.canon() // 2 バイト積む。A の隠れた上位バイトも積まれるが、使わない
		g.op("PHA")
		g.pushed += 2
		return temp{depth: g.pushed}
	}
	addr := g.tempAlloc(pos)
	g.emit("STA", asm.AbsAt(addr))
	return temp{addr: addr}
}

// takeTemp は退避した値を取り出して、演算命令のオペランドにする。取り出した一時領域は解放される。
// 返したオペランドは、すぐ次の命令で使うこと(rec 関数では zp の作業領域に取り出す)。
// X・Y は壊すが、A とキャリーは壊さない。
func (g *gen) takeTemp(t temp) asm.Operand {
	if g.inRec() {
		g.checkTop(t)
		g.op("PLX")
		g.pushed -= 2
		g.emit("STX", asm.Dir(zpTmp))
		return asm.Dir(zpTmp)
	}
	g.tempFree()
	return asm.AbsAt(t.addr)
}

// takeTempAt は takeTemp と同じだが、rec 関数では取り出した値を指定した zp に置く
// (2 つの一時値を同時に演算のオペランドにするとき、別々の zp を使う)。
func (g *gen) takeTempAt(t temp, zp int) asm.Operand {
	if g.inRec() {
		g.checkTop(t)
		g.op("PLX")
		g.pushed -= 2
		g.emit("STX", asm.Dir(zp))
		return asm.Dir(zp)
	}
	g.tempFree()
	return asm.AbsAt(t.addr)
}

// popTempA は退避した値を A に取り出して解放する(X・Y は壊さない)。
// A の幅は 16 ビット(8 ビットの値は下位バイトが有効)。
func (g *gen) popTempA(t temp) {
	if g.inRec() {
		g.checkTop(t)
		g.canon()
		g.op("PLA")
		g.pushed -= 2
		return
	}
	g.tempFree()
	g.setM(true)
	g.emit("LDA", asm.AbsAt(t.addr))
}

func (g *gen) checkTop(t temp) {
	if t.depth != g.pushed {
		panic("codegen: 一時領域を積んだ順の逆に取り出していません")
	}
}

// dropBytes は n バイト(偶数)をスタックから捨てる。A は保たれる。X・フラグは壊れる。
func (g *gen) dropBytes(n int) {
	switch {
	case n == 0:
	case n <= 8:
		for i := 0; i < n/2; i++ {
			g.op("PLX")
		}
	default:
		g.canon()
		g.op("TAY")
		g.op("TSC")
		g.op("CLC")
		g.emit("ADC", asm.I16(n))
		g.op("TCS")
		g.op("TYA")
	}
}
