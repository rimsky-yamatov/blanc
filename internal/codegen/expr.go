package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/token"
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

// varPlace は式が静的な場所にある変数なら、その配置を返す。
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
		return placeOperand(p, 0), true
	}
	return asm.Operand{}, false
}

// expr は式を評価して、結果を A に置く。評価後の A の幅は、式の型に合わせた状態になる。
func (g *gen) expr(e ast.Expr) {
	t := g.info.Types[e]
	sc, ok := scalarOf(t)
	if !ok {
		g.unsupported(e.Pos(), "型 %v の式", t)
		return
	}
	wide := sc.size == 2
	if c := g.info.Consts[e]; c != nil {
		g.setM(wide)
		g.emit("LDA", g.imm(constBits(c, t), wide))
		return
	}
	switch e := e.(type) {
	case *ast.Ident, *ast.FieldExpr:
		if p, ok := g.varPlace(e); ok {
			g.setM(wide)
			g.emit("LDA", placeOperand(p, 0))
		} else {
			g.unsupported(e.Pos(), "この変数の読み出し(配列・構造体・rec 関数のローカル)")
		}
	case *ast.UnaryExpr:
		g.unary(e, sc)
	case *ast.BinaryExpr:
		g.binary(e, sc)
	case *ast.CallExpr:
		g.call(e)
	case *ast.CastExpr:
		g.cast(e, sc)
	default:
		g.unsupported(e.Pos(), "この式(%T)", e)
	}
	g.setM(wide)
}

// ===== 単項演算 =====

func (g *gen) unary(e *ast.UnaryExpr, sc scalar) {
	wide := sc.size == 2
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
		g.unsupported(e.P, "単項演算子 %s(ポインタの参照外しとアドレス取得は次の段階で対応します)", e.Op)
	}
}

// ===== 二項演算 =====

var arithOps = map[token.Kind]string{
	token.PLUS: "ADC", token.MINUS: "SBC", token.AMP: "AND", token.PIPE: "ORA", token.CARET: "EOR",
}

func (g *gen) binary(e *ast.BinaryExpr, sc scalar) {
	wide := sc.size == 2
	switch e.Op {
	case token.LAND, token.LOR, token.EQ, token.NEQ, token.LT, token.GT, token.LTE, token.GTE:
		g.boolValue(e)
		return
	case token.SHL, token.SHR:
		g.shift(e, sc)
		return
	case token.STAR, token.SLASH, token.PERCENT:
		g.unsupported(e.P, "乗算・除算・剰余(次の段階で対応します)")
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
	// 右辺が単純でないときは、右辺を先に評価して一時スロットに退避する。
	tmp := g.tempAlloc(e.P)
	g.expr(e.Y)
	g.setM(wide)
	g.emit("STA", asm.AbsAt(tmp))
	g.expr(e.X)
	g.setM(wide)
	pre()
	g.emit(mn, asm.AbsAt(tmp))
	g.tempFree()
}

// shift は定数のシフト量だけに対応する(命令を量だけ繰り返す)。
func (g *gen) shift(e *ast.BinaryExpr, sc scalar) {
	wide := sc.size == 2
	c := g.info.Consts[e.Y]
	if c == nil {
		g.unsupported(e.P, "シフト量が変数のシフト")
		return
	}
	bits := int64(sc.size * 8)
	n := c.I
	g.expr(e.X)
	g.setM(wide)
	switch {
	case e.Op == token.SHL && n >= bits, e.Op == token.SHR && !sc.signed && n >= bits:
		g.emit("LDA", g.imm(0, wide))
	case e.Op == token.SHL:
		for i := int64(0); i < n; i++ {
			g.emit("ASL", asm.A)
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
	wide := sc.size == 2
	mask := int64(0xFF)
	sign := int64(0x80)
	if wide {
		mask, sign = 0xFFFF, 0x8000
	}
	switch {
	case !sc.signed:
		if opnd, ok := g.direct(x.Y, wide); ok {
			g.expr(x.X)
			g.setM(wide)
			g.emit("CMP", opnd)
		} else {
			tmp := g.tempAlloc(x.P)
			g.expr(x.Y)
			g.setM(wide)
			g.emit("STA", asm.AbsAt(tmp))
			g.expr(x.X)
			g.setM(wide)
			g.emit("CMP", asm.AbsAt(tmp))
			g.tempFree()
		}
	default:
		if c := g.info.Consts[x.Y]; c != nil {
			g.expr(x.X)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			g.emit("CMP", g.imm((constBits(c, t)^sign)&mask, wide))
		} else {
			tmp := g.tempAlloc(x.P)
			g.expr(x.Y)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			g.emit("STA", asm.AbsAt(tmp))
			g.expr(x.X)
			g.setM(wide)
			g.emit("EOR", g.imm(sign, wide))
			g.emit("CMP", asm.AbsAt(tmp))
			g.tempFree()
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
	from := g.info.Types[e.X]
	fs, ok := scalarOf(from)
	if !ok {
		g.unsupported(e.P, "型 %v からのキャスト", from)
		return
	}
	g.expr(e.X)
	switch {
	case fs.size == to.size:
		// 同じ幅:ビット列はそのまま
	case fs.size == 2 && to.size == 1:
		g.setM(false) // 下位バイトを残す
	case fs.size == 1 && to.size == 2:
		g.setM(true)
		g.emit("AND", asm.I16(0x00FF))
		if fs.signed { // 符号拡張:((x & 0xFF) ^ 0x80) - 0x80
			g.emit("EOR", asm.I16(0x0080))
			g.op("SEC")
			g.emit("SBC", asm.I16(0x0080))
		}
	}
}

// ===== 関数呼び出し =====

func containsCall(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.CallExpr:
		return true
	case *ast.UnaryExpr:
		return containsCall(e.X)
	case *ast.BinaryExpr:
		return containsCall(e.X) || containsCall(e.Y)
	case *ast.CastExpr:
		return containsCall(e.X)
	case *ast.IndexExpr:
		return containsCall(e.X) || containsCall(e.Index)
	case *ast.FieldExpr:
		return containsCall(e.X)
	}
	return false
}

func (g *gen) call(e *ast.CallExpr) {
	o := g.objOf(e.Fun)
	if o == nil {
		g.unsupported(e.P, "この関数の呼び出し")
		return
	}
	if o.Kind == check.ObjBuiltin {
		g.builtinCall(o, e)
		return
	}
	f := o.Func
	if f.Rec {
		g.unsupported(e.P, "rec fn の呼び出し")
		return
	}
	g.storeArgs(e, f.Params)
	g.canon()
	g.emit("JSL", asm.LongLabel(fnLabel(f), 0))
	g.m16 = true // 戻ったときは常に正規状態。戻り値は A の下位(u8 なら下位バイト)
}

// storeArgs は引数を評価して、呼び出し先の引数スロットに書き込む。
func (g *gen) storeArgs(e *ast.CallExpr, params []*check.Object) {
	type slot struct {
		tmp  int
		wide bool
	}
	nested := false
	for _, a := range e.Args {
		if containsCall(a) {
			nested = true
		}
	}
	var held []slot
	for i, a := range e.Args {
		sc, ok := scalarOf(params[i].Type)
		if !ok {
			g.unsupported(a.Pos(), "型 %v の引数", params[i].Type)
			return
		}
		wide := sc.size == 2
		g.expr(a)
		g.setM(wide)
		if nested {
			// 引数の評価の途中で同じ関数が呼ばれて引数スロットを書き換えないよう、いったん退避する。
			tmp := g.tempAlloc(a.Pos())
			g.emit("STA", asm.AbsAt(tmp))
			held = append(held, slot{tmp, wide})
		} else {
			g.emit("STA", placeOperand(g.lay.Places[params[i]], 0))
		}
	}
	if nested {
		for i, h := range held {
			g.setM(h.wide)
			g.emit("LDA", asm.AbsAt(h.tmp))
			g.emit("STA", placeOperand(g.lay.Places[params[i]], 0))
		}
		for range held {
			g.tempFree()
		}
	}
}

// builtinCall は標準モジュールの関数と wait_vblank の呼び出しを生成する。
func (g *gen) builtinCall(o *check.Object, e *ast.CallExpr) {
	name := o.Name
	if o.Module != "" {
		name = o.Module + "." + o.Name
	}
	g.used[name] = true
	switch name {
	case "wait_vblank":
		g.rtCall(lblWaitVBlank)
	case "ppu.mode":
		g.rtCall(lblPPUMode) // 引数は定数 0 だけ(型検査が保証する)
	case "ppu.clear":
		g.rtCall(lblPPUClear)
	case "ppu.print":
		g.storeBuiltinArgs(e, []argSpec{{argByte, zpArgX}, {argByte, zpArgY}, {argFar, zpArgPtr}})
		g.rtCall(lblPPUPrint)
	case "ppu.screen_on":
		g.setM(false)
		g.emit("LDA", asm.I8(0x0F))
		g.emit("STA", asm.AbsAt(0x2100))
		g.emit("STZ", asm.Dir(zpScreenState))
	case "ppu.screen_off":
		g.setM(false)
		g.emit("LDA", asm.I8(0x8F))
		g.emit("STA", asm.AbsAt(0x2100))
		g.emit("LDA", asm.I8(0x80))
		g.emit("STA", asm.Dir(zpScreenState))
	case "joy.state":
		g.expr(e.Args[0])
		g.rtCall(lblJoyState)
	case "joy.held":
		g.joyHeld(e)
	default:
		g.unsupported(e.P, "%s(この標準モジュールの関数は次の段階で対応します)", name)
	}
}

// rtCall はランタイムルーチンを JSL で呼ぶ。戻ったときは正規状態。
func (g *gen) rtCall(label string) {
	g.canon()
	g.emit("JSL", asm.LongLabel(label, 0))
	g.m16 = true
}

// joyHeld は joy.held(port, button) = (joy.state(port) & button) == button。
func (g *gen) joyHeld(e *ast.CallExpr) {
	g.used["joy.state"] = true // joy.state のランタイムを使う
	tmp := g.tempAlloc(e.P)
	g.expr(e.Args[1]) // ボタンのビット(u16)
	g.setM(true)
	g.emit("STA", asm.AbsAt(tmp))
	g.expr(e.Args[0]) // ポート番号(u8)
	g.rtCall(lblJoyState)
	g.setM(true)
	g.emit("AND", asm.AbsAt(tmp))
	g.emit("CMP", asm.AbsAt(tmp))
	pressed, end := g.label("held"), g.label("hend")
	g.jcc("BEQ", pressed)
	g.setM(false)
	g.emit("LDA", asm.I8(0))
	g.jmp(end)
	g.place(pressed)
	g.setM(false)
	g.emit("LDA", asm.I8(1))
	g.place(end)
	g.tempFree()
}

// 標準モジュールの関数に渡す引数の種類。
type argKind int

const (
	argByte argKind = iota // u8
	argWord                // u16
	argFar                 // far ポインタ(静的な参照)
)

type argSpec struct {
	kind argKind
	zp   int // 書き込み先の zp アドレス
}

// storeBuiltinArgs はランタイムルーチンに渡す引数を、zp の所定の場所に書き込む。
func (g *gen) storeBuiltinArgs(e *ast.CallExpr, specs []argSpec) {
	nested := false
	for i, a := range e.Args {
		if specs[i].kind != argFar && containsCall(a) {
			nested = true
		}
	}
	type held struct {
		tmp  int
		spec argSpec
	}
	var hs []held
	store := func(spec argSpec, tmpAddr int, fromTemp bool) {
		g.setM(spec.kind == argWord)
		if fromTemp {
			g.emit("LDA", asm.AbsAt(tmpAddr))
		}
		g.emit("STA", asm.Dir(spec.zp))
	}
	for i, a := range e.Args {
		spec := specs[i]
		if spec.kind == argFar {
			continue // 後でまとめて(定数なので順序は関係ない)
		}
		g.expr(a)
		g.setM(spec.kind == argWord)
		if nested {
			// 引数の評価の途中でほかの呼び出しが同じ zp を書き換えないよう、いったん退避する。
			tmp := g.tempAlloc(a.Pos())
			g.emit("STA", asm.AbsAt(tmp))
			hs = append(hs, held{tmp, spec})
		} else {
			store(spec, 0, false)
		}
	}
	for _, h := range hs {
		store(h.spec, h.tmp, true)
	}
	for range hs {
		g.tempFree()
	}
	for i, a := range e.Args {
		if specs[i].kind != argFar {
			continue
		}
		ref, ok := g.farRefOf(a)
		if !ok {
			g.unsupported(a.Pos(), "far ポインタの引数は、文字列リテラル・&変数・far *T(&変数) の形だけ対応しています")
			return
		}
		g.storeFar(ref, specs[i].zp)
	}
}
