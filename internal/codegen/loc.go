package codegen

import (
	"fmt"

	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// 変数・配列の要素・構造体のフィールド・ポインタの先(以下「場所」)の読み書きを生成する。
//
// 場所は 2 段階で扱う。resolve が式を「どこに置かれているか」の記述(loc)にし(コードは出さない)、
// prepare が実行時に決まる部分(添字・ポインタ)を計算して、読み書きに使うアドレッシングを返す。
// prepare のあと、読み書きの命令は間に何も挟まずに出すこと(X・Y・zpPtr を使うため)。

type locKind int

const (
	lStatic locKind = iota // 変数の中(静的な場所 + 定数のずれ + 実行時の添字)
	lPtr                   // ポインタの先(ポインタ + 定数のずれ + 実行時の添字)
)

// dynTerm は実行時に決まる添字の項(添字の値 × 要素のバイト数)。
type dynTerm struct {
	e     ast.Expr
	scale int
}

type loc struct {
	kind  locKind
	place *Place   // lStatic
	ptr   ast.Expr // lPtr:ポインタの値を表す式
	far   bool     // lPtr:far ポインタか
	off   int      // 定数のずれ(バイト)
	dyn   []dynTerm
	typ   types.Type // 場所に置かれる値の型
}

// simple は、読み書きの前に準備のコードがいらない場所(静的で、実行時の添字がない)かどうか。
func (l *loc) simple() bool { return l.kind == lStatic && len(l.dyn) == 0 }

// typeOf は式の型を返す。宣言の名前(var u8 x = ...)には式の型が記録されないので、変数の型を使う。
func (g *gen) typeOf(e ast.Expr) types.Type {
	if o := g.objOf(e); o != nil && o.Type != nil {
		switch o.Kind {
		case check.ObjGlobal, check.ObjLocal, check.ObjParam, check.ObjReg:
			return o.Type
		}
	}
	return g.info.Types[e]
}

// resolve は場所を表す式を loc にする。場所でない式(関数の戻り値など)は false を返す。
func (g *gen) resolve(e ast.Expr) (*loc, bool) {
	if p, ok := g.varPlace(e); ok {
		return &loc{kind: lStatic, place: p, typ: g.typeOf(e)}, true
	}
	switch x := e.(type) {
	case *ast.FieldExpr:
		f := g.info.Fields[x]
		if f == nil {
			return nil, false
		}
		if p, isPtr := g.info.Types[x.X].(*types.Pointer); isPtr {
			return &loc{kind: lPtr, ptr: x.X, far: p.Far, off: f.Offset, typ: f.Type}, true
		}
		base, ok := g.resolve(x.X)
		if !ok {
			return nil, false
		}
		base.off += f.Offset
		base.typ = f.Type
		return base, true
	case *ast.IndexExpr:
		elem := g.info.Types[x]
		var base *loc
		switch t := g.info.Types[x.X].(type) {
		case *types.Array:
			b, ok := g.resolve(x.X)
			if !ok {
				return nil, false
			}
			base = b
		case *types.Pointer:
			base = &loc{kind: lPtr, ptr: x.X, far: t.Far}
		default:
			return nil, false
		}
		if c := g.info.Consts[x.Index]; c != nil {
			base.off += int(c.I) * elem.Size()
		} else if elem.Size() > 0 {
			base.dyn = append(base.dyn, dynTerm{x.Index, elem.Size()})
		}
		base.typ = elem
		return base, true
	case *ast.UnaryExpr:
		if x.Op == token.STAR {
			if p, ok := g.info.Types[x.X].(*types.Pointer); ok {
				return &loc{kind: lPtr, ptr: x.X, far: p.Far, typ: p.Elem}, true
			}
		}
	}
	return nil, false
}

// ===== アクセス =====

type accKind int

const (
	accStatic accKind = iota // 直接のアドレス(ずれは定数)
	accX                     // 直接のアドレス + X(X は実行時の添字のバイト数)
	accPtr                   // zp のポインタの先 (zp) / (zp),Y / [zp] / [zp],Y
)

// access は prepare で準備した場所の読み書きの方法。
type access struct {
	kind  accKind
	place *Place
	off   int
	zp    int  // accPtr:ポインタのある zp
	far   bool // accPtr:24 ビットのポインタ([zp] 形式)
	useY  bool // accPtr:Y をずれに使う
	y     int  // accPtr:いまの Y が、ずれの何バイト先を指しているか(INY / DEY で動かした分)
}

// opAt は変数の場所の、先頭から off バイト先のオペランド。rec 関数のスタック上の変数は、
// フレームの下に積んだバイト数を補正したスタック相対になる。
func (g *gen) opAt(p *Place, off int) asm.Operand {
	if p.Kind == PlaceStack {
		sr := 1 + p.Addr + off + g.pushed
		if sr > 255 {
			g.errs = append(g.errs, fmt.Errorf("rec 関数のスタックフレームが大きすぎて、変数を参照できません"))
			sr = 0
		}
		return asm.StackRel(sr)
	}
	return placeOperand(p, off)
}

// operand は access の k バイト目のオペランド。ポインタ経由のときは、必要なら Y を動かす
// (INY / DEY を出す)ので、読み書きの直前に呼ぶこと。
func (g *gen) operand(a *access, k int) asm.Operand {
	switch a.kind {
	case accStatic:
		return g.opAt(a.place, a.off+k)
	case accX:
		p := a.place
		switch p.Kind {
		case PlaceDP:
			return asm.DirX(p.Addr + a.off + k)
		case PlaceAbs:
			return asm.AbsXAt(p.Addr + a.off + k)
		case PlaceLong:
			return asm.LongXAt(p.Addr + a.off + k)
		case PlaceROM:
			if p.Bank != 0 {
				return asm.LongXLabel(p.Sym, a.off+k)
			}
			return asm.AbsXLabel(p.Sym, a.off+k)
		}
		panic("codegen: X 添字で参照できない配置")
	}
	if !a.useY {
		if k != 0 {
			panic("codegen: Y なしのポインタで 2 バイト目を参照")
		}
		if a.far {
			return asm.DirIndL(a.zp)
		}
		return asm.DirInd(a.zp)
	}
	for a.y < k {
		g.op("INY")
		a.y++
	}
	for a.y > k {
		g.op("DEY")
		a.y--
	}
	if a.far {
		return asm.DirIndLY(a.zp)
	}
	return asm.DirIndY(a.zp)
}

// loadAcc は場所の値を A に読む。3 バイトの値(u24・far ポインタ)は、下位 16 ビットが A、
// バンクが zpFarBank になる。
func (g *gen) loadAcc(a *access, sc scalar) {
	if sc.size == 3 {
		g.setM(false)
		g.emit("LDA", g.operand(a, 2))
		g.emit("STA", asm.Dir(zpFarBank))
	}
	g.setM(sc.wide())
	g.emit("LDA", g.operand(a, 0))
}

// storeAcc は A(3 バイトの値は zpFarBank も)を場所に書く。A は壊れる。
func (g *gen) storeAcc(a *access, sc scalar) {
	g.setM(sc.wide())
	g.emit("STA", g.operand(a, 0))
	if sc.size == 3 {
		g.setM(false)
		g.emit("LDA", asm.Dir(zpFarBank))
		g.emit("STA", g.operand(a, 2))
	}
}

// ===== 準備 =====

// prepare は場所の実行時に決まる部分(添字・ポインタ)を計算して、読み書き用の access を返す。
// 戻ったあとの A は不定。
func (g *gen) prepare(l *loc) *access {
	size := l.typ.Size()
	if l.kind == lStatic {
		if len(l.dyn) == 0 {
			return &access{kind: accStatic, place: l.place, off: l.off}
		}
		if l.place.Kind == PlaceStack {
			return g.prepareStackDyn(l, size)
		}
		g.dynOffset(l.dyn)
		g.op("TAX")
		return &access{kind: accX, place: l.place, off: l.off}
	}
	return g.preparePtr(l, size)
}

// prepareStackDyn は rec 関数のスタック上の配列を、実行時の添字で参照する。
// X 添字のスタック相対はないので、アドレスを計算して zpPtr に置く。
func (g *gen) prepareStackDyn(l *loc, size int) *access {
	g.dynOffset(l.dyn)
	g.emit("STA", asm.Dir(zpTmp))
	g.op("TSC")
	g.op("CLC")
	g.emit("ADC", asm.Dir(zpTmp))
	g.op("CLC")
	g.emit("ADC", asm.I16(1+l.place.Addr+l.off+g.pushed))
	g.emit("STA", asm.Dir(zpPtr))
	return g.ptrAccess(zpPtr, false, size > 2)
}

// ptrAccess は zp のポインタを使う access を作る。useY のときは Y を 0 にする。
func (g *gen) ptrAccess(zp int, far, useY bool) *access {
	if useY {
		g.emit("LDY", asm.I16(0))
	}
	return &access{kind: accPtr, zp: zp, far: far, useY: useY}
}

// ptrInZP は、ポインタの値がすでにダイレクトページの変数に入っているとき、その zp アドレスを返す。
func (g *gen) ptrInZP(e ast.Expr) (int, bool) {
	l, ok := g.resolve(e)
	if ok && l.simple() && l.place.Kind == PlaceDP {
		return l.place.Addr + l.off, true
	}
	return 0, false
}

// isStaticVar は式が静的な変数(読んでも X・Y・zpPtr を使わない)かどうか。
func (g *gen) isStaticVar(e ast.Expr) bool {
	l, ok := g.resolve(e)
	return ok && l.simple()
}

func (g *gen) preparePtr(l *loc, size int) *access {
	hasDyn := len(l.dyn) > 0
	useY := hasDyn || l.off != 0 || size > 2
	zp, inZP := g.ptrInZP(l.ptr)
	cheap := inZP || g.isStaticVar(l.ptr)

	var held *temp
	if hasDyn {
		g.dynOffset(l.dyn)
		if l.off != 0 {
			g.setM(true)
			g.op("CLC")
			g.emit("ADC", asm.I16(l.off))
		}
		if cheap {
			g.op("TAY") // ポインタの読み込みは A だけを使うので、Y に置いたままでよい
		} else {
			t := g.saveTemp(l.ptr.Pos())
			held = &t
		}
	}
	if !inZP {
		g.loadPtr(l.ptr, l.far)
		zp = zpPtr
	}
	switch {
	case held != nil:
		op := g.takeTemp(*held)
		g.emit("LDY", op)
	case !hasDyn && useY:
		g.emit("LDY", asm.I16(l.off))
	}
	return &access{kind: accPtr, zp: zp, far: l.far, useY: useY}
}

// loadPtr はポインタの値を zpPtr(far のときはバンクも)に置く。
func (g *gen) loadPtr(e ast.Expr, far bool) {
	if l, ok := g.resolve(e); ok && l.simple() {
		g.setM(true)
		g.emit("LDA", g.opAt(l.place, l.off))
		g.emit("STA", asm.Dir(zpPtr))
		if far {
			g.setM(false)
			g.emit("LDA", g.opAt(l.place, l.off+2))
			g.emit("STA", asm.Dir(zpPtr+2))
		}
		return
	}
	g.expr(e) // far のときは、下位 16 ビットが A、バンクが zpFarBank
	g.setM(true)
	g.emit("STA", asm.Dir(zpPtr))
	if far {
		g.setM(false)
		g.emit("LDA", asm.Dir(zpFarBank))
		g.emit("STA", asm.Dir(zpPtr+2))
	}
}

// dynOffset は実行時の添字の項の合計(バイト数)を A(16 ビット)に求める。
func (g *gen) dynOffset(terms []dynTerm) {
	for i, t := range terms {
		var held temp
		if i > 0 {
			g.setM(true)
			held = g.saveTemp(t.e.Pos())
		}
		g.expr(t.e)
		g.extend16(g.info.Types[t.e])
		g.mulConst(t.scale)
		if i > 0 {
			op := g.takeTemp(held)
			g.setM(true)
			g.op("CLC")
			g.emit("ADC", op)
		}
	}
}

// extend16 は、A の値(型 t)を 16 ビットにそろえる(符号なしはゼロ拡張、符号付きは符号拡張)。
// 添字・乗除算の準備に使う。
func (g *gen) extend16(t types.Type) {
	sc, ok := scalarOf(t)
	if !ok || sc.size != 1 {
		g.setM(true)
		return
	}
	g.setM(true)
	g.emit("AND", asm.I16(0x00FF))
	if sc.signed {
		g.emit("EOR", asm.I16(0x0080))
		g.op("SEC")
		g.emit("SBC", asm.I16(0x0080))
	}
}

// mulConst は A(16 ビット)に定数 n をかける。
func (g *gen) mulConst(n int) {
	switch {
	case n <= 1:
	case n&(n-1) == 0:
		g.setM(true)
		for ; n > 1; n >>= 1 {
			g.emit("ASL", asm.A)
		}
	default:
		g.setM(true)
		g.emit("LDX", asm.I16(n))
		g.used["mul16"] = true
		g.rtCall(lblMul16)
	}
}
