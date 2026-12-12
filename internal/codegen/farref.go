package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// staticLoc は、式が「静的に決まる場所」(変数・定数の添字の要素・フィールド)なら、
// その配置とバイトのずれを返す。実行時に計算が要る場所(変数の添字・ポインタの先)は対象外。
func (g *gen) staticLoc(e ast.Expr) (*Place, int, bool) {
	if p, ok := g.varPlace(e); ok {
		return p, 0, true
	}
	switch x := e.(type) {
	case *ast.IndexExpr:
		base, off, ok := g.staticLoc(x.X)
		if !ok {
			return nil, 0, false
		}
		if _, isArr := g.info.Types[x.X].(*types.Array); !isArr {
			return nil, 0, false // ポインタの添字
		}
		idx := g.info.Consts[x.Index]
		if idx == nil {
			return nil, 0, false
		}
		return base, off + int(idx.I)*g.info.Types[x].Size(), true
	case *ast.FieldExpr:
		f := g.info.Fields[x]
		if f == nil {
			return nil, 0, false
		}
		base, off, ok := g.staticLoc(x.X)
		if !ok {
			return nil, 0, false
		}
		if _, isStruct := g.info.Types[x.X].(*types.Struct); !isStruct {
			return nil, 0, false
		}
		return base, off + f.Offset, true
	}
	return nil, 0, false
}

// farRef は 24 ビットのアドレスを指す定数の参照。ROM 内のラベル(配置の後にアドレスが決まる)か、固定のアドレス。
type farRef struct {
	label string // 空でなければ ROM 内のラベル + off
	off   int
	addr  uint32 // label が空のときの 24 ビットアドレス
}

// farRefOf は、far ポインタ式を静的な参照にできるなら返す。対応する形:
//
//	"文字列"                      文字列リテラル(ROM に置かれる)
//	&変数, &配列[定数], &構造体.フィールド   rom / wram far の変数のアドレス
//	far *T(&変数)                near ポインタを far に直したもの(バンク $00)
//	far *T(定数)                 固定の 24 ビットアドレス
func (g *gen) farRefOf(e ast.Expr) (farRef, bool) {
	switch x := e.(type) {
	case *ast.StringLit:
		return farRef{label: g.strLabel(x.Value)}, true
	case *ast.UnaryExpr:
		if x.Op.String() == "&" {
			return g.addrRef(x.X)
		}
	case *ast.CastExpr:
		if c := g.info.Consts[x.X]; c != nil && !c.Fixed {
			return farRef{addr: uint32(c.I) & 0xFFFFFF}, true
		}
		if u, ok := x.X.(*ast.UnaryExpr); ok && u.Op.String() == "&" {
			return g.addrRef(u.X)
		}
	}
	return farRef{}, false
}

// addrRef は静的な場所 e のアドレスを参照にする。
func (g *gen) addrRef(e ast.Expr) (farRef, bool) {
	p, off, ok := g.staticLoc(e)
	if !ok {
		return farRef{}, false
	}
	switch p.Kind {
	case PlaceROM:
		return farRef{label: p.Sym, off: off}, true
	default:
		return farRef{addr: uint32(p.Addr + off)}, true
	}
}

// storeFar は far 参照を、zp の dst から 3 バイト(下位・上位・バンク)に書き込む。
func (g *gen) storeFar(r farRef, dst int) {
	g.setM(true)
	if r.label != "" {
		g.emit("LDA", asm.Imm16Label(r.label, r.off))
	} else {
		g.emit("LDA", asm.I16(int(r.addr&0xFFFF)))
	}
	g.emit("STA", asm.Dir(dst))
	g.setM(false)
	if r.label != "" {
		g.emit("LDA", asm.Imm8Bank(r.label, r.off))
	} else {
		g.emit("LDA", asm.I8(int(r.addr>>16)))
	}
	g.emit("STA", asm.Dir(dst+2))
}
