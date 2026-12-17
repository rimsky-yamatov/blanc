package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// objOf は識別子またはモジュールメンバー(player.x)が指す実体を返す。
func (g *gen) objOf(e ast.Expr) *check.Object {
	switch e := e.(type) {
	case *ast.Ident:
		return g.info.Uses[e]
	case *ast.FieldExpr:
		return g.info.Members[e]
	}
	return nil
}

// varPlace は式が名前で参照する変数なら、その配置を返す。
func (g *gen) varPlace(e ast.Expr) (*Place, bool) {
	o := g.objOf(e)
	if o == nil {
		return nil, false
	}
	switch o.Kind {
	case check.ObjGlobal, check.ObjLocal, check.ObjParam, check.ObjReg:
		p := g.lay.Places[o]
		return p, p != nil
	}
	return nil, false
}

// direct は、A を壊さずに演算命令のオペランドにできる式(定数と静的な変数)を返す。
func (g *gen) direct(e ast.Expr, wide bool) (asm.Operand, bool) {
	if c := g.info.Consts[e]; c != nil {
		return g.imm(constBits(c, g.info.Types[e]), wide), true
	}
	if p, ok := g.varPlace(e); ok && p.Kind != PlaceROM {
		return g.opAt(p, 0), true
	}
	return asm.Operand{}, false
}

// expr は式を評価して、結果を A に置く。評価後の A の幅は、式の型に合わせた状態になる。
// 3 バイトの値(u24・far ポインタ)は、下位 16 ビットが A、バンクが zpFarBank に入る。
func (g *gen) expr(e ast.Expr) {
	t := g.info.Types[e]
	sc, ok := scalarOf(t)
	if !ok {
		g.unsupported(e.Pos(), "型 %v の式", t)
		return
	}
	wide := sc.wide()
	if c := g.info.Consts[e]; c != nil {
		g.constToA(c, t, sc)
		return
	}
	switch x := e.(type) {
	case *ast.Ident, *ast.FieldExpr, *ast.IndexExpr:
		g.load(e, sc)
	case *ast.UnaryExpr:
		g.unary(x, sc)
	case *ast.BinaryExpr:
		g.binary(x, sc)
	case *ast.CallExpr:
		g.call(x)
	case *ast.CastExpr:
		g.cast(x, sc)
	case *ast.StringLit:
		g.loadFarRef(farRef{label: g.strLabel(x.Value)})
	default:
		g.unsupported(e.Pos(), "この式(%T)", e)
	}
	g.setM(wide)
}

// constToA は定数を A に読む(3 バイトの値はバンクも)。
func (g *gen) constToA(c *check.Value, t types.Type, sc scalar) {
	bits := constBits(c, t)
	if sc.size == 3 {
		g.setFarBank(int(bits>>16) & 0xFF)
	}
	g.setM(sc.wide())
	g.emit("LDA", g.imm(bits, sc.wide()))
}

// setFarBank は zpFarBank に定数のバンクを書く。A は壊さない(X を使う)。
func (g *gen) setFarBank(bank int) {
	if bank == 0 {
		g.emit("STZ", asm.Dir(zpFarBank))
		return
	}
	g.emit("LDX", asm.I16(bank))
	g.emit("STX", asm.Dir(zpFarBank))
}

// setFarBankLabel は zpFarBank に、ROM のラベルのバンクを書く。A は壊さない。
func (g *gen) setFarBankLabel(label string, off int) {
	g.emit("LDX", asm.Imm16Bank(label, off))
	g.emit("STX", asm.Dir(zpFarBank))
}

// load は場所(変数・要素・フィールド・ポインタの先)の値を A に読む。
func (g *gen) load(e ast.Expr, sc scalar) {
	l, ok := g.resolve(e)
	if !ok {
		g.unsupported(e.Pos(), "この式の読み出し(%T)", e)
		return
	}
	g.loadAcc(g.prepare(l), sc)
}

// ===== 単項演算 =====

func (g *gen) unary(e *ast.UnaryExpr, sc scalar) {
	switch e.Op {
	case token.STAR:
		g.load(e, sc)
		return
	case token.AMP:
		g.addrOf(e, sc)
		return
	}
	if sc.size == 3 {
		g.unary24(e)
		return
	}
	wide := sc.wide()
	mask := int64(0xFF)
	if wide {
		mask = 0xFFFF
	}
	switch e.Op {
	case token.MINUS:
		g.expr(e.X)
		g.setM(wide)
		g.emit("EOR", g.imm(mask, wide))
		g.emit("INC", asm.A)
	case token.TILDE:
		g.expr(e.X)
		g.setM(wide)
		g.emit("EOR", g.imm(mask, wide))
	case token.BANG:
		g.expr(e.X)
		g.setM(false)
		g.emit("EOR", asm.I8(1))
	default:
		g.unsupported(e.P, "単項演算子 %s", e.Op)
	}
}

// addrOf は &場所 を評価する。near ポインタは A、far ポインタは A とバンク(zpFarBank)になる。
func (g *gen) addrOf(e *ast.UnaryExpr, sc scalar) {
	if ref, ok := g.farRefOf(e); ok && sc.size == 3 {
		g.loadFarRef(ref)
		return
	}
	l, ok := g.resolve(e.X)
	if !ok {
		g.unsupported(e.P, "このアドレスの取得")
		return
	}
	far := sc.size == 3
	if l.kind == lPtr {
		g.addrOfPtr(l, far)
		return
	}
	p := l.place
	var base asm.Operand
	bank := 0
	switch p.Kind {
	case PlaceROM:
		base = asm.Imm16Label(p.Sym, l.off)
	case PlaceStack:
		base = asm.I16(1 + p.Addr + l.off) // g.pushed は下で足す
	case PlaceLong:
		base = asm.I16((p.Addr + l.off) & 0xFFFF)
		bank = (p.Addr + l.off) >> 16
	default:
		base = asm.I16(p.Addr + l.off)
	}
	if far {
		if p.Kind == PlaceROM {
			g.setFarBankLabel(p.Sym, l.off)
		} else {
			g.setFarBank(bank)
		}
	}
	stack := p.Kind == PlaceStack
	if len(l.dyn) > 0 {
		g.dynOffset(l.dyn)
		if stack {
			g.emit("STA", asm.Dir(zpTmp))
			g.op("TSC")
			g.op("CLC")
			g.emit("ADC", asm.Dir(zpTmp))
		}
		g.op("CLC")
	} else {
		g.setM(true)
		if stack {
			g.op("TSC")
		}
		g.op("CLC")
	}
	if stack {
		base.Value += g.pushed
	}
	if len(l.dyn) == 0 && !stack {
		g.emit("LDA", base)
		return
	}
	g.emit("ADC", base)
}

// addrOfPtr は &p[i]・&p.f・&*p のように、ポインタを基準にしたアドレスを求める。
func (g *gen) addrOfPtr(l *loc, far bool) {
	if len(l.dyn) == 0 {
		g.expr(l.ptr)
		if l.off != 0 {
			g.addToPtr(asm.I16(l.off), far)
		}
		return
	}
	g.dynOffset(l.dyn)
	held := g.saveTemp(l.ptr.Pos())
	g.expr(l.ptr)
	g.addToPtr(g.takeTemp(held), far)
	if l.off != 0 {
		g.addToPtr(asm.I16(l.off), far)
	}
}

// addToPtr はポインタ(A、far ならバンクも)に op を足す。far のときはバンクへ繰り上げる。
func (g *gen) addToPtr(op asm.Operand, far bool) {
	g.setM(true)
	g.op("CLC")
	g.emit("ADC", op)
	if far {
		skip := g.label("pc")
		g.emit("BCC", asm.Branch(skip))
		g.emit("INC", asm.Dir(zpFarBank))
		g.a.Label(skip)
	}
}

// ===== 二項演算 =====

var arithOps = map[token.Kind]string{
	token.PLUS: "ADC", token.MINUS: "SBC", token.AMP: "AND", token.PIPE: "ORA", token.CARET: "EOR",
}

func (g *gen) binary(e *ast.BinaryExpr, sc scalar) {
	wide := sc.wide()
	switch e.Op {
	case token.LAND, token.LOR, token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE:
		g.boolValue(e)
		return
	}
	if sc.size == 3 {
		g.binary24(e)
		return
	}
	switch e.Op {
	case token.SHL, token.SHR:
		g.shift(e, sc)
		return
	case token.STAR, token.SLASH, token.PERCENT:
		g.mulDiv(e, sc)
		return
	}
	mn, ok := arithOps[e.Op]
	if !ok {
		g.unsupported(e.P, "演算子 %s", e.Op)
		return
	}
	pre := func() {
		switch e.Op {
		case token.PLUS:
			g.op("CLC")
		case token.MINUS:
			g.op("SEC")
		}
	}
	if opnd, ok := g.direct(e.Y, wide); ok {
		g.expr(e.X)
		g.setM(wide)
		pre()
		g.emit(mn, opnd)
		return
	}
	// 右辺が単純でないときは、右辺を先に評価して一時領域に退避する。
	g.expr(e.Y)
	g.setM(wide)
	tmp := g.saveTemp(e.P)
	g.expr(e.X)
	opnd := g.takeTemp(tmp)
	g.setM(wide)
	pre()
	g.emit(mn, opnd)
}

// shift は定数のシフト量なら命令を量だけ繰り返し、変数のシフト量なら rt_shl16 などを呼ぶ。
func (g *gen) shift(e *ast.BinaryExpr, sc scalar) {
	wide := sc.wide()
	c := g.info.Consts[e.Y]
	if c == nil {
		g.varShift(e, sc)
		return
	}
	bits := int64(sc.size * 8)
	n := c.I
	g.expr(e.X)
	g.setM(wide)
	switch {
	case e.Op == token.SHL && n >= bits, e.Op == token.SHR && !sc.signed && n >= bits:
		g.emit("LDA", g.imm(0, wide))
	case e.Op == token.SHL && wide && n >= 8:
		// 8 ビット以上の左シフトは、バイトの入れ替え(XBA)で済ませる
		g.op("XBA")
		g.emit("AND", asm.I16(0xFF00))
		for i := int64(8); i < n; i++ {
			g.emit("ASL", asm.A)
		}
	case e.Op == token.SHL:
		for i := int64(0); i < n; i++ {
			g.emit("ASL", asm.A)
		}
	case !sc.signed && wide && n >= 8:
		g.op("XBA")
		g.emit("AND", asm.I16(0x00FF))
		for i := int64(8); i < n; i++ {
			g.emit("LSR", asm.A)
		}
	case !sc.signed:
		for i := int64(0); i < n; i++ {
			g.emit("LSR", asm.A)
		}
	default:
		// 算術シフト:符号ビットを C に入れてから ROR する。bits 以上のシフトは bits-1 と同じ結果。
		if n > bits-1 {
			n = bits - 1
		}
		sign := int64(1) << uint(bits-1)
		for i := int64(0); i < n; i++ {
			g.emit("CMP", g.imm(sign, wide))
			g.emit("ROR", asm.A)
		}
	}
}

// varShift は x << n と x >> n(n は変数)。A に値、X に量を入れてランタイムを呼ぶ。
func (g *gen) varShift(e *ast.BinaryExpr, sc scalar) {
	g.expr(e.Y)
	g.extend16(g.info.Types[e.Y])
	tmp := g.saveTemp(e.P)
	g.expr(e.X)
	switch {
	case e.Op == token.SHL:
		g.setM(true) // 上位バイトの内容は結果の下位バイトに影響しない
	default:
		g.extend16(g.info.Types[e.X])
	}
	op := g.takeTemp(tmp)
	g.setM(true)
	g.emit("LDX", op)
	switch {
	case e.Op == token.SHL:
		g.used["shl16"] = true
		g.rtCall(lblShl16)
	case sc.signed:
		g.used["sar16"] = true
		g.rtCall(lblSar16)
	default:
		g.used["shr16"] = true
		g.rtCall(lblShr16)
	}
}

// log2 は n が 2 の累乗なら、その指数を返す。
func log2(n int64) (int, bool) {
	if n <= 0 || n&(n-1) != 0 {
		return 0, false
	}
	k := 0
	for n > 1 {
		n >>= 1
		k++
	}
	return k, true
}

// mulDiv は乗算・除算・剰余。定数が 2 の累乗ならシフトとマスクで済ませ、それ以外は
// ランタイム(rt_mul16 / rt_udiv16 / rt_sdiv16)を呼ぶ。8 ビットの型も 16 ビットに拡張して計算し、
// 下位バイトを結果にする。除算は 0 に向かって丸め、剰余の符号は被除数と同じ。
// 0 で割ったときの結果は不定(符号なしなら商 0xFFFF、剰余は被除数)。
func (g *gen) mulDiv(e *ast.BinaryExpr, sc scalar) {
	wide := sc.wide()
	tx := g.info.Types[e.X]
	if c := g.info.Consts[e.Y]; c != nil {
		if k, pow2 := log2(c.I); pow2 {
			switch {
			case e.Op == token.STAR:
				g.expr(e.X)
				g.setM(wide)
				for i := 0; i < k; i++ {
					g.emit("ASL", asm.A)
				}
				return
			case e.Op == token.SLASH && !sc.signed:
				g.expr(e.X)
				g.setM(wide)
				for i := 0; i < k; i++ {
					g.emit("LSR", asm.A)
				}
				return
			case e.Op == token.PERCENT && !sc.signed:
				g.expr(e.X)
				g.setM(wide)
				g.emit("AND", g.imm(c.I-1, wide))
				return
			}
		}
		g.expr(e.X)
		g.extend16(tx)
		g.emit("LDX", asm.I16(int(c.I&0xFFFF)))
	} else {
		g.expr(e.Y)
		g.extend16(g.info.Types[e.Y])
		tmp := g.saveTemp(e.P)
		g.expr(e.X)
		g.extend16(tx)
		op := g.takeTemp(tmp)
		g.emit("LDX", op)
	}
	switch e.Op {
	case token.STAR:
		g.used["mul16"] = true
		g.rtCall(lblMul16)
	default:
		if sc.signed {
			g.used["sdiv16"] = true
			g.rtCall(lblSDiv16)
		} else {
			g.used["udiv16"] = true
			g.rtCall(lblUDiv16)
		}
		if e.Op == token.PERCENT {
			g.op("TXA") // 剰余は X
		}
	}
}

// ===== 条件 =====

// boolValue は比較・論理式の結果を 0 / 1 として A に作る。
func (g *gen) boolValue(e ast.Expr) {
	isFalse, end := g.label("f"), g.label("e")
	g.condJump(e, isFalse, false)
	g.setM(false)
	g.emit("LDA", asm.I8(1))
	g.jmp(end)
	g.place(isFalse)
	g.setM(false)
	g.emit("LDA", asm.I8(0))
	g.place(end)
	g.setM(false)
}

// condJump は、式 e の真偽が ifTrue のとき target へジャンプする(そうでなければ次へ進む)。
func (g *gen) condJump(e ast.Expr, target string, ifTrue bool) {
	if c := g.info.Consts[e]; c != nil {
		if (c.I != 0) == ifTrue {
			g.jmp(target)
		}
		return
	}
	switch x := e.(type) {
	case *ast.UnaryExpr:
		if x.Op == token.BANG {
			g.condJump(x.X, target, !ifTrue)
			return
		}
	case *ast.BinaryExpr:
		switch x.Op {
		case token.LAND:
			if ifTrue {
				skip := g.label("and")
				g.condJump(x.X, skip, false)
				g.condJump(x.Y, target, true)
				g.place(skip)
			} else {
				g.condJump(x.X, target, false)
				g.condJump(x.Y, target, false)
			}
			return
		case token.LOR:
			if ifTrue {
				g.condJump(x.X, target, true)
				g.condJump(x.Y, target, true)
			} else {
				skip := g.label("or")
				g.condJump(x.X, skip, true)
				g.condJump(x.Y, target, false)
				g.place(skip)
			}
			return
		case token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE:
			g.compare(x, target, ifTrue)
			return
		}
	}
	// 値が bool の式
	g.expr(e)
	g.setM(false)
	g.emit("CMP", asm.I8(0))
	if ifTrue {
		g.jcc("BNE", target)
	} else {
		g.jcc("BEQ", target)
	}
}

// compare は a op b を比較して、結果が ifTrue のとき target へジャンプする。
// 符号付きの比較は、両辺の符号ビットを反転して符号なしの比較に直す。
func (g *gen) compare(x *ast.BinaryExpr, target string, ifTrue bool) {
	t := g.info.Types[x.X]
	sc, ok := scalarOf(t)
	if !ok {
		g.unsupported(x.P, "型 %v の比較", t)
		return
	}
	wide := sc.wide()
	mask := int64(0xFF)
	sign := int64(0x80)
	if wide {
		mask, sign = 0xFFFF, 0x8000
	}
	switch {
	case sc.size == 3:
		g.compare24(x)
	case !sc.signed:
		if opnd, ok := g.direct(x.Y, wide); ok {
			g.expr(x.X)
			g.setM(wide)
			g.emit("CMP", opnd)
		} else {
			g.expr(x.Y)
			g.setM(wide)
			tmp := g.saveTemp(x.P)
			g.expr(x.X)
			opnd := g.takeTemp(tmp)
			g.setM(wide)
			g.emit("CMP", opnd)
		}
	default:
		if c := g.info.Consts[x.Y]; c != nil {
			g.expr(x.X)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			g.emit("CMP", g.imm((constBits(c, t)^sign)&mask, wide))
		} else {
			g.expr(x.Y)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			tmp := g.saveTemp(x.P)
			g.expr(x.X)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			opnd := g.takeTemp(tmp)
			g.setM(wide)
			g.emit("CMP", opnd)
		}
	}

	// ここでは C = (a >= b)、Z = (a == b)(符号なしの比較として)。
	switch x.Op {
	case token.EQ:
		g.branch(ifTrue, "BEQ", "BNE", target)
	case token.NEQ:
		g.branch(ifTrue, "BNE", "BEQ", target)
	case token.LT:
		g.branch(ifTrue, "BCC", "BCS", target)
	case token.GTE:
		g.branch(ifTrue, "BCS", "BCC", target)
	case token.LTE: // a < b または a == b
		if ifTrue {
			g.jcc("BCC", target)
			g.jcc("BEQ", target)
		} else { // a > b:Z = 0 かつ C = 1
			g.greater(target)
		}
	case token.GT:
		if ifTrue {
			g.greater(target)
		} else { // a <= b
			g.jcc("BCC", target)
			g.jcc("BEQ", target)
		}
	}
}

func (g *gen) branch(ifTrue bool, whenTrue, whenFalse, target string) {
	if ifTrue {
		g.jcc(whenTrue, target)
	} else {
		g.jcc(whenFalse, target)
	}
}

// greater は「Z = 0 かつ C = 1」(符号なしの a > b)のときだけ target へジャンプする。
func (g *gen) greater(target string) {
	g.canon()
	skip := g.label("gt")
	g.emit("BEQ", asm.Branch(skip))
	g.jcc("BCS", target)
	g.a.Label(skip)
}

// ===== キャスト =====

func (g *gen) cast(e *ast.CastExpr, to scalar) {
	toT, fromT := g.info.Types[e], g.info.Types[e.X]
	fs, ok := scalarOf(fromT)
	if !ok {
		g.unsupported(e.P, "型 %v からのキャスト", fromT)
		return
	}
	g.expr(e.X)
	fix88 := func(t types.Type) bool { return t == types.TFx88 }
	switch {
	case fix88(fromT) && fix88(toT):
	case fix88(toT): // 整数 → fx8_8:整数部は上位バイト
		if fs.size == 3 {
			g.setM(true)
		} else {
			g.extend16(fromT)
		}
		g.op("XBA")
		g.emit("AND", asm.I16(0xFF00))
	case fix88(fromT): // fx8_8 → 整数:整数部(上位バイト、符号付き)を取り出す
		if to.size == 3 {
			g.unsupported(e.P, "fx8_8 から %v へのキャスト", toT)
			return
		}
		g.setM(true)
		g.op("XBA")
		if to.size == 2 {
			g.emit("AND", asm.I16(0x00FF))
			g.emit("EOR", asm.I16(0x0080))
			g.op("SEC")
			g.emit("SBC", asm.I16(0x0080))
		}
	case fs.size == to.size:
		// 同じ幅:ビット列はそのまま
	case to.size == 3: // 拡張して、バンクを作る
		if fs.size == 1 {
			g.extend16(fromT)
		}
		g.setM(true)
		g.emit("STZ", asm.Dir(zpFarBank))
		if fs.signed {
			pos := g.label("sx")
			g.emit("CMP", asm.I16(0x8000))
			g.emit("BCC", asm.Branch(pos))
			g.emit("LDX", asm.I16(0xFF))
			g.emit("STX", asm.Dir(zpFarBank))
			g.a.Label(pos)
		}
	case fs.size == 3 && to.size == 2:
		g.setM(true) // バンクを捨てる
	case fs.size >= 2 && to.size == 1:
		g.setM(false) // 下位バイトを残す
	case fs.size == 1 && to.size == 2:
		g.extend16(fromT)
	}
}

// loadFarRef は静的な far 参照のアドレスを A とバンク(zpFarBank)に読む。
func (g *gen) loadFarRef(r farRef) {
	if r.label != "" {
		g.setFarBankLabel(r.label, r.off)
		g.setM(true)
		g.emit("LDA", asm.Imm16Label(r.label, r.off))
		return
	}
	g.setFarBank(int(r.addr >> 16))
	g.setM(true)
	g.emit("LDA", asm.I16(int(r.addr&0xFFFF)))
}
