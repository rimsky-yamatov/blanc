package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
)

// 3 バイトの値(u24・far ポインタ)の演算。値は、下位 16 ビットが A、バンク(上位 8 ビット)が
// zpFarBank に入る。2 項演算は、右辺を先に評価して一時領域に退避し、左辺を A / zpFarBank に
// 評価してから、下位 16 ビット → バンクの順に演算する(桁上がり・借りはキャリーで運ぶ)。

// direct24 は、A・zpFarBank を壊さずに演算のオペランドにできる 3 バイトの式(定数と静的な変数)。
// ldx が true のとき、LDX / LDY で読めるオペランド(スタック相対・long は不可)に限る。
func (g *gen) direct24(e ast.Expr, ldx bool) (lo, hi asm.Operand, ok bool) {
	if c := g.info.Consts[e]; c != nil {
		bits := constBits(c, g.info.Types[e])
		return asm.I16(int(bits & 0xFFFF)), asm.I8(int(bits>>16) & 0xFF), true
	}
	if p, isVar := g.varPlace(e); isVar && p.Kind != PlaceROM {
		if ldx && (p.Kind == PlaceStack || p.Kind == PlaceLong) {
			return lo, hi, false
		}
		return g.opAt(p, 0), g.opAt(p, 2), true
	}
	return lo, hi, false
}

// eval24 は右辺 y を先に評価して退避し、左辺 x を A / zpFarBank に評価する。
// 戻り値は、右辺の下位 16 ビットとバンクのオペランド(すぐ次の命令で使うこと)。
func (g *gen) eval24(x, y ast.Expr, ldx bool) (lo, hi asm.Operand) {
	if l, h, ok := g.direct24(y, ldx); ok {
		g.expr(x)
		return l, h
	}
	g.expr(y)
	g.setM(true)
	tl := g.saveTemp(y.Pos())
	g.setM(false)
	g.emit("LDA", asm.Dir(zpFarBank))
	th := g.saveTemp(y.Pos())
	g.expr(x)
	hi = g.takeTempAt(th, zpTmp2)
	lo = g.takeTempAt(tl, zpTmp)
	return lo, hi
}

func (g *gen) binary24(e *ast.BinaryExpr) {
	switch e.Op {
	case token.PLUS, token.MINUS, token.AMP, token.PIPE, token.CARET:
		lo, hi := g.eval24(e.X, e.Y, false)
		mn := arithOps[e.Op]
		g.setM(true)
		switch e.Op {
		case token.PLUS:
			g.op("CLC")
		case token.MINUS:
			g.op("SEC")
		}
		g.emit(mn, lo)
		g.op("TAX") // 下位 16 ビットの結果(キャリーは保たれる)
		g.setM(false)
		g.emit("LDA", asm.Dir(zpFarBank))
		g.emit(mn, hi)
		g.emit("STA", asm.Dir(zpFarBank))
		g.setM(true)
		g.op("TXA")
	case token.SHL, token.SHR:
		g.shift24(e)
	case token.STAR, token.SLASH, token.PERCENT:
		g.mulDiv24(e)
	default:
		g.unsupported(e.P, "u24・far ポインタの演算 %s", e.Op)
	}
}

func (g *gen) unary24(e *ast.UnaryExpr) {
	g.expr(e.X)
	g.setM(true)
	g.emit("EOR", asm.I16(0xFFFF))
	g.op("TAX")
	g.setM(false)
	g.emit("LDA", asm.Dir(zpFarBank))
	g.emit("EOR", asm.I8(0xFF))
	g.emit("STA", asm.Dir(zpFarBank))
	g.setM(true)
	g.op("TXA")
	if e.Op == token.MINUS { // -x = ~x + 1
		skip := g.label("ng")
		g.emit("INC", asm.A)
		g.emit("BNE", asm.Branch(skip))
		g.emit("INC", asm.Dir(zpFarBank))
		g.a.Label(skip)
	}
}

// compare24 は 3 バイトの比較。バンク → 下位 16 ビットの順に比べ、符号なしの比較として
// C = (a >= b)、Z = (a == b) を残す。
func (g *gen) compare24(x *ast.BinaryExpr) {
	lo, hi := g.eval24(x.X, x.Y, false)
	g.setM(true)
	g.op("TAX")
	g.setM(false)
	g.emit("LDA", asm.Dir(zpFarBank))
	g.emit("CMP", hi)
	g.setM(true) // REP はフラグを変えない
	skip := g.label("c24")
	g.emit("BNE", asm.Branch(skip))
	g.op("TXA")
	g.emit("CMP", lo)
	g.a.Label(skip)
}

// shift24 は 3 バイトの値のシフト。定数なら 1 ビットずつ、変数ならランタイム。
func (g *gen) shift24(e *ast.BinaryExpr) {
	c := g.info.Consts[e.Y]
	if c == nil {
		g.expr(e.Y)
		g.extend16(g.info.Types[e.Y])
		tmp := g.saveTemp(e.P)
		g.expr(e.X)
		g.setM(true)
		op := g.takeTemp(tmp)
		g.emit("LDX", op)
		if e.Op == token.SHL {
			g.used["shl24"] = true
			g.rtCall(lblShl24)
		} else {
			g.used["shr24"] = true
			g.rtCall(lblShr24)
		}
		return
	}
	g.expr(e.X)
	g.setM(true)
	if c.I >= 24 {
		g.emit("LDA", asm.I16(0))
		g.emit("STZ", asm.Dir(zpFarBank))
		return
	}
	for i := int64(0); i < c.I; i++ {
		if e.Op == token.SHL {
			g.emit("ASL", asm.A)
			g.emit("ROL", asm.Dir(zpFarBank))
		} else {
			g.setM(false)
			g.emit("LSR", asm.Dir(zpFarBank))
			g.setM(true)
			g.emit("ROR", asm.A)
		}
	}
}

// mulDiv24 は 3 バイトの乗算・除算・剰余(符号なし)。左辺は A / zpFarBank、右辺は X(下位)/ Y(バンク)で
// ランタイムに渡す。
func (g *gen) mulDiv24(e *ast.BinaryExpr) {
	lo, hi := g.eval24(e.X, e.Y, true)
	g.setM(true)
	g.emit("LDX", lo)
	if hi.Mode == asm.Imm8 {
		hi = asm.I16(hi.Value)
	}
	g.emit("LDY", hi)
	switch e.Op {
	case token.STAR:
		g.used["mul24"] = true
		g.rtCall(lblMul24)
	default:
		g.used["udiv24"] = true
		g.rtCall(lblUDiv24)
		if e.Op == token.PERCENT { // 剰余は X(下位)と Y(バンク)
			g.op("TXA")
			g.emit("STY", asm.Dir(zpFarBank))
		}
	}
}
