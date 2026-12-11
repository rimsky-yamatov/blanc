// Package ast は Blanc の抽象構文木を定義する。
package ast

import "github.com/rimsky-yamatov/blanc/internal/token"

// Node はすべての構文木ノードが満たすインターフェース。
type Node interface {
	Pos() token.Pos
}

// ===== 型 =====

// TypeExpr はソース上に書かれた型。
type TypeExpr interface {
	Node
	typeNode()
}

// NamedType は u8 のような組み込み型、または Sprite のような構造体名。
type NamedType struct {
	P       token.Pos
	Name    string
	Builtin bool // u8 などの組み込み型なら true
}

// PointerType は *T(near)または far *T。
type PointerType struct {
	P    token.Pos
	Far  bool
	Elem TypeExpr
}

// ArrayType は T[N]。Len が nil のときは要素数省略(rom の初期値付き宣言のみ)。
type ArrayType struct {
	P    token.Pos
	Elem TypeExpr
	Len  Expr
}

func (t *NamedType) Pos() token.Pos   { return t.P }
func (t *PointerType) Pos() token.Pos { return t.P }
func (t *ArrayType) Pos() token.Pos   { return t.P }

func (*NamedType) typeNode()   {}
func (*PointerType) typeNode() {}
func (*ArrayType) typeNode()   {}

// ===== 式 =====

// Expr は式。
type Expr interface {
	Node
	exprNode()
}

type (
	// Ident は名前の参照。
	Ident struct {
		P    token.Pos
		Name string
	}
	// IntLit は整数リテラル。型を持たない定数で、文脈の型に合わせて解釈される。
	IntLit struct {
		P     token.Pos
		Raw   string
		Value uint64
	}
	// FixedLit は固定小数点リテラル(1.5 など)。
	FixedLit struct {
		P   token.Pos
		Raw string
	}
	// CharLit は文字リテラル。値は 1 バイト。
	CharLit struct {
		P     token.Pos
		Value byte
	}
	// StringLit は文字列リテラル。ROM に終端 0 付きで置かれる。
	StringLit struct {
		P     token.Pos
		Value string
	}
	// BoolLit は true / false。
	BoolLit struct {
		P     token.Pos
		Value bool
	}
	// EmbedExpr は embed "path"。assets/ のファイルを ROM に埋め込む。
	EmbedExpr struct {
		P    token.Pos
		Path string
	}
	// ArrayLit は [a, b, c]。rom データの初期値に使う。
	ArrayLit struct {
		P     token.Pos
		Elems []Expr
	}
	// UnaryExpr は -x !x ~x *p &x。
	UnaryExpr struct {
		P  token.Pos
		Op token.Kind
		X  Expr
	}
	// BinaryExpr は x op y。
	BinaryExpr struct {
		P  token.Pos
		Op token.Kind
		X  Expr
		Y  Expr
	}
	// CallExpr は f(a, b)。
	CallExpr struct {
		P    token.Pos
		Fun  Expr
		Args []Expr
	}
	// CastExpr は u16(x) や far *u8(p) のような明示キャスト。
	CastExpr struct {
		P    token.Pos
		Type TypeExpr
		X    Expr
	}
	// IndexExpr は x[i]。
	IndexExpr struct {
		P     token.Pos
		X     Expr
		Index Expr
	}
	// FieldExpr は x.name。モジュールのメンバ参照(ppu.mode)もこの形になる。
	FieldExpr struct {
		P    token.Pos
		X    Expr
		Name string
	}
)

func (e *Ident) Pos() token.Pos      { return e.P }
func (e *IntLit) Pos() token.Pos     { return e.P }
func (e *FixedLit) Pos() token.Pos   { return e.P }
func (e *CharLit) Pos() token.Pos    { return e.P }
func (e *StringLit) Pos() token.Pos  { return e.P }
func (e *BoolLit) Pos() token.Pos    { return e.P }
func (e *EmbedExpr) Pos() token.Pos  { return e.P }
func (e *ArrayLit) Pos() token.Pos   { return e.P }
func (e *UnaryExpr) Pos() token.Pos  { return e.P }
func (e *BinaryExpr) Pos() token.Pos { return e.P }
func (e *CallExpr) Pos() token.Pos   { return e.P }
func (e *CastExpr) Pos() token.Pos   { return e.P }
func (e *IndexExpr) Pos() token.Pos  { return e.P }
func (e *FieldExpr) Pos() token.Pos  { return e.P }

func (*Ident) exprNode()      {}
func (*IntLit) exprNode()     {}
func (*FixedLit) exprNode()   {}
func (*CharLit) exprNode()    {}
func (*StringLit) exprNode()  {}
func (*BoolLit) exprNode()    {}
func (*EmbedExpr) exprNode()  {}
func (*ArrayLit) exprNode()   {}
func (*UnaryExpr) exprNode()  {}
func (*BinaryExpr) exprNode() {}
func (*CallExpr) exprNode()   {}
func (*CastExpr) exprNode()   {}
func (*IndexExpr) exprNode()  {}
func (*FieldExpr) exprNode()  {}

// ===== 文 =====

// Stmt は文。
type Stmt interface {
	Node
	stmtNode()
}

type (
	// Block は { ... }。
	Block struct {
		P     token.Pos
		Stmts []Stmt
	}
	// LocalVar は関数内の変数宣言(u8 i = 0)。
	LocalVar struct {
		P     token.Pos
		Type  TypeExpr
		Name  *Ident
		Value Expr // 初期値がなければ nil
	}
	// AssignStmt は x = y や x += y。Op は ASSIGN または複合代入演算子。
	AssignStmt struct {
		P   token.Pos
		Op  token.Kind
		LHS Expr
		RHS Expr
	}
	// ExprStmt は関数呼び出しなど、式だけの文。
	ExprStmt struct {
		X Expr
	}
	// IfStmt は if / else if / else。Else は *IfStmt か *Block か nil。
	IfStmt struct {
		P    token.Pos
		Cond Expr
		Then *Block
		Else Stmt
	}
	// WhileStmt は while cond { ... }。
	WhileStmt struct {
		P    token.Pos
		Cond Expr
		Body *Block
	}
	// LoopStmt は無限ループ loop { ... }。
	LoopStmt struct {
		P    token.Pos
		Body *Block
	}
	// ForStmt は for i in from..to { ... }。to は含まない。
	ForStmt struct {
		P    token.Pos
		Var  *Ident
		From Expr
		To   Expr
		Body *Block
	}
	// BreakStmt は break。
	BreakStmt struct{ P token.Pos }
	// ContinueStmt は continue。
	ContinueStmt struct{ P token.Pos }
	// ReturnStmt は return [value]。
	ReturnStmt struct {
		P     token.Pos
		Value Expr
	}
	// AsmStmt は asm { ... }。Text は本文の生テキスト。
	AsmStmt struct {
		P    token.Pos
		Text string
	}
)

func (s *Block) Pos() token.Pos        { return s.P }
func (s *LocalVar) Pos() token.Pos     { return s.P }
func (s *AssignStmt) Pos() token.Pos   { return s.P }
func (s *ExprStmt) Pos() token.Pos     { return s.X.Pos() }
func (s *IfStmt) Pos() token.Pos       { return s.P }
func (s *WhileStmt) Pos() token.Pos    { return s.P }
func (s *LoopStmt) Pos() token.Pos     { return s.P }
func (s *ForStmt) Pos() token.Pos      { return s.P }
func (s *BreakStmt) Pos() token.Pos    { return s.P }
func (s *ContinueStmt) Pos() token.Pos { return s.P }
func (s *ReturnStmt) Pos() token.Pos   { return s.P }
func (s *AsmStmt) Pos() token.Pos      { return s.P }

func (*Block) stmtNode()        {}
func (*LocalVar) stmtNode()     {}
func (*AssignStmt) stmtNode()   {}
func (*ExprStmt) stmtNode()     {}
func (*IfStmt) stmtNode()       {}
func (*WhileStmt) stmtNode()    {}
func (*LoopStmt) stmtNode()     {}
func (*ForStmt) stmtNode()      {}
func (*BreakStmt) stmtNode()    {}
func (*ContinueStmt) stmtNode() {}
func (*ReturnStmt) stmtNode()   {}
func (*AsmStmt) stmtNode()      {}

// ===== 宣言 =====

// Decl はトップレベルの宣言。
type Decl interface {
	Node
	declNode()
}

// Placement は変数の配置先。
type Placement int

const (
	PlaceZP      Placement = iota // zp
	PlaceWRAM                     // wram
	PlaceWRAMFar                  // wram far
	PlaceROM                      // rom
)

func (p Placement) String() string {
	switch p {
	case PlaceZP:
		return "zp"
	case PlaceWRAM:
		return "wram"
	case PlaceWRAMFar:
		return "wram far"
	case PlaceROM:
		return "rom"
	}
	return "?"
}

// Attr は @bank(n) のような宣言の前に付ける属性。
type Attr struct {
	P    token.Pos
	Name string
	Args []Expr
}

type (
	// UseDecl は use ppu, dma。
	UseDecl struct {
		P     token.Pos
		Names []*Ident
	}
	// ConstDecl は const u8 SPEED = 2。
	ConstDecl struct {
		P     token.Pos
		Type  TypeExpr
		Name  *Ident
		Value Expr
	}
	// RegDecl は reg u8 INIDISP @ 0x2100。
	RegDecl struct {
		P    token.Pos
		Type TypeExpr
		Name *Ident
		Addr Expr
	}
	// GlobalVar は配置指定付きのトップレベル変数。
	GlobalVar struct {
		P     token.Pos
		Attrs []*Attr
		Place Placement
		Type  TypeExpr
		Name  *Ident
		Value Expr // 初期値がなければ nil
	}
	// StructDecl は struct 定義。
	StructDecl struct {
		P      token.Pos
		Name   *Ident
		Fields []*Field
	}
	// FuncDecl は fn / rec fn。
	FuncDecl struct {
		P      token.Pos
		Attrs  []*Attr
		Rec    bool
		Name   *Ident
		Params []*Field
		Result TypeExpr // 戻り値がなければ nil
		Body   *Block
	}
	// HandlerDecl は on vblank { ... } / on irq { ... }。
	HandlerDecl struct {
		P     token.Pos
		Event *Ident
		Body  *Block
	}
)

// Field は構造体のフィールドまたは関数の引数(型と名前の組)。
type Field struct {
	P    token.Pos
	Type TypeExpr
	Name *Ident
}

func (d *UseDecl) Pos() token.Pos     { return d.P }
func (d *ConstDecl) Pos() token.Pos   { return d.P }
func (d *RegDecl) Pos() token.Pos     { return d.P }
func (d *GlobalVar) Pos() token.Pos   { return d.P }
func (d *StructDecl) Pos() token.Pos  { return d.P }
func (d *FuncDecl) Pos() token.Pos    { return d.P }
func (d *HandlerDecl) Pos() token.Pos { return d.P }

func (*UseDecl) declNode()     {}
func (*ConstDecl) declNode()   {}
func (*RegDecl) declNode()     {}
func (*GlobalVar) declNode()   {}
func (*StructDecl) declNode()  {}
func (*FuncDecl) declNode()    {}
func (*HandlerDecl) declNode() {}

// File は 1 つの .blc ファイル(= 1 モジュール)。
type File struct {
	Path  string
	Decls []Decl
}
