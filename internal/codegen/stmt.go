package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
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
		g.unsupported(s.P, "asm ブロック(次の段階で対応します)")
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
		g.unsupported(dst.Pos(), "配列の要素・ポインタの先への 3 バイトの値(far ポインタ・u24)の書き込み。いったん変数に入れて、変数から代入してください")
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
	// x op= y は x = x op y と同じ。左辺を 2 回評価するので、関数呼び出しを含む左辺は受け付けない。
	if containsCall(s.LHS) {
		g.unsupported(s.P, "関数呼び出しを含む左辺の複合代入(%s)。添字を先に変数へ入れてください", s.Op)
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
