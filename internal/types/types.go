// Package types は型検査で使う意味論上の型を定義する。
//
// 構文木の型(ast.TypeExpr)はソースの書き方をそのまま表すのに対し、
// ここでの型は名前解決とサイズ計算が済んだもの。
package types

import (
	"fmt"
	"strings"
)

// Type は Blanc の型。
type Type interface {
	String() string
	// Size はメモリ上のバイト数。
	Size() int
}

// BasicKind は組み込み型の種類。
type BasicKind int

const (
	U8 BasicKind = iota
	I8
	U16
	I16
	U24
	Bool
	Fx88

	// UntypedInt は型を持たない整数定数(リテラルや文字リテラル)。
	UntypedInt
	// UntypedFixed は型を持たない小数定数(1.5 など)。
	UntypedFixed
)

// Basic は組み込み型と、型なし定数の型。
type Basic struct {
	Kind BasicKind
	name string
	size int
}

func (b *Basic) String() string { return b.name }
func (b *Basic) Size() int      { return b.size }

// 組み込み型のインスタンス。同じ型は常に同じポインタなので == で比較できる。
var (
	TU8           = &Basic{U8, "u8", 1}
	TI8           = &Basic{I8, "i8", 1}
	TU16          = &Basic{U16, "u16", 2}
	TI16          = &Basic{I16, "i16", 2}
	TU24          = &Basic{U24, "u24", 3}
	TBool         = &Basic{Bool, "bool", 1}
	TFx88         = &Basic{Fx88, "fx8_8", 2}
	TUntypedInt   = &Basic{UntypedInt, "型なし整数", 0}
	TUntypedFixed = &Basic{UntypedFixed, "型なし小数", 0}
)

// BasicByName は組み込み型名から型を引く。
var BasicByName = map[string]*Basic{
	"u8": TU8, "i8": TI8, "u16": TU16, "i16": TI16,
	"u24": TU24, "bool": TBool, "fx8_8": TFx88,
}

// Pointer は *T(near、2 バイト)または far *T(far、3 バイト)。
type Pointer struct {
	Far  bool
	Elem Type
}

func (p *Pointer) String() string {
	if p.Far {
		return "far *" + p.Elem.String()
	}
	return "*" + p.Elem.String()
}

func (p *Pointer) Size() int {
	if p.Far {
		return 3
	}
	return 2
}

// Array は T[N]。
type Array struct {
	Elem Type
	Len  int
}

func (a *Array) String() string { return fmt.Sprintf("%s[%d]", a.Elem, a.Len) }
func (a *Array) Size() int      { return a.Elem.Size() * a.Len }

// Field は構造体のフィールド。
type Field struct {
	Name   string
	Type   Type
	Offset int
}

// Struct は構造体型。フィールドは宣言順に隙間なく並ぶ。
type Struct struct {
	Module string
	Name   string
	Fields []*Field
	size   int
	// Complete はフィールドの解決が終わったかどうか(自己参照の検出に使う)。
	Complete bool
}

func (s *Struct) String() string {
	if s.Module == "" || s.Module == "main" {
		return s.Name
	}
	return s.Module + "." + s.Name
}

func (s *Struct) Size() int { return s.size }

// AddField はフィールドを末尾に追加し、オフセットとサイズを更新する。
func (s *Struct) AddField(name string, t Type) *Field {
	f := &Field{Name: name, Type: t, Offset: s.size}
	s.Fields = append(s.Fields, f)
	s.size += t.Size()
	return f
}

// FieldByName は名前でフィールドを探す。
func (s *Struct) FieldByName(name string) *Field {
	for _, f := range s.Fields {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Func は関数の型(シグネチャ)。Result が nil なら戻り値なし。
type Func struct {
	Params []Type
	Result Type
}

func (f *Func) String() string {
	ps := make([]string, len(f.Params))
	for i, p := range f.Params {
		ps[i] = p.String()
	}
	s := "fn(" + strings.Join(ps, ", ") + ")"
	if f.Result != nil {
		s += " -> " + f.Result.String()
	}
	return s
}

func (f *Func) Size() int { return 0 }

// ===== 型の性質 =====

// IsInteger は整数型(型なし整数を含む)かどうか。
func IsInteger(t Type) bool {
	b, ok := t.(*Basic)
	if !ok {
		return false
	}
	switch b.Kind {
	case U8, I8, U16, I16, U24, UntypedInt:
		return true
	}
	return false
}

// IsSigned は符号付きの型かどうか。
func IsSigned(t Type) bool {
	b, ok := t.(*Basic)
	return ok && (b.Kind == I8 || b.Kind == I16 || b.Kind == Fx88)
}

// IsNumeric は算術演算(+ -)ができる型かどうか。
func IsNumeric(t Type) bool {
	if IsInteger(t) {
		return true
	}
	b, ok := t.(*Basic)
	return ok && (b.Kind == Fx88 || b.Kind == UntypedFixed)
}

// IsUntyped は型なし定数の型かどうか。
func IsUntyped(t Type) bool {
	b, ok := t.(*Basic)
	return ok && (b.Kind == UntypedInt || b.Kind == UntypedFixed)
}

// IsPointer はポインタ型かどうか。
func IsPointer(t Type) bool {
	_, ok := t.(*Pointer)
	return ok
}

// Identical は 2 つの型が同じかどうか。
func Identical(a, b Type) bool {
	if a == b {
		return true
	}
	switch a := a.(type) {
	case *Pointer:
		b, ok := b.(*Pointer)
		return ok && a.Far == b.Far && Identical(a.Elem, b.Elem)
	case *Array:
		b, ok := b.(*Array)
		return ok && a.Len == b.Len && Identical(a.Elem, b.Elem)
	}
	return false
}

// Range は整数型が表せる値の範囲を返す。
func Range(t Type) (min, max int64, ok bool) {
	b, isBasic := t.(*Basic)
	if !isBasic {
		return 0, 0, false
	}
	switch b.Kind {
	case U8:
		return 0, 0xFF, true
	case I8:
		return -0x80, 0x7F, true
	case U16:
		return 0, 0xFFFF, true
	case I16:
		return -0x8000, 0x7FFF, true
	case U24:
		return 0, 0xFFFFFF, true
	}
	return 0, 0, false
}
