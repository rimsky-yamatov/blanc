package check

import (
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// ===== 1. 名前の収集 =====

func (c *checker) collect(name string, f *ast.File) {
	m := &Module{Name: name, File: f, Scope: map[string]*Object{}, Uses: map[string]bool{}}
	c.info.Modules[name] = m

	add := func(o *Object) {
		o.Module = name
		o.Bank = -1
		if prev, ok := m.Scope[o.Name]; ok {
			c.errorf(o.Pos, "%s は %s で既に宣言されています", o.Name, prev.Pos)
			return
		}
		if _, ok := Universe[o.Name]; ok {
			c.errorf(o.Pos, "%s は組み込みの名前なので宣言できません", o.Name)
			return
		}
		m.Scope[o.Name] = o
	}

	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.UseDecl:
			for _, id := range d.Names {
				m.Uses[id.Name] = true
			}
		case *ast.ConstDecl:
			add(&Object{Kind: ObjConst, Name: d.Name.Name, Pos: d.Name.P, decl: d})
		case *ast.RegDecl:
			add(&Object{Kind: ObjReg, Name: d.Name.Name, Pos: d.Name.P, decl: d})
		case *ast.GlobalVar:
			o := &Object{Kind: ObjGlobal, Name: d.Name.Name, Pos: d.Name.P, Place: d.Place, decl: d}
			add(o)
			c.info.Globals = append(c.info.Globals, o)
		case *ast.StructDecl:
			st := &types.Struct{Module: name, Name: d.Name.Name}
			add(&Object{Kind: ObjStruct, Name: d.Name.Name, Pos: d.Name.P, Type: st, decl: d})
		case *ast.FuncDecl:
			fi := &FuncInfo{Name: d.Name.Name, Module: name, Pos: d.Name.P, Rec: d.Rec, Decl: d, Bank: -1}
			add(&Object{Kind: ObjFunc, Name: d.Name.Name, Pos: d.Name.P, Func: fi, decl: d})
			c.info.Funcs = append(c.info.Funcs, fi)
			if name == "main" && fi.Name == "main" {
				c.info.Main = fi
			}
		case *ast.HandlerDecl:
			fi := &FuncInfo{Name: d.Event.Name, Module: name, Pos: d.P, Handler: d.Event.Name, HDecl: d, Bank: 0,
				Sig: &types.Func{}}
			for _, other := range c.info.Funcs {
				if other.Handler == fi.Handler {
					c.errorf(d.P, "on %s は %s で既に定義されています(プログラム全体で 1 つだけです)", fi.Handler, other.Pos)
				}
			}
			c.info.Funcs = append(c.info.Funcs, fi)
		}
	}
	// use したモジュール名と同じ名前の宣言は、モジュール参照と区別できないので禁止する。
	for n := range m.Uses {
		if o, ok := m.Scope[n]; ok {
			c.errorf(o.Pos, "%s は use したモジュールと同じ名前なので宣言できません", n)
		}
	}
}

// ===== 2. 宣言の解決 =====

func (c *checker) resolveModule(m *Module) {
	for _, d := range m.File.Decls {
		var name string
		switch d := d.(type) {
		case *ast.ConstDecl:
			name = d.Name.Name
		case *ast.RegDecl:
			name = d.Name.Name
		case *ast.GlobalVar:
			name = d.Name.Name
		case *ast.StructDecl:
			name = d.Name.Name
		case *ast.FuncDecl:
			name = d.Name.Name
		default:
			continue
		}
		if o := m.Scope[name]; o != nil && o.decl == d {
			c.resolveObj(o)
		}
	}
}

// resolveObj は宣言を解決する。定数や構造体は参照されたときに先に解決されることがある。
func (c *checker) resolveObj(o *Object) {
	if o.resolved {
		return
	}
	if o.pending {
		switch o.Kind {
		case ObjStruct:
			c.errorf(o.Pos, "構造体 %s が自分自身を値として含んでいます(ポインタにしてください)", o.Name)
		default:
			c.errorf(o.Pos, "%s の定義が循環しています", o.Name)
		}
		return
	}
	o.pending = true
	// 宣言のあるモジュールの文脈で解決する(関数本体の検査中に呼ばれることもある)。
	savedMod, savedScopes := c.mod, c.scopes
	c.mod, c.scopes = c.info.Modules[o.Module], nil
	defer func() {
		c.mod, c.scopes = savedMod, savedScopes
		o.pending = false
		o.resolved = true
	}()

	switch d := o.decl.(type) {
	case *ast.StructDecl:
		c.resolveStruct(o, d)
	case *ast.ConstDecl:
		c.resolveConst(o, d)
	case *ast.RegDecl:
		c.resolveReg(o, d)
	case *ast.GlobalVar:
		c.resolveGlobal(o, d)
	case *ast.FuncDecl:
		c.resolveFunc(o, d)
	}
}

func (c *checker) resolveStruct(o *Object, d *ast.StructDecl) {
	st := o.Type.(*types.Struct)
	for _, f := range d.Fields {
		t := c.resolveType(f.Type, false)
		if t == nil {
			continue
		}
		if st.FieldByName(f.Name.Name) != nil {
			c.errorf(f.Name.P, "フィールド %s が重複しています", f.Name.Name)
			continue
		}
		st.AddField(f.Name.Name, t)
	}
	if len(d.Fields) == 0 {
		c.errorf(o.Pos, "構造体 %s にフィールドがありません", o.Name)
	}
	st.Complete = true
}

func (c *checker) resolveConst(o *Object, d *ast.ConstDecl) {
	t := c.resolveType(d.Type, false)
	if t == nil {
		return
	}
	if _, ok := t.(*types.Basic); !ok {
		c.errorf(d.Type.Pos(), "定数の型は組み込み型(u8 など)にしてください")
		return
	}
	o.Type = t
	x := c.expr(d.Value)
	if x.mode == invalid {
		return
	}
	if x.val == nil {
		c.errorf(d.Value.Pos(), "定数 %s の値はコンパイル時に決まる式にしてください", o.Name)
		return
	}
	if c.assign(&x, t, "定数 "+o.Name+" の値") {
		o.Value = x.val
	}
}

func (c *checker) resolveReg(o *Object, d *ast.RegDecl) {
	t := c.resolveType(d.Type, false)
	if t == nil {
		return
	}
	switch t {
	case types.TU8, types.TI8, types.TU16, types.TI16:
	default:
		c.errorf(d.Type.Pos(), "レジスタの型は u8 / i8 / u16 / i16 のいずれかにしてください")
		return
	}
	o.Type = t
	if v, ok := c.constInt(d.Addr, "レジスタのアドレス"); ok {
		if v < 0 || v+int64(t.Size()) > 0x10000 {
			c.errorf(d.Addr.Pos(), "レジスタのアドレス 0x%X はバンク $00 の範囲(0x0000〜0xFFFF)外です", v)
			return
		}
		o.Addr = int(v)
	}
}

func (c *checker) resolveGlobal(o *Object, d *ast.GlobalVar) {
	isROM := d.Place == ast.PlaceROM
	t := c.resolveType(d.Type, isROM && d.Value != nil)
	if t == nil {
		return
	}
	o.Bank = c.bankAttr(d.Attrs)
	if isROM {
		o.Type = c.romInit(o, t, d.Value)
		o.Init = d.Value
		return
	}
	o.Type = t
	if d.Value == nil {
		return
	}
	if _, ok := t.(*types.Basic); !ok {
		c.errorf(d.Value.Pos(), "初期値を書けるのは組み込み型の変数だけです(配列・構造体・ポインタは main で代入してください)")
		return
	}
	x := c.expr(d.Value)
	if x.mode == invalid {
		return
	}
	if x.val == nil {
		c.errorf(d.Value.Pos(), "変数 %s の初期値はコンパイル時に決まる式にしてください", o.Name)
		return
	}
	if c.assign(&x, t, "変数 "+o.Name+" の初期値") {
		o.Value = x.val
	}
}

// romInit は rom 変数の初期値を検査し、要素数を確定した型を返す。
func (c *checker) romInit(o *Object, t types.Type, init ast.Expr) types.Type {
	arr, isArr := t.(*types.Array)
	setLen := func(n int, pos token.Pos) types.Type {
		if arr.Len == -1 {
			return &types.Array{Elem: arr.Elem, Len: n}
		}
		if arr.Len != n {
			c.errorf(pos, "%s の要素数は %d ですが、初期値は %d 個あります", o.Name, arr.Len, n)
		}
		return arr
	}
	switch v := init.(type) {
	case *ast.StringLit:
		if !isArr || arr.Elem != types.TU8 {
			c.errorf(v.P, "文字列で初期化できるのは u8 の配列だけです")
			return t
		}
		return setLen(len(v.Value)+1, v.P) // 終端の 0 を含む
	case *ast.EmbedExpr:
		if !isArr || arr.Elem != types.TU8 {
			c.errorf(v.P, "embed で初期化できるのは u8 の配列だけです")
			return t
		}
		if c.conf.EmbedSize == nil {
			return setLen(0, v.P)
		}
		n, err := c.conf.EmbedSize(v.Path)
		if err != nil {
			c.errorf(v.P, "embed %q を読めません: %v", v.Path, err)
			return t
		}
		if n == 0 {
			c.errorf(v.P, "embed %q は空のファイルです", v.Path)
		}
		return setLen(n, v.P)
	case *ast.ArrayLit:
		if !isArr {
			c.errorf(v.P, "配列リテラルで初期化できるのは配列だけです")
			return t
		}
		if _, ok := arr.Elem.(*types.Basic); !ok {
			c.errorf(v.P, "配列リテラルの要素の型は組み込み型にしてください(%s)", arr.Elem)
			return t
		}
		for _, e := range v.Elems {
			x := c.expr(e)
			if x.mode == invalid {
				continue
			}
			if x.val == nil {
				c.errorf(e.Pos(), "配列リテラルの要素はコンパイル時に決まる値にしてください")
				continue
			}
			c.assign(&x, arr.Elem, "配列の要素")
		}
		if len(v.Elems) == 0 {
			c.errorf(v.P, "空の配列リテラルは書けません")
		}
		return setLen(len(v.Elems), v.P)
	}
	if isArr {
		c.errorf(init.Pos(), "rom の配列は文字列・配列リテラル・embed のいずれかで初期化してください")
		return t
	}
	if _, ok := t.(*types.Basic); !ok {
		c.errorf(init.Pos(), "rom 変数の型は組み込み型か配列にしてください(%s)", t)
		return t
	}
	x := c.expr(init)
	if x.mode == invalid {
		return t
	}
	if x.val == nil {
		c.errorf(init.Pos(), "rom 変数の初期値はコンパイル時に決まる値にしてください")
		return t
	}
	if c.assign(&x, t, "rom 変数 "+o.Name+" の初期値") {
		o.Value = x.val
	}
	return t
}

func (c *checker) resolveFunc(o *Object, d *ast.FuncDecl) {
	fi := o.Func
	sig := &types.Func{}
	for _, p := range d.Params {
		t := c.resolveType(p.Type, false)
		if t == nil {
			t = types.TU8 // エラーは報告済み。後続の検査を続けるための仮の型
		} else if !isScalar(t) {
			c.errorf(p.Type.Pos(), "%s 型は引数にできません(ポインタで渡してください)", t)
			t = types.TU8
		}
		sig.Params = append(sig.Params, t)
		fi.Params = append(fi.Params, &Object{Kind: ObjParam, Name: p.Name.Name, Module: o.Module, Pos: p.Name.P, Type: t, Bank: -1, resolved: true})
	}
	if d.Result != nil {
		t := c.resolveType(d.Result, false)
		if t != nil && !isScalar(t) {
			c.errorf(d.Result.Pos(), "%s 型は戻り値にできません(ポインタで返してください)", t)
			t = nil
		}
		sig.Result = t
	}
	fi.Sig = sig
	o.Type = sig
	fi.Bank = c.bankAttr(d.Attrs)
}

// isScalar は引数・戻り値にできる型(組み込み型とポインタ)かどうか。
func isScalar(t types.Type) bool {
	switch t.(type) {
	case *types.Basic, *types.Pointer:
		return true
	}
	return false
}

// bankAttr は @bank(n) を読み、バンク番号を返す(指定なしは -1)。
func (c *checker) bankAttr(attrs []*ast.Attr) int {
	bank := -1
	for _, a := range attrs {
		if a.Name != "bank" {
			c.errorf(a.P, "不明な属性 @%s です(v0.1 で使えるのは @bank だけです)", a.Name)
			continue
		}
		if bank != -1 {
			c.errorf(a.P, "@bank が重複しています")
			continue
		}
		if len(a.Args) != 1 {
			c.errorf(a.P, "@bank にはバンク番号を 1 つ指定してください")
			continue
		}
		v, ok := c.constInt(a.Args[0], "バンク番号")
		if !ok {
			continue
		}
		switch {
		case v == 0:
			c.errorf(a.Args[0].Pos(), "バンク 0 は起動コードと割り込みハンドラ用に予約されています")
		case v < 0 || (c.conf.ROMBanks > 0 && v >= int64(c.conf.ROMBanks)):
			c.errorf(a.Args[0].Pos(), "バンク %d は ROM の範囲外です(1〜%d)", v, c.conf.ROMBanks-1)
		default:
			bank = int(v)
		}
	}
	return bank
}

// ===== 型の解決 =====

// resolveType は構文上の型を意味論上の型にする。
// allowOpen が true なら要素数省略の配列(T[])を許し、Len = -1 で返す。
// エラーのときは nil を返す。
func (c *checker) resolveType(t ast.TypeExpr, allowOpen bool) types.Type {
	switch t := t.(type) {
	case *ast.NamedType:
		if t.Builtin {
			return types.BasicByName[t.Name]
		}
		o := c.mod.Scope[t.Name]
		if o == nil || o.Kind != ObjStruct {
			if o != nil {
				c.errorf(t.P, "%s は型ではありません(%s)", t.Name, o.Kind)
			} else {
				c.errorf(t.P, "型 %s が見つかりません", t.Name)
			}
			return nil
		}
		// 値として含むので、フィールドの解決が済んでいる必要がある。
		c.resolveObj(o)
		st := o.Type.(*types.Struct)
		if !st.Complete {
			return nil
		}
		return st
	case *ast.PointerType:
		elem := c.resolvePointee(t.Elem)
		if elem == nil {
			return nil
		}
		return &types.Pointer{Far: t.Far, Elem: elem}
	case *ast.ArrayType:
		elem := c.resolveType(t.Elem, false)
		if elem == nil {
			return nil
		}
		if t.Len == nil {
			if !allowOpen {
				c.errorf(t.P, "要素数を省略できるのは、初期値付きの rom 配列だけです")
				return nil
			}
			return &types.Array{Elem: elem, Len: -1}
		}
		n, ok := c.constInt(t.Len, "配列の要素数")
		if !ok {
			return nil
		}
		if n <= 0 || n > 0xFFFF {
			c.errorf(t.Len.Pos(), "配列の要素数は 1〜65535 にしてください(%d)", n)
			return nil
		}
		return &types.Array{Elem: elem, Len: int(n)}
	}
	return nil
}

// resolvePointee はポインタの指す先の型を解決する。
// 構造体はフィールドの解決を待たずに参照できる(自己参照するリストなどのため)。
func (c *checker) resolvePointee(t ast.TypeExpr) types.Type {
	if nt, ok := t.(*ast.NamedType); ok && !nt.Builtin {
		if o := c.mod.Scope[nt.Name]; o != nil && o.Kind == ObjStruct {
			return o.Type
		}
	}
	return c.resolveType(t, false)
}

// constInt は式を整数定数として評価する。
func (c *checker) constInt(e ast.Expr, what string) (int64, bool) {
	x := c.expr(e)
	if x.mode == invalid {
		return 0, false
	}
	if x.val == nil || x.val.Fixed || !types.IsInteger(x.typ) {
		c.errorf(e.Pos(), "%s は整数の定数にしてください", what)
		return 0, false
	}
	c.convertUntyped(&x, defaultType(x.typ))
	return x.val.I, true
}
