package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

func (g *gen) stmts(list []ast.Stmt) {
	for _, s := range list {
		g.stmt(s)
	}
}

func (g *gen) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.Block:
		g.stmts(s.Stmts)
	case *ast.LocalVar:
		if s.Value != nil {
			g.storeTo(s.Name, s.Value)
		}
	case *ast.AssignStmt:
		g.assign(s)
	case *ast.ExprStmt:
		if call, ok := s.X.(*ast.CallExpr); ok {
			g.call(call)
		}
	case *ast.IfStmt:
		g.ifStmt(s)
	case *ast.WhileStmt:
		top, end := g.label("while"), g.label("wend")
		g.place(top)
		g.condJump(s.Cond, end, false)
		g.loopBody(s.Body, loop{brk: end, cont: top})
		g.jmp(top)
		g.place(end)
	case *ast.LoopStmt:
		top, end := g.label("loop"), g.label("lend")
		g.place(top)
		g.loopBody(s.Body, loop{brk: end, cont: top})
		g.jmp(top)
		g.place(end)
	case *ast.ForStmt:
		g.forStmt(s)
	case *ast.BreakStmt:
		g.jmp(g.loops[len(g.loops)-1].brk)
	case *ast.ContinueStmt:
		g.jmp(g.loops[len(g.loops)-1].cont)
	case *ast.ReturnStmt:
		g.returnStmt(s)
	case *ast.AsmStmt:
		g.asmBlock(s)
	default:
		g.unsupported(s.Pos(), "この文(%T)", s)
	}
}

func (g *gen) loopBody(b *ast.Block, l loop) {
	g.loops = append(g.loops, l)
	g.stmts(b.Stmts)
	g.loops = g.loops[:len(g.loops)-1]
}

func (g *gen) ifStmt(s *ast.IfStmt) {
	end := g.label("endif")
	if s.Else == nil {
		g.condJump(s.Cond, end, false)
		g.stmts(s.Then.Stmts)
		g.place(end)
		return
	}
	els := g.label("else")
	g.condJump(s.Cond, els, false)
	g.stmts(s.Then.Stmts)
	g.jmp(end)
	g.place(els)
	g.stmt(s.Else)
	g.place(end)
}

// storeTo は値 value を評価して、場所 dst に書き込む。
// 場所が静的なら値を A に求めて直接書く。添字やポインタがあるときは、それらの計算が A・X・Y を
// 使うので、値を先に評価して(必要なら一時領域に退避して)から場所を準備する。
func (g *gen) storeTo(dst ast.Expr, value ast.Expr) {
	l, ok := g.resolve(dst)
	if !ok {
		g.unsupported(dst.Pos(), "この代入先")
		return
	}
	sc, ok := scalarOf(l.typ)
	if !ok {
		g.unsupported(dst.Pos(), "型 %v の代入", l.typ)
		return
	}
	if l.simple() {
		g.expr(value)
		g.storeAcc(g.prepare(l), sc)
		return
	}
	if sc.size == 3 {
		// 3 バイトの値(下位 16 ビットが A、バンクが zpFarBank)は、場所の準備で zpFarBank や A が
		// 壊れるので、2 つの一時領域に退避してから書く。
		g.expr(value)
		g.setM(true)
		lo := g.saveTemp(dst.Pos())
		g.setM(false)
		g.emit("LDA", asm.Dir(zpFarBank))
		hi := g.saveTemp(dst.Pos())
		acc := g.prepare(l)
		g.popTempA(hi)
		g.setM(false)
		g.emit("STA", asm.Dir(zpFarBank))
		g.popTempA(lo)
		g.storeAcc(acc, sc)
		return
	}
	wide := sc.wide()
	if opnd, ok := g.direct(value, wide); ok {
		// 値の読み込みは X・Y・zpPtr を使わないので、場所の準備のあとで読める
		acc := g.prepare(l)
		g.setM(wide)
		g.emit("LDA", opnd)
		g.emit("STA", g.operand(acc, 0))
		return
	}
	g.expr(value)
	g.setM(wide)
	tmp := g.saveTemp(dst.Pos())
	acc := g.prepare(l)
	g.popTempA(tmp)
	g.setM(wide)
	g.emit("STA", g.operand(acc, 0))
}

var compoundOps = map[token.Kind]token.Kind{
	token.PLUS_ASSIGN: token.PLUS, token.MINUS_ASSIGN: token.MINUS,
	token.STAR_ASSIGN: token.STAR, token.SLASH_ASSIGN: token.SLASH,
	token.PERCENT_ASSIGN: token.PERCENT, token.AMP_ASSIGN: token.AMP,
	token.PIPE_ASSIGN: token.PIPE, token.CARET_ASSIGN: token.CARET,
	token.SHL_ASSIGN: token.SHL, token.SHR_ASSIGN: token.SHR,
}

func (g *gen) assign(s *ast.AssignStmt) {
	if s.Op == token.ASSIGN {
		g.storeTo(s.LHS, s.RHS)
		return
	}
	// x op= y は x = x op y と同じ。左辺の場所を 2 回計算するので、関数呼び出しを含む左辺は
	// 先にアドレスを 1 回だけ求めて、そのポインタ経由で書く。
	if containsCall(s.LHS) {
		g.compoundOnce(s, compoundOps[s.Op])
		return
	}
	if g.rmwDirect(s) {
		return
	}
	bin := &ast.BinaryExpr{P: s.P, Op: compoundOps[s.Op], X: s.LHS, Y: s.RHS}
	g.info.Types[bin] = g.info.Types[s.LHS]
	g.storeTo(s.LHS, bin)
}

func (g *gen) forStmt(s *ast.ForStmt) {
	// for v in a..b { body } は、v = a; while v < b { body; v += 1 } と同じ(b は毎回評価する)。
	top, cont, end := g.label("for"), g.label("fcont"), g.label("fend")
	g.storeTo(s.Var, s.From)
	g.place(top)
	g.condJump(&ast.BinaryExpr{P: s.P, Op: token.LT, X: s.Var, Y: s.To}, end, false)
	g.loopBody(s.Body, loop{brk: end, cont: cont})
	g.place(cont)
	one := &ast.IntLit{P: s.P, Raw: "1", Value: 1}
	g.info.Types[one] = g.info.Types[s.Var]
	g.info.Consts[one] = constOne
	inc := &ast.BinaryExpr{P: s.P, Op: token.PLUS, X: s.Var, Y: one}
	g.info.Types[inc] = g.info.Types[s.Var]
	g.storeTo(s.Var, inc)
	g.jmp(top)
	g.place(end)
}

func (g *gen) returnStmt(s *ast.ReturnStmt) {
	if g.fn.Handler != "" {
		g.jmp(g.retLabel)
		return
	}
	if s.Value != nil {
		g.expr(s.Value)
	}
	g.canon()
	g.releaseFrame()
	g.emit("RTL", asm.None)
}

// compoundOnce は、関数呼び出しを含む左辺の複合代入 `LHS op= RHS`。左辺の場所を 1 回だけ求めて
// (そのアドレスを一時領域に置き)、`*p = *p op RHS` として書く。
func (g *gen) compoundOnce(s *ast.AssignStmt, op token.Kind) {
	l, ok := g.resolve(s.LHS)
	if !ok {
		g.unsupported(s.P, "この代入先")
		return
	}
	far := l.kind == lPtr && l.far || l.kind == lStatic && l.place.Kind == PlaceLong
	ptrT := &types.Pointer{Elem: l.typ, Far: far}
	addr := &ast.UnaryExpr{P: s.P, Op: token.AMP, X: s.LHS}
	g.info.Types[addr] = ptrT
	g.expr(addr) // A(far ならバンクは zpFarBank)にアドレス

	// アドレスを保持する名前のない変数を作る(rec 関数ではスタック、それ以外は一時スロット)
	obj := &check.Object{Kind: check.ObjLocal, Name: "$addr", Type: ptrT, Bank: -1}
	var place *Place
	size := 2
	if far {
		size = 4
	}
	if g.inRec() {
		g.canon()
		if far {
			g.op("TAX")
			g.emit("LDA", asm.Dir(zpFarBank))
			g.op("PHA")
			g.op("TXA")
		}
		g.op("PHA")
		g.pushed += size
		place = &Place{Kind: PlaceStack, Addr: -g.pushed}
	} else {
		slots := size / 2
		base := 0
		for i := 0; i < slots; i++ {
			a := g.tempAlloc(s.P)
			if i == 0 {
				base = a
			}
		}
		place = &Place{Kind: PlaceAbs, Addr: base}
		g.setM(true)
		g.emit("STA", asm.AbsAt(base))
		if far {
			g.setM(false)
			g.emit("LDA", asm.Dir(zpFarBank))
			g.emit("STA", asm.AbsAt(base+2))
		}
	}
	g.lay.Places[obj] = place
	id := &ast.Ident{P: s.P, Name: "$addr"}
	g.info.Uses[id] = obj
	g.info.Types[id] = ptrT
	star := func() ast.Expr {
		e := &ast.UnaryExpr{P: s.P, Op: token.STAR, X: id}
		g.info.Types[e] = l.typ
		return e
	}
	bin := &ast.BinaryExpr{P: s.P, Op: op, X: star(), Y: s.RHS}
	g.info.Types[bin] = l.typ
	g.storeTo(star(), bin)

	if g.inRec() {
		g.dropBytes(size)
		g.pushed -= size
	} else {
		for i := 0; i < size/2; i++ {
			g.tempFree()
		}
	}
}

// rmwDirect は、`場所 op= 値`(op は + - & | ^、値は定数か静的な変数)で、場所が添字やポインタを
// 含むとき、場所の計算を 1 回だけにして、読む → 演算 → 書くを同じ場所に行う。
// (一般の経路は `場所 = 場所 op 値` として、場所を読むときと書くときの 2 回計算する)
func (g *gen) rmwDirect(s *ast.AssignStmt) bool {
	op := compoundOps[s.Op]
	mn, ok := arithOps[op]
	if !ok {
		return false
	}
	l, ok := g.resolve(s.LHS)
	if !ok || l.simple() {
		return false
	}
	sc, ok := scalarOf(l.typ)
	if !ok || sc.size == 3 {
		return false
	}
	wide := sc.wide()
	rhs, ok := g.direct(s.RHS, wide)
	if !ok {
		return false
	}
	acc := g.prepare(l)
	g.setM(wide)
	g.emit("LDA", g.operand(acc, 0))
	switch op {
	case token.PLUS:
		g.op("CLC")
	case token.MINUS:
		g.op("SEC")
	}
	g.emit(mn, rhs)
	g.emit("STA", g.operand(acc, 0))
	return true
}
