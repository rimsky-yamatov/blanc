// Package parser は Blanc のトークン列を構文木に変換する。
//
// 構文の概略(仕様書 v0.1 に対応):
//
//	File      = { Decl NEWLINE }
//	Decl      = { Attr } ( Use | Const | Reg | Global | Struct | Func | Handler )
//	Attr      = "@" IDENT "(" [ ExprList ] ")"
//	Use       = "use" IDENT { "," IDENT }
//	Const     = "const" Type IDENT "=" Expr
//	Reg       = "reg" Type IDENT "@" Expr
//	Global    = ( "zp" | "wram" [ "far" ] | "rom" ) Type IDENT [ "=" Expr ]
//	Struct    = "struct" IDENT "{" { Type IDENT NEWLINE } "}"
//	Func      = [ "rec" ] "fn" IDENT "(" [ Param { "," Param } ] ")" [ "->" Type ] Block
//	Handler   = "on" ( "vblank" | "irq" ) Block
//	Type      = "far" "*" Type | "*" Type | ( TYPENAME | IDENT ) { "[" [ Expr ] "]" }
package parser

import (
	"fmt"
	"strconv"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/lexer"
	"github.com/rimsky-yamatov/blanc/internal/token"
)

// Error は構文エラー。
type Error struct {
	Pos token.Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// maxErrors を超えたら解析を打ち切る。
const maxErrors = 20

// MaxIntLiteral は整数リテラルの上限(24 ビット)。
const MaxIntLiteral = 0xFFFFFF

type parser struct {
	toks []token.Token
	i    int
	errs []error
}

// bailout は宣言 1 つ分の解析を中断するために panic で投げる値。
type bailout struct{}

// ParseFile は 1 ファイルを字句解析・構文解析する。
// エラーがあっても、解析できた部分の構文木を返す。
func ParseFile(path string, src []byte) (*ast.File, []error) {
	toks, lexErrs := lexer.Tokenize(path, src)
	p := &parser{toks: toks}
	for _, e := range lexErrs {
		p.errs = append(p.errs, e)
	}
	f := &ast.File{Path: path}
	if len(lexErrs) > 0 {
		// 字句エラーがあるとトークン列が信用できないので、構文解析は行わない。
		return f, p.errs
	}
	for {
		p.skipNewlines()
		if p.cur().Kind == token.EOF || len(p.errs) >= maxErrors {
			break
		}
		if d := p.declWithRecovery(); d != nil {
			f.Decls = append(f.Decls, d)
		}
	}
	return f, p.errs
}

// ===== トークン操作 =====

func (p *parser) cur() token.Token { return p.at(0) }

func (p *parser) at(n int) token.Token {
	if p.i+n < len(p.toks) {
		return p.toks[p.i+n]
	}
	return p.toks[len(p.toks)-1] // EOF
}

func (p *parser) next() token.Token {
	t := p.cur()
	if p.i < len(p.toks)-1 {
		p.i++
	}
	return t
}

func (p *parser) got(k token.Kind) bool {
	if p.cur().Kind == k {
		p.next()
		return true
	}
	return false
}

func (p *parser) skipNewlines() {
	for p.cur().Kind == token.NEWLINE {
		p.next()
	}
}

func (p *parser) errorf(pos token.Pos, format string, args ...any) {
	p.errs = append(p.errs, &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
	panic(bailout{})
}

func describe(t token.Token) string {
	switch t.Kind {
	case token.EOF:
		return "ファイルの終わり"
	case token.NEWLINE:
		return "改行"
	case token.IDENT, token.TYPENAME, token.INT, token.FIXED:
		return fmt.Sprintf("%q", t.Lit)
	case token.STRING:
		return "文字列"
	case token.CHAR:
		return "文字"
	case token.ASM:
		return "asm"
	}
	return fmt.Sprintf("%q", t.Kind.String())
}

func (p *parser) expect(k token.Kind, what string) token.Token {
	t := p.cur()
	if t.Kind != k {
		p.errorf(t.Pos, "%s が必要ですが、%s があります", what, describe(t))
	}
	return p.next()
}

func (p *parser) ident(what string) *ast.Ident {
	t := p.cur()
	if t.Kind != token.IDENT {
		if t.Kind.IsKeyword() || t.Kind == token.TYPENAME {
			p.errorf(t.Pos, "%s が必要ですが、予約語 %q があります", what, t.Lit)
		}
		p.errorf(t.Pos, "%s が必要ですが、%s があります", what, describe(t))
	}
	p.next()
	return &ast.Ident{P: t.Pos, Name: t.Lit}
}

// endStmt は文の終わり(改行・} の直前・ファイル末尾)を確認する。
func (p *parser) endStmt() {
	switch p.cur().Kind {
	case token.NEWLINE:
		p.next()
	case token.RBRACE, token.EOF:
	default:
		p.errorf(p.cur().Pos, "文の終わりに余分な %s があります", describe(p.cur()))
	}
}

// ===== 宣言 =====

func (p *parser) declWithRecovery() (d ast.Decl) {
	start := p.i
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(bailout); !ok {
				panic(r)
			}
			p.syncAfterError(start)
			d = nil
		}
	}()
	return p.decl()
}

// syncAfterError は、エラーが起きた宣言の残りを読み飛ばして次の宣言の先頭へ進む。
func (p *parser) syncAfterError(start int) {
	depth := 0
	for j := start; j < p.i; j++ {
		switch p.toks[j].Kind {
		case token.LBRACE:
			depth++
		case token.RBRACE:
			depth--
		}
	}
	for p.cur().Kind != token.EOF {
		switch p.next().Kind {
		case token.LBRACE:
			depth++
		case token.RBRACE:
			depth--
			if depth <= 0 && p.cur().Kind == token.NEWLINE {
				return
			}
		case token.NEWLINE:
			if depth <= 0 {
				return
			}
		}
	}
}

func (p *parser) decl() ast.Decl {
	var attrs []*ast.Attr
	for p.cur().Kind == token.AT {
		attrs = append(attrs, p.attr())
		p.skipNewlines()
	}
	t := p.cur()
	var d ast.Decl
	switch t.Kind {
	case token.USE:
		d = p.useDecl()
	case token.CONST:
		d = p.constDecl()
	case token.REG:
		d = p.regDecl()
	case token.ZP, token.WRAM, token.ROM:
		if len(attrs) > 0 && t.Kind != token.ROM {
			p.errorf(attrs[0].P, "属性 @%s は関数と rom データにしか付けられません", attrs[0].Name)
		}
		g := p.globalVar()
		g.Attrs = attrs
		return g
	case token.STRUCT:
		d = p.structDecl()
	case token.FN, token.REC:
		f := p.funcDecl()
		f.Attrs = attrs
		return f
	case token.ON:
		d = p.handlerDecl()
	case token.TYPENAME:
		p.errorf(t.Pos, "トップレベルの変数には配置指定(zp / wram / wram far / rom)が必要です")
	default:
		p.errorf(t.Pos, "トップレベルに %s は書けません(宣言が必要です)", describe(t))
	}
	if len(attrs) > 0 {
		p.errorf(attrs[0].P, "属性 @%s は関数と rom データにしか付けられません", attrs[0].Name)
	}
	return d
}

func (p *parser) attr() *ast.Attr {
	at := p.expect(token.AT, "@")
	name := p.ident("属性名")
	a := &ast.Attr{P: at.Pos, Name: name.Name}
	p.expect(token.LPAREN, "(")
	if p.cur().Kind != token.RPAREN {
		a.Args = p.exprList(token.RPAREN)
	}
	p.expect(token.RPAREN, ")")
	return a
}

func (p *parser) useDecl() ast.Decl {
	t := p.next()
	d := &ast.UseDecl{P: t.Pos}
	d.Names = append(d.Names, p.ident("モジュール名"))
	for p.got(token.COMMA) {
		d.Names = append(d.Names, p.ident("モジュール名"))
	}
	p.endStmt()
	return d
}

func (p *parser) constDecl() ast.Decl {
	t := p.next()
	d := &ast.ConstDecl{P: t.Pos, Type: p.typ(), Name: p.ident("定数名")}
	p.expect(token.ASSIGN, "=")
	d.Value = p.expr()
	p.endStmt()
	return d
}

func (p *parser) regDecl() ast.Decl {
	t := p.next()
	d := &ast.RegDecl{P: t.Pos, Type: p.typ(), Name: p.ident("レジスタ名")}
	p.expect(token.AT, "@")
	d.Addr = p.expr()
	p.endStmt()
	return d
}

func (p *parser) globalVar() *ast.GlobalVar {
	t := p.next()
	g := &ast.GlobalVar{P: t.Pos}
	switch t.Kind {
	case token.ZP:
		g.Place = ast.PlaceZP
	case token.WRAM:
		g.Place = ast.PlaceWRAM
		if p.got(token.FAR) {
			g.Place = ast.PlaceWRAMFar
		}
	case token.ROM:
		g.Place = ast.PlaceROM
	}
	g.Type = p.typ()
	g.Name = p.ident("変数名")
	if p.got(token.ASSIGN) {
		g.Value = p.expr()
	} else if g.Place == ast.PlaceROM {
		p.errorf(g.Name.P, "rom 変数 %s には初期値が必要です", g.Name.Name)
	}
	p.endStmt()
	return g
}

func (p *parser) structDecl() ast.Decl {
	t := p.next()
	d := &ast.StructDecl{P: t.Pos, Name: p.ident("構造体名")}
	p.expect(token.LBRACE, "{")
	for {
		p.skipNewlines()
		if p.got(token.RBRACE) {
			break
		}
		f := &ast.Field{P: p.cur().Pos, Type: p.typ(), Name: p.ident("フィールド名")}
		d.Fields = append(d.Fields, f)
		p.endStmt()
	}
	p.endStmt()
	return d
}

func (p *parser) funcDecl() *ast.FuncDecl {
	f := &ast.FuncDecl{P: p.cur().Pos}
	if p.got(token.REC) {
		f.Rec = true
	}
	p.expect(token.FN, "fn")
	f.Name = p.ident("関数名")
	p.expect(token.LPAREN, "(")
	if p.cur().Kind != token.RPAREN {
		for {
			pr := &ast.Field{P: p.cur().Pos, Type: p.typ(), Name: p.ident("引数名")}
			f.Params = append(f.Params, pr)
			if !p.got(token.COMMA) {
				break
			}
		}
	}
	p.expect(token.RPAREN, ")")
	if p.got(token.ARROW) {
		f.Result = p.typ()
	}
	f.Body = p.block()
	p.endStmt()
	return f
}

// Events は on で指定できる割り込みの名前。
var Events = map[string]bool{"vblank": true, "irq": true}

func (p *parser) handlerDecl() ast.Decl {
	t := p.next()
	ev := p.ident("割り込み名(vblank または irq)")
	if !Events[ev.Name] {
		p.errorf(ev.P, "不明な割り込み %q です(vblank または irq を指定してください)", ev.Name)
	}
	d := &ast.HandlerDecl{P: t.Pos, Event: ev, Body: p.block()}
	p.endStmt()
	return d
}

// ===== 型 =====

func (p *parser) typ() ast.TypeExpr {
	t := p.cur()
	switch t.Kind {
	case token.FAR:
		p.next()
		if p.cur().Kind != token.STAR {
			p.errorf(p.cur().Pos, "far の後には * が必要です(far *T)")
		}
		p.next()
		return &ast.PointerType{P: t.Pos, Far: true, Elem: p.typ()}
	case token.STAR:
		p.next()
		return &ast.PointerType{P: t.Pos, Elem: p.typ()}
	case token.TYPENAME, token.IDENT:
		p.next()
		var ty ast.TypeExpr = &ast.NamedType{P: t.Pos, Name: t.Lit, Builtin: t.Kind == token.TYPENAME}
		for p.cur().Kind == token.LBRACK {
			lb := p.next()
			arr := &ast.ArrayType{P: lb.Pos, Elem: ty}
			if p.cur().Kind != token.RBRACK {
				arr.Len = p.expr()
			}
			p.expect(token.RBRACK, "]")
			ty = arr
		}
		return ty
	}
	p.errorf(t.Pos, "型が必要ですが、%s があります", describe(t))
	return nil
}

// ===== 文 =====

func (p *parser) block() *ast.Block {
	lb := p.expect(token.LBRACE, "{")
	b := &ast.Block{P: lb.Pos}
	for {
		p.skipNewlines()
		if p.cur().Kind == token.RBRACE {
			p.next()
			return b
		}
		if p.cur().Kind == token.EOF {
			p.errorf(lb.Pos, "ブロックが } で閉じられていません")
		}
		b.Stmts = append(b.Stmts, p.stmt())
	}
}

func (p *parser) stmt() ast.Stmt {
	t := p.cur()
	switch t.Kind {
	case token.IF:
		s := p.ifStmt()
		p.endStmt()
		return s
	case token.WHILE:
		p.next()
		s := &ast.WhileStmt{P: t.Pos, Cond: p.expr(), Body: p.block()}
		p.endStmt()
		return s
	case token.LOOP:
		p.next()
		s := &ast.LoopStmt{P: t.Pos, Body: p.block()}
		p.endStmt()
		return s
	case token.FOR:
		p.next()
		s := &ast.ForStmt{P: t.Pos, Var: p.ident("ループ変数名")}
		p.expect(token.IN, "in")
		s.From = p.expr()
		p.expect(token.DOTDOT, "..")
		s.To = p.expr()
		s.Body = p.block()
		p.endStmt()
		return s
	case token.BREAK:
		p.next()
		p.endStmt()
		return &ast.BreakStmt{P: t.Pos}
	case token.CONTINUE:
		p.next()
		p.endStmt()
		return &ast.ContinueStmt{P: t.Pos}
	case token.RETURN:
		p.next()
		s := &ast.ReturnStmt{P: t.Pos}
		switch p.cur().Kind {
		case token.NEWLINE, token.RBRACE, token.EOF:
		default:
			s.Value = p.expr()
		}
		p.endStmt()
		return s
	case token.ASM:
		p.next()
		p.endStmt()
		return &ast.AsmStmt{P: t.Pos, Text: t.Lit}
	case token.LBRACE:
		b := p.block()
		p.endStmt()
		return b
	case token.ZP, token.WRAM, token.ROM:
		p.errorf(t.Pos, "関数内の変数には配置指定(%s)を付けられません", t.Lit)
	case token.FN, token.REC, token.STRUCT, token.CONST, token.REG, token.USE, token.ON:
		p.errorf(t.Pos, "%s は関数の中には書けません", t.Lit)
	}
	if p.isLocalVar() {
		s := &ast.LocalVar{P: t.Pos, Type: p.typ(), Name: p.ident("変数名")}
		if p.got(token.ASSIGN) {
			s.Value = p.expr()
		}
		p.endStmt()
		return s
	}
	x := p.expr()
	if isAssignOp(p.cur().Kind) {
		op := p.next()
		s := &ast.AssignStmt{P: op.Pos, Op: op.Kind, LHS: x, RHS: p.expr()}
		p.endStmt()
		return s
	}
	p.endStmt()
	return &ast.ExprStmt{X: x}
}

func (p *parser) ifStmt() *ast.IfStmt {
	t := p.expect(token.IF, "if")
	s := &ast.IfStmt{P: t.Pos, Cond: p.expr(), Then: p.block()}
	// } の次の行に else を書くことも許す。
	if p.cur().Kind == token.NEWLINE && p.at(1).Kind == token.ELSE {
		p.next()
	}
	if p.got(token.ELSE) {
		if p.cur().Kind == token.IF {
			s.Else = p.ifStmt()
		} else {
			s.Else = p.block()
		}
	}
	return s
}

// isLocalVar は、現在位置から始まる文が変数宣言かどうかを先読みで判定する。
//
//	u8 i            型名で始まり ( が続かない → 宣言(u16(x) はキャスト式)
//	Sprite s        識別子が 2 つ並ぶ → 宣言
//	u8[16] buf      型[...] の後に識別子 → 宣言(arr[i] = 1 は式)
//	*u8 p / far *u8 p
func (p *parser) isLocalVar() bool {
	j := 0
	if p.at(j).Kind == token.FAR {
		return true
	}
	ptr := false
	for p.at(j).Kind == token.STAR {
		ptr = true
		j++
	}
	switch p.at(j).Kind {
	case token.TYPENAME:
		if !ptr && p.at(j+1).Kind == token.LPAREN {
			return false
		}
		return true
	case token.IDENT:
		j++
	default:
		return false
	}
	for p.at(j).Kind == token.LBRACK {
		depth := 0
		for {
			k := p.at(j).Kind
			if k == token.EOF {
				return false
			}
			j++
			if k == token.LBRACK {
				depth++
			} else if k == token.RBRACK {
				depth--
				if depth == 0 {
					break
				}
			}
		}
	}
	return p.at(j).Kind == token.IDENT
}

func isAssignOp(k token.Kind) bool {
	switch k {
	case token.ASSIGN, token.PLUS_ASSIGN, token.MINUS_ASSIGN, token.STAR_ASSIGN,
		token.SLASH_ASSIGN, token.PERCENT_ASSIGN, token.AMP_ASSIGN, token.PIPE_ASSIGN,
		token.CARET_ASSIGN, token.SHL_ASSIGN, token.SHR_ASSIGN:
		return true
	}
	return false
}

// ===== 式 =====

// precedence は二項演算子の優先順位(大きいほど強く結合する)。仕様書 9 章の表に対応。
func precedence(k token.Kind) int {
	switch k {
	case token.STAR, token.SLASH, token.PERCENT:
		return 10
	case token.PLUS, token.MINUS:
		return 9
	case token.SHL, token.SHR:
		return 8
	case token.LT, token.GT, token.LTE, token.GTE:
		return 7
	case token.EQ, token.NEQ:
		return 6
	case token.AMP:
		return 5
	case token.CARET:
		return 4
	case token.PIPE:
		return 3
	case token.LAND:
		return 2
	case token.LOR:
		return 1
	}
	return 0
}

func (p *parser) expr() ast.Expr { return p.binary(1) }

// binary は優先順位 minPrec 以上の二項演算を左結合で読む。
func (p *parser) binary(minPrec int) ast.Expr {
	x := p.unary()
	for {
		op := p.cur()
		prec := precedence(op.Kind)
		if prec < minPrec || prec == 0 {
			return x
		}
		p.next()
		y := p.binary(prec + 1)
		x = &ast.BinaryExpr{P: op.Pos, Op: op.Kind, X: x, Y: y}
	}
}

func (p *parser) unary() ast.Expr {
	t := p.cur()
	switch t.Kind {
	case token.MINUS, token.BANG, token.TILDE, token.STAR, token.AMP:
		p.next()
		return &ast.UnaryExpr{P: t.Pos, Op: t.Kind, X: p.unary()}
	}
	return p.postfix(p.primary())
}

func (p *parser) postfix(x ast.Expr) ast.Expr {
	for {
		t := p.cur()
		switch t.Kind {
		case token.LPAREN:
			p.next()
			call := &ast.CallExpr{P: t.Pos, Fun: x}
			if p.cur().Kind != token.RPAREN {
				call.Args = p.exprList(token.RPAREN)
			}
			p.expect(token.RPAREN, ")")
			x = call
		case token.LBRACK:
			p.next()
			idx := &ast.IndexExpr{P: t.Pos, X: x, Index: p.expr()}
			p.expect(token.RBRACK, "]")
			x = idx
		case token.DOT:
			p.next()
			name := p.ident("フィールド名")
			x = &ast.FieldExpr{P: t.Pos, X: x, Name: name.Name}
		default:
			return x
		}
	}
}

// exprList はカンマ区切りの式を読む。末尾のカンマを許す。
func (p *parser) exprList(end token.Kind) []ast.Expr {
	var list []ast.Expr
	for {
		list = append(list, p.expr())
		if !p.got(token.COMMA) || p.cur().Kind == end {
			return list
		}
	}
}

func (p *parser) primary() ast.Expr {
	t := p.cur()
	switch t.Kind {
	case token.IDENT:
		p.next()
		return &ast.Ident{P: t.Pos, Name: t.Lit}
	case token.INT:
		p.next()
		return &ast.IntLit{P: t.Pos, Raw: t.Lit, Value: p.intValue(t)}
	case token.FIXED:
		p.next()
		return &ast.FixedLit{P: t.Pos, Raw: t.Lit}
	case token.CHAR:
		p.next()
		return &ast.CharLit{P: t.Pos, Value: t.Lit[0]}
	case token.STRING:
		p.next()
		return &ast.StringLit{P: t.Pos, Value: t.Lit}
	case token.TRUE, token.FALSE:
		p.next()
		return &ast.BoolLit{P: t.Pos, Value: t.Kind == token.TRUE}
	case token.EMBED:
		p.next()
		path := p.expect(token.STRING, "埋め込むファイルのパス(文字列)")
		return &ast.EmbedExpr{P: t.Pos, Path: path.Lit}
	case token.LBRACK:
		p.next()
		lit := &ast.ArrayLit{P: t.Pos}
		if p.cur().Kind != token.RBRACK {
			lit.Elems = p.exprList(token.RBRACK)
		}
		p.expect(token.RBRACK, "]")
		return lit
	case token.LPAREN:
		p.next()
		x := p.expr()
		p.expect(token.RPAREN, ")")
		return x
	case token.TYPENAME:
		// u16(x) のような組み込み型へのキャスト
		p.next()
		ty := &ast.NamedType{P: t.Pos, Name: t.Lit, Builtin: true}
		return p.castBody(t.Pos, ty)
	case token.FAR:
		// far *T(p) のような far ポインタへのキャスト
		ty := p.typ()
		return p.castBody(t.Pos, ty)
	}
	p.errorf(t.Pos, "式が必要ですが、%s があります", describe(t))
	return nil
}

func (p *parser) castBody(pos token.Pos, ty ast.TypeExpr) ast.Expr {
	if p.cur().Kind != token.LPAREN {
		p.errorf(p.cur().Pos, "型 %s を式の中で使うときは %s(値) の形でキャストしてください", ast.TypeString(ty), ast.TypeString(ty))
	}
	p.next()
	x := p.expr()
	p.expect(token.RPAREN, ")")
	return &ast.CastExpr{P: pos, Type: ty, X: x}
}

func (p *parser) intValue(t token.Token) uint64 {
	s, base := t.Lit, 10
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s, base = s[2:], 16
	} else if len(s) > 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		s, base = s[2:], 2
	}
	v, err := strconv.ParseUint(s, base, 64)
	if err != nil || v > MaxIntLiteral {
		p.errorf(t.Pos, "整数 %s は大きすぎます(最大 0xFFFFFF)", t.Lit)
	}
	return v
}
