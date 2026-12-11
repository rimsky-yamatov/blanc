package check

import (
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// ===== 3. 関数本体 =====

func (c *checker) body(f *FuncInfo) {
	c.mod = c.info.Modules[f.Module]
	c.fn = f
	c.scopes = nil
	c.loopDepth = 0
	defer func() { c.mod, c.fn, c.scopes = nil, nil, nil }()

	// 引数とローカル変数の一番外側は同じスコープ(引数と同名の変数は宣言できない)
	c.pushScope()
	var body *ast.Block
	if f.Decl != nil {
		if f.Sig == nil {
			return // シグネチャの解決に失敗している
		}
		for _, p := range f.Params {
			c.declareLocal(p)
		}
		body = f.Decl.Body
	} else {
		body = f.HDecl.Body
	}
	c.stmtList(body.Stmts)
	c.popScope()

	if f.Sig.Result != nil && !terminates(body) {
		end := f.Pos
		c.errorf(end, "%s は戻り値 %s を返さずに終わる可能性があります(最後に return が必要です)", f.DisplayName(), f.Sig.Result)
	}
}

func (c *checker) stmtList(list []ast.Stmt) {
	for _, s := range list {
		c.stmt(s)
	}
}

func (c *checker) block(b *ast.Block) {
	c.pushScope()
	c.stmtList(b.Stmts)
	c.popScope()
}

func (c *checker) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case *ast.Block:
		c.block(s)
	case *ast.LocalVar:
		c.localVar(s)
	case *ast.AssignStmt:
		c.assignStmt(s)
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		if !ok {
			c.expr(s.X)
			c.errorf(s.X.Pos(), "式の値が使われていません(文として書けるのは関数呼び出しと代入だけです)")
			return
		}
		c.expr(call)
	case *ast.IfStmt:
		c.cond(s.Cond, "if")
		c.block(s.Then)
		if s.Else != nil {
			c.stmt(s.Else)
		}
	case *ast.WhileStmt:
		c.cond(s.Cond, "while")
		c.loopBody(s.Body)
	case *ast.LoopStmt:
		c.loopBody(s.Body)
	case *ast.ForStmt:
		c.forStmt(s)
	case *ast.BreakStmt:
		if c.loopDepth == 0 {
			c.errorf(s.P, "break はループの中でしか使えません")
		}
	case *ast.ContinueStmt:
		if c.loopDepth == 0 {
			c.errorf(s.P, "continue はループの中でしか使えません")
		}
	case *ast.ReturnStmt:
		c.returnStmt(s)
	case *ast.AsmStmt:
		c.fn.HasAsm = true
	default:
		c.errorf(s.Pos(), "この文はまだ扱えません(%T)", s)
	}
}

func (c *checker) loopBody(b *ast.Block) {
	c.loopDepth++
	c.block(b)
	c.loopDepth--
}

func (c *checker) cond(e ast.Expr, what string) {
	x := c.expr(e)
	if x.mode == invalid || !c.isValue(&x) {
		return
	}
	if x.typ != types.TBool {
		c.errorf(e.Pos(), "%s の条件は bool にしてください(%s 型です)", what, x.typ)
	}
}

func (c *checker) localVar(s *ast.LocalVar) {
	t := c.resolveType(s.Type, false)
	obj := &Object{Kind: ObjLocal, Name: s.Name.Name, Module: c.mod.Name, Pos: s.Name.P, Type: t, Bank: -1, resolved: true}
	if s.Value != nil {
		if _, isScalarType := t.(*types.Basic); t != nil && !isScalarType && !types.IsPointer(t) {
			c.errorf(s.Value.Pos(), "%s 型の変数には初期値を書けません(宣言の後で代入してください)", t)
		} else {
			x := c.expr(s.Value)
			if x.mode != invalid && t != nil {
				c.assign(&x, t, "変数 "+s.Name.Name+" の初期値")
			}
		}
	}
	if t == nil {
		obj.Type = types.TU8 // エラーは報告済み。後続の検査を続けるための仮の型
	}
	c.declareLocal(obj)
	c.fn.Locals = append(c.fn.Locals, obj)
	c.info.Uses[s.Name] = obj
}

func (c *checker) assignStmt(s *ast.AssignStmt) {
	lhs := c.expr(s.LHS)
	rhs := c.expr(s.RHS)
	if lhs.mode == invalid || rhs.mode == invalid {
		return
	}
	if lhs.mode != variable {
		c.errorf(s.LHS.Pos(), "代入できない式です")
		return
	}
	if lhs.readonly {
		c.errorf(s.LHS.Pos(), "rom のデータは書き換えられません")
		return
	}
	switch lhs.typ.(type) {
	case *types.Array:
		c.errorf(s.P, "配列は丸ごと代入できません(要素ごとに代入してください)")
		return
	case *types.Struct:
		c.errorf(s.P, "構造体は丸ごと代入できません(フィールドごとに代入してください)")
		return
	}
	if s.Op == token.ASSIGN {
		c.assign(&rhs, lhs.typ, "代入")
		return
	}
	// 複合代入 x op= y は x = x op y と同じ規則で検査する
	op := compoundOp[s.Op]
	bin := &ast.BinaryExpr{P: s.P, Op: op, X: s.LHS, Y: s.RHS}
	res := c.binary(bin)
	if res.mode == invalid {
		return
	}
	if !types.Identical(res.typ, lhs.typ) {
		c.errorf(s.P, "%s の結果は %s 型で、%s 型の左辺に代入できません", s.Op, res.typ, lhs.typ)
	}
}

var compoundOp = map[token.Kind]token.Kind{
	token.PLUS_ASSIGN: token.PLUS, token.MINUS_ASSIGN: token.MINUS,
	token.STAR_ASSIGN: token.STAR, token.SLASH_ASSIGN: token.SLASH,
	token.PERCENT_ASSIGN: token.PERCENT, token.AMP_ASSIGN: token.AMP,
	token.PIPE_ASSIGN: token.PIPE, token.CARET_ASSIGN: token.CARET,
	token.SHL_ASSIGN: token.SHL, token.SHR_ASSIGN: token.SHR,
}

func (c *checker) forStmt(s *ast.ForStmt) {
	v := c.expr(s.Var)
	from := c.expr(s.From)
	to := c.expr(s.To)
	ok := v.mode != invalid && from.mode != invalid && to.mode != invalid
	if ok {
		if v.mode != variable || v.readonly || (v.obj != nil && v.obj.Kind == ObjReg) {
			c.errorf(s.Var.P, "ループ変数 %s は変数にしてください", s.Var.Name)
		} else if !types.IsInteger(v.typ) {
			c.errorf(s.Var.P, "ループ変数 %s は整数型にしてください(%s)", s.Var.Name, v.typ)
		} else {
			c.assign(&from, v.typ, "for の開始値")
			c.assign(&to, v.typ, "for の終了値")
		}
	}
	c.loopBody(s.Body)
}

func (c *checker) returnStmt(s *ast.ReturnStmt) {
	if c.fn.Handler != "" {
		if s.Value != nil {
			c.errorf(s.P, "割り込みハンドラは値を返せません")
		}
		return
	}
	want := c.fn.Sig.Result
	if s.Value == nil {
		if want != nil {
			c.errorf(s.P, "%s は %s 型の値を返す必要があります", c.fn.DisplayName(), want)
		}
		return
	}
	x := c.expr(s.Value)
	if x.mode == invalid {
		return
	}
	if want == nil {
		c.errorf(s.Value.Pos(), "%s は値を返さない関数です", c.fn.DisplayName())
		return
	}
	c.assign(&x, want, "戻り値")
}

// ===== 到達の解析 =====

// terminates は文の後に処理が続かない(必ず return するか、抜けないループで終わる)かどうか。
func terminates(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.Block:
		return len(s.Stmts) > 0 && terminates(s.Stmts[len(s.Stmts)-1])
	case *ast.IfStmt:
		return s.Else != nil && terminates(s.Then) && terminates(s.Else)
	case *ast.LoopStmt:
		return !hasBreak(s.Body)
	}
	return false
}

// hasBreak はこのループから抜ける break があるかどうか(内側のループの break は数えない)。
func hasBreak(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.BreakStmt:
		return true
	case *ast.Block:
		for _, x := range s.Stmts {
			if hasBreak(x) {
				return true
			}
		}
	case *ast.IfStmt:
		if hasBreak(s.Then) {
			return true
		}
		if s.Else != nil {
			return hasBreak(s.Else)
		}
	}
	return false
}
