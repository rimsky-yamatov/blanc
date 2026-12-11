package ast

import (
	"fmt"
	"strings"
)

// TypeString は型をソースの書き方で文字列にする。
func TypeString(t TypeExpr) string {
	switch t := t.(type) {
	case nil:
		return ""
	case *NamedType:
		return t.Name
	case *PointerType:
		if t.Far {
			return "far *" + TypeString(t.Elem)
		}
		return "*" + TypeString(t.Elem)
	case *ArrayType:
		if t.Len == nil {
			return TypeString(t.Elem) + "[]"
		}
		return TypeString(t.Elem) + "[" + ExprString(t.Len) + "]"
	}
	return fmt.Sprintf("<%T>", t)
}

// ExprString は式を完全に括弧付けした形で文字列にする。
// 演算子の優先順位や結合性を確認するテスト・デバッグ用。
func ExprString(e Expr) string {
	switch e := e.(type) {
	case nil:
		return ""
	case *Ident:
		return e.Name
	case *IntLit:
		return e.Raw
	case *FixedLit:
		return e.Raw
	case *CharLit:
		return fmt.Sprintf("%q", rune(e.Value))
	case *StringLit:
		return fmt.Sprintf("%q", e.Value)
	case *BoolLit:
		return fmt.Sprint(e.Value)
	case *EmbedExpr:
		return fmt.Sprintf("embed %q", e.Path)
	case *ArrayLit:
		return "[" + exprList(e.Elems) + "]"
	case *UnaryExpr:
		return "(" + e.Op.String() + ExprString(e.X) + ")"
	case *BinaryExpr:
		return "(" + ExprString(e.X) + " " + e.Op.String() + " " + ExprString(e.Y) + ")"
	case *CallExpr:
		return ExprString(e.Fun) + "(" + exprList(e.Args) + ")"
	case *CastExpr:
		return TypeString(e.Type) + "(" + ExprString(e.X) + ")"
	case *IndexExpr:
		return ExprString(e.X) + "[" + ExprString(e.Index) + "]"
	case *FieldExpr:
		return ExprString(e.X) + "." + e.Name
	}
	return fmt.Sprintf("<%T>", e)
}

func exprList(es []Expr) string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = ExprString(e)
	}
	return strings.Join(parts, ", ")
}

// Dump はファイル全体をインデント付きの木として文字列にする(blc ast 用)。
func Dump(f *File) string {
	var d dumper
	d.line(0, "file %s", f.Path)
	for _, decl := range f.Decls {
		d.decl(1, decl)
	}
	return d.sb.String()
}

type dumper struct{ sb strings.Builder }

func (d *dumper) line(depth int, format string, args ...any) {
	d.sb.WriteString(strings.Repeat("  ", depth))
	fmt.Fprintf(&d.sb, format, args...)
	d.sb.WriteByte('\n')
}

func attrString(attrs []*Attr) string {
	var sb strings.Builder
	for _, a := range attrs {
		fmt.Fprintf(&sb, "@%s(%s) ", a.Name, exprList(a.Args))
	}
	return sb.String()
}

func (d *dumper) decl(n int, decl Decl) {
	switch x := decl.(type) {
	case *UseDecl:
		names := make([]string, len(x.Names))
		for i, id := range x.Names {
			names[i] = id.Name
		}
		d.line(n, "use %s", strings.Join(names, ", "))
	case *ConstDecl:
		d.line(n, "const %s %s = %s", TypeString(x.Type), x.Name.Name, ExprString(x.Value))
	case *RegDecl:
		d.line(n, "reg %s %s @ %s", TypeString(x.Type), x.Name.Name, ExprString(x.Addr))
	case *GlobalVar:
		s := fmt.Sprintf("%s%s %s %s", attrString(x.Attrs), x.Place, TypeString(x.Type), x.Name.Name)
		if x.Value != nil {
			s += " = " + ExprString(x.Value)
		}
		d.line(n, "%s", s)
	case *StructDecl:
		d.line(n, "struct %s", x.Name.Name)
		for _, f := range x.Fields {
			d.line(n+1, "%s %s", TypeString(f.Type), f.Name.Name)
		}
	case *FuncDecl:
		params := make([]string, len(x.Params))
		for i, p := range x.Params {
			params[i] = TypeString(p.Type) + " " + p.Name.Name
		}
		s := attrString(x.Attrs)
		if x.Rec {
			s += "rec "
		}
		s += fmt.Sprintf("fn %s(%s)", x.Name.Name, strings.Join(params, ", "))
		if x.Result != nil {
			s += " -> " + TypeString(x.Result)
		}
		d.line(n, "%s", s)
		d.block(n+1, x.Body)
	case *HandlerDecl:
		d.line(n, "on %s", x.Event.Name)
		d.block(n+1, x.Body)
	default:
		d.line(n, "<%T>", decl)
	}
}

func (d *dumper) block(n int, b *Block) {
	for _, s := range b.Stmts {
		d.stmt(n, s)
	}
}

func (d *dumper) stmt(n int, s Stmt) {
	switch x := s.(type) {
	case *Block:
		d.line(n, "block")
		d.block(n+1, x)
	case *LocalVar:
		str := fmt.Sprintf("var %s %s", TypeString(x.Type), x.Name.Name)
		if x.Value != nil {
			str += " = " + ExprString(x.Value)
		}
		d.line(n, "%s", str)
	case *AssignStmt:
		d.line(n, "%s %s %s", ExprString(x.LHS), x.Op, ExprString(x.RHS))
	case *ExprStmt:
		d.line(n, "%s", ExprString(x.X))
	case *IfStmt:
		d.line(n, "if %s", ExprString(x.Cond))
		d.block(n+1, x.Then)
		if x.Else != nil {
			d.line(n, "else")
			d.stmt(n+1, x.Else)
		}
	case *WhileStmt:
		d.line(n, "while %s", ExprString(x.Cond))
		d.block(n+1, x.Body)
	case *LoopStmt:
		d.line(n, "loop")
		d.block(n+1, x.Body)
	case *ForStmt:
		d.line(n, "for %s in %s..%s", x.Var.Name, ExprString(x.From), ExprString(x.To))
		d.block(n+1, x.Body)
	case *BreakStmt:
		d.line(n, "break")
	case *ContinueStmt:
		d.line(n, "continue")
	case *ReturnStmt:
		if x.Value != nil {
			d.line(n, "return %s", ExprString(x.Value))
		} else {
			d.line(n, "return")
		}
	case *AsmStmt:
		d.line(n, "asm {%d 行}", strings.Count(strings.TrimSpace(x.Text), "\n")+1)
	default:
		d.line(n, "<%T>", s)
	}
}
