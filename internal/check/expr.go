package check

import (
	"strconv"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// mode は式の評価結果の種類。
type mode int

const (
	invalid  mode = iota // エラー(報告済み)
	novalue              // 戻り値のない関数の呼び出し
	value                // 値(代入できない)
	variable             // 代入できる場所(変数・要素・フィールド・参照外し)
	funcval              // 関数名
	modref               // モジュール名(. の左側でだけ使える)
)

// operand は式の検査結果。
type operand struct {
	mode     mode
	expr     ast.Expr
	typ      types.Type
	val      *Value  // 定数なら値
	obj      *Object // 名前が指す実体(関数呼び出しの解決に使う)
	readonly bool    // rom や定数など、書き換えられない場所
	far      bool    // far メモリ(rom / wram far)にある。& を取ると far ポインタになる
	module   string  // modref のモジュール名
}

// expr は式を検査して結果を返し、Info に記録する。
func (c *checker) expr(e ast.Expr) operand {
	x := c.expr0(e)
	x.expr = e
	if x.mode != invalid && x.mode != modref && x.typ != nil {
		c.info.Types[e] = x.typ
		if x.val != nil {
			c.info.Consts[e] = x.val
		}
	}
	return x
}

func (c *checker) expr0(e ast.Expr) operand {
	switch e := e.(type) {
	case *ast.Ident:
		return c.ident(e)
	case *ast.IntLit:
		return operand{mode: value, typ: types.TUntypedInt, val: intVal(int64(e.Value))}
	case *ast.CharLit:
		return operand{mode: value, typ: types.TUntypedInt, val: intVal(int64(e.Value))}
	case *ast.FixedLit:
		f, err := strconv.ParseFloat(e.Raw, 64)
		if err != nil {
			c.errorf(e.P, "小数 %s を読めません", e.Raw)
			return operand{}
		}
		return operand{mode: value, typ: types.TUntypedFixed, val: fixedVal(f)}
	case *ast.BoolLit:
		v := int64(0)
		if e.Value {
			v = 1
		}
		return operand{mode: value, typ: types.TBool, val: intVal(v)}
	case *ast.StringLit:
		return operand{mode: value, typ: farU8, readonly: true, far: true}
	case *ast.ArrayLit:
		c.errorf(e.P, "配列リテラルは rom 変数の初期値にしか書けません")
	case *ast.EmbedExpr:
		c.errorf(e.P, "embed は rom 変数の初期値にしか書けません")
	case *ast.UnaryExpr:
		return c.unary(e)
	case *ast.BinaryExpr:
		return c.binary(e)
	case *ast.CallExpr:
		return c.call(e)
	case *ast.CastExpr:
		return c.cast(e)
	case *ast.IndexExpr:
		return c.index(e)
	case *ast.FieldExpr:
		return c.field(e)
	default:
		c.errorf(e.Pos(), "この式はまだ扱えません(%T)", e)
	}
	return operand{}
}

// ===== 名前 =====

func (c *checker) ident(e *ast.Ident) operand {
	o := c.lookup(e.Name)
	if o == nil {
		if c.mod != nil && c.mod.Uses[e.Name] {
			return operand{mode: modref, module: e.Name}
		}
		if _, std := StdModules[e.Name]; std {
			c.errorf(e.P, "標準モジュール %s を使うには use %s が必要です", e.Name, e.Name)
		} else if c.info.Modules[e.Name] != nil {
			c.errorf(e.P, "モジュール %s を使うには use %s が必要です", e.Name, e.Name)
		} else {
			c.errorf(e.P, "%s が見つかりません", e.Name)
		}
		return operand{}
	}
	c.info.Uses[e] = o
	return c.objOperand(o, e.P)
}

// objOperand は名前が指す実体を式の結果にする。
func (c *checker) objOperand(o *Object, pos token.Pos) operand {
	c.resolveObj(o)
	if o.Type == nil {
		return operand{} // 宣言側のエラーは報告済み
	}
	switch o.Kind {
	case ObjConst:
		if o.Value == nil {
			return operand{}
		}
		return operand{mode: value, typ: o.Type, val: o.Value, obj: o, readonly: true}
	case ObjReg:
		return operand{mode: variable, typ: o.Type, obj: o}
	case ObjGlobal:
		rom := o.Place == ast.PlaceROM
		x := operand{mode: variable, typ: o.Type, obj: o, readonly: rom,
			far: rom || o.Place == ast.PlaceWRAMFar}
		if rom && o.Value != nil {
			x.val = o.Value // rom の組み込み型の変数は定数として扱える
		}
		return x
	case ObjLocal, ObjParam:
		return operand{mode: variable, typ: o.Type, obj: o}
	case ObjFunc, ObjBuiltin:
		return operand{mode: funcval, typ: o.Type, obj: o}
	case ObjStruct:
		c.errorf(pos, "型名 %s は値として使えません", o.Name)
	}
	return operand{}
}

func (c *checker) field(e *ast.FieldExpr) operand {
	x := c.expr(e.X)
	switch x.mode {
	case invalid:
		return operand{}
	case modref:
		var o *Object
		if std, ok := StdModules[x.module]; ok {
			o = std[e.Name]
		} else if m := c.info.Modules[x.module]; m != nil {
			o = m.Scope[e.Name]
		}
		if o == nil {
			c.errorf(e.P, "モジュール %s に %s はありません", x.module, e.Name)
			return operand{}
		}
		c.info.Members[e] = o
		return c.objOperand(o, e.P)
	}
	st, ok := x.typ.(*types.Struct)
	res := operand{mode: x.mode, readonly: x.readonly, far: x.far}
	if p, isPtr := x.typ.(*types.Pointer); isPtr {
		// 構造体へのポインタは自動で参照外しする
		st, ok = p.Elem.(*types.Struct)
		res = operand{mode: variable, far: p.Far}
	}
	if !ok {
		c.errorf(e.P, "%s 型にはフィールドがありません", x.typ)
		return operand{}
	}
	f := st.FieldByName(e.Name)
	if f == nil {
		c.errorf(e.P, "構造体 %s にフィールド %s はありません", st, e.Name)
		return operand{}
	}
	c.info.Fields[e] = f
	res.typ = f.Type
	return res
}

func (c *checker) index(e *ast.IndexExpr) operand {
	x := c.expr(e.X)
	i := c.expr(e.Index)
	if x.mode == invalid || i.mode == invalid {
		return operand{}
	}
	if !c.checkIndex(&i) {
		return operand{}
	}
	switch t := x.typ.(type) {
	case *types.Array:
		if i.val != nil && (i.val.I < 0 || i.val.I >= int64(t.Len)) {
			c.errorf(e.Index.Pos(), "添字 %d は範囲外です(%s の要素数は %d)", i.val.I, x.typ, t.Len)
			return operand{}
		}
		mode := variable
		if x.mode != variable {
			mode = value
		}
		return operand{mode: mode, typ: t.Elem, readonly: x.readonly, far: x.far}
	case *types.Pointer:
		return operand{mode: variable, typ: t.Elem, far: t.Far}
	}
	c.errorf(e.P, "%s 型には添字を付けられません", x.typ)
	return operand{}
}

// checkIndex は添字が u8 か u16 であることを確かめる(型なし定数は u16 にする)。
func (c *checker) checkIndex(i *operand) bool {
	if types.IsUntyped(i.typ) {
		if i.val.Fixed || i.val.I < 0 {
			c.errorf(i.expr.Pos(), "添字は 0 以上の整数にしてください")
			return false
		}
		return c.convertUntyped(i, types.TU16)
	}
	if i.typ != types.TU8 && i.typ != types.TU16 {
		c.errorf(i.expr.Pos(), "添字は u8 か u16 にしてください(%s)", i.typ)
		return false
	}
	return true
}

// ===== 単項演算 =====

func (c *checker) unary(e *ast.UnaryExpr) operand {
	x := c.expr(e.X)
	if x.mode == invalid {
		return operand{}
	}
	if !c.isValue(&x) && e.Op != token.AMP {
		return operand{}
	}
	switch e.Op {
	case token.MINUS:
		if !types.IsNumeric(x.typ) {
			c.errorf(e.P, "単項 - は数値にしか使えません(%s)", x.typ)
			return operand{}
		}
		if !types.IsUntyped(x.typ) && !types.IsSigned(x.typ) {
			c.errorf(e.P, "符号なしの %s には単項 - を使えません(符号付きの型にキャストしてください)", x.typ)
			return operand{}
		}
		res := operand{mode: value, typ: x.typ}
		if x.val != nil {
			if x.val.Fixed {
				res.val = fixedVal(-x.val.F)
			} else {
				res.val = c.foldInt(-x.val.I, x.typ, e.P)
			}
		}
		return res
	case token.BANG:
		if x.typ != types.TBool {
			c.errorf(e.P, "! は bool にしか使えません(%s)", x.typ)
			return operand{}
		}
		res := operand{mode: value, typ: types.TBool}
		if x.val != nil {
			res.val = intVal(1 - x.val.I)
		}
		return res
	case token.TILDE:
		if !types.IsInteger(x.typ) {
			c.errorf(e.P, "~ は整数にしか使えません(%s)", x.typ)
			return operand{}
		}
		if types.IsUntyped(x.typ) {
			c.errorf(e.P, "~ を定数に使うときは型を付けてください(例: ~u8(%s))", x.val)
			return operand{}
		}
		res := operand{mode: value, typ: x.typ}
		if x.val != nil {
			res.val = c.foldInt(^x.val.I, x.typ, e.P)
		}
		return res
	case token.STAR:
		p, ok := x.typ.(*types.Pointer)
		if !ok {
			c.errorf(e.P, "* で参照外しできるのはポインタだけです(%s)", x.typ)
			return operand{}
		}
		return operand{mode: variable, typ: p.Elem, far: p.Far}
	case token.AMP:
		if x.mode != variable {
			c.errorf(e.P, "& でアドレスを取れるのは変数・配列の要素・フィールドだけです")
			return operand{}
		}
		return operand{mode: value, typ: &types.Pointer{Far: x.far, Elem: x.typ}}
	}
	c.errorf(e.P, "不明な単項演算子 %s です", e.Op)
	return operand{}
}

// isValue は式が値として使えるかを確かめる。
func (c *checker) isValue(x *operand) bool {
	switch x.mode {
	case value, variable:
		return true
	case novalue:
		c.errorf(x.expr.Pos(), "戻り値のない関数の呼び出しは値として使えません")
	case funcval:
		c.errorf(x.expr.Pos(), "関数は値として使えません(呼び出すには () を付けてください)")
	case modref:
		c.errorf(x.expr.Pos(), "モジュール名 %s は値として使えません", x.module)
	}
	return false
}

// ===== 二項演算 =====

func (c *checker) binary(e *ast.BinaryExpr) operand {
	x := c.expr(e.X)
	y := c.expr(e.Y)
	if x.mode == invalid || y.mode == invalid || !c.isValue(&x) || !c.isValue(&y) {
		return operand{}
	}
	switch e.Op {
	case token.LAND, token.LOR:
		if x.typ != types.TBool || y.typ != types.TBool {
			c.errorf(e.P, "%s の両辺は bool にしてください(%s と %s)", e.Op, x.typ, y.typ)
			return operand{}
		}
		res := operand{mode: value, typ: types.TBool}
		if x.val != nil && y.val != nil {
			a, b := x.val.I != 0, y.val.I != 0
			r := a && b
			if e.Op == token.LOR {
				r = a || b
			}
			res.val = boolVal(r)
		}
		return res
	case token.SHL, token.SHR:
		return c.shift(e, &x, &y)
	}

	t := c.unify(e, &x, &y)
	if t == nil {
		return operand{}
	}
	switch e.Op {
	case token.EQ, token.NEQ:
		if _, isStruct := t.(*types.Struct); isStruct {
			c.errorf(e.P, "構造体は == で比較できません")
			return operand{}
		}
		if _, isArr := t.(*types.Array); isArr {
			c.errorf(e.P, "配列は == で比較できません")
			return operand{}
		}
		return c.compare(e, &x, &y)
	case token.LT, token.GT, token.LTE, token.GTE:
		if !types.IsNumeric(t) {
			c.errorf(e.P, "%s で比較できるのは数値だけです(%s)", e.Op, t)
			return operand{}
		}
		return c.compare(e, &x, &y)
	case token.PLUS, token.MINUS:
		if !types.IsNumeric(t) {
			c.errorf(e.P, "%s は数値にしか使えません(%s)", e.Op, t)
			return operand{}
		}
	case token.STAR, token.SLASH, token.PERCENT:
		if isFixed(t) {
			c.errorf(e.P, "fx8_8 の %s は v0.1 では使えません(加減算と比較のみ)", e.Op)
			return operand{}
		}
		if !types.IsInteger(t) {
			c.errorf(e.P, "%s は整数にしか使えません(%s)", e.Op, t)
			return operand{}
		}
	case token.AMP, token.PIPE, token.CARET:
		if !types.IsInteger(t) {
			c.errorf(e.P, "%s は整数にしか使えません(%s)", e.Op, t)
			return operand{}
		}
	default:
		c.errorf(e.P, "不明な二項演算子 %s です", e.Op)
		return operand{}
	}
	res := operand{mode: value, typ: t}
	if x.val != nil && y.val != nil {
		res.val = c.foldArith(e, t, x.val, y.val)
		if res.val == nil {
			return operand{}
		}
	}
	return res
}

// unify は二項演算の両辺の型をそろえる。そろえられなければエラーを報告して nil を返す。
func (c *checker) unify(e *ast.BinaryExpr, x, y *operand) types.Type {
	ux, uy := types.IsUntyped(x.typ), types.IsUntyped(y.typ)
	switch {
	case ux && uy:
		if x.typ == types.TUntypedFixed || y.typ == types.TUntypedFixed {
			return types.TUntypedFixed
		}
		return types.TUntypedInt
	case ux:
		if !c.convertUntyped(x, y.typ) {
			return nil
		}
		return y.typ
	case uy:
		if !c.convertUntyped(y, x.typ) {
			return nil
		}
		return x.typ
	}
	if !types.Identical(x.typ, y.typ) {
		c.errorf(e.P, "%s の両辺の型が違います(%s と %s)。明示キャストしてください", e.Op, x.typ, y.typ)
		return nil
	}
	return x.typ
}

func (c *checker) compare(e *ast.BinaryExpr, x, y *operand) operand {
	res := operand{mode: value, typ: types.TBool}
	if x.val == nil || y.val == nil {
		return res
	}
	a, b := x.val.AsFloat(), y.val.AsFloat()
	if !x.val.Fixed && !y.val.Fixed {
		a, b = float64(x.val.I), float64(y.val.I)
	}
	var r bool
	switch e.Op {
	case token.EQ:
		r = a == b
	case token.NEQ:
		r = a != b
	case token.LT:
		r = a < b
	case token.GT:
		r = a > b
	case token.LTE:
		r = a <= b
	case token.GTE:
		r = a >= b
	}
	res.val = boolVal(r)
	return res
}

func (c *checker) shift(e *ast.BinaryExpr, x, y *operand) operand {
	if !types.IsInteger(x.typ) || !types.IsInteger(y.typ) {
		c.errorf(e.P, "%s は整数にしか使えません(%s と %s)", e.Op, x.typ, y.typ)
		return operand{}
	}
	if types.IsUntyped(y.typ) {
		if y.val.I < 0 {
			c.errorf(e.Y.Pos(), "シフト量は 0 以上にしてください")
			return operand{}
		}
		c.convertUntyped(y, types.TU8)
	} else if types.IsSigned(y.typ) {
		c.errorf(e.Y.Pos(), "シフト量は符号なしの型にしてください(%s)", y.typ)
		return operand{}
	}
	if types.IsUntyped(x.typ) && y.val == nil {
		c.errorf(e.X.Pos(), "シフト量が変数のときは、左辺に型を付けてください(例: u16(%s) %s n)", x.val, e.Op)
		return operand{}
	}
	res := operand{mode: value, typ: x.typ}
	if x.val != nil && y.val != nil {
		n := y.val.I
		if n > 32 {
			n = 32
		}
		v := x.val.I << uint(n)
		if e.Op == token.SHR {
			v = x.val.I >> uint(n)
		}
		res.val = c.foldInt(v, x.typ, e.P)
	}
	return res
}

func boolVal(b bool) *Value {
	if b {
		return intVal(1)
	}
	return intVal(0)
}

func isFixed(t types.Type) bool { return t == types.TFx88 || t == types.TUntypedFixed }

// foldArith は定数どうしの算術演算を計算する。
func (c *checker) foldArith(e *ast.BinaryExpr, t types.Type, a, b *Value) *Value {
	if isFixed(t) {
		x, y := a.AsFloat(), b.AsFloat()
		if e.Op == token.PLUS {
			return fixedVal(x + y)
		}
		return fixedVal(x - y)
	}
	x, y := a.I, b.I
	var r int64
	switch e.Op {
	case token.PLUS:
		r = x + y
	case token.MINUS:
		r = x - y
	case token.STAR:
		r = x * y
	case token.SLASH, token.PERCENT:
		if y == 0 {
			c.errorf(e.P, "0 で割っています")
			return nil
		}
		if e.Op == token.SLASH {
			r = x / y
		} else {
			r = x % y
		}
	case token.AMP:
		r = x & y
	case token.PIPE:
		r = x | y
	case token.CARET:
		r = x ^ y
	}
	return c.foldInt(r, t, e.P)
}

// foldInt は型付きの定数を実行時と同じく型の幅で切り詰める(ラップアラウンド)。
// 型なしの定数はそのまま返す。
func (c *checker) foldInt(v int64, t types.Type, pos token.Pos) *Value {
	if types.IsUntyped(t) {
		if v > 1<<40 || v < -(1<<40) {
			c.errorf(pos, "定数が大きすぎます")
			return nil
		}
		return intVal(v)
	}
	return intVal(wrap(v, t))
}

// wrap は値を整数型の幅に切り詰める。
func wrap(v int64, t types.Type) int64 {
	bits := uint(t.Size() * 8)
	mask := int64(1)<<bits - 1
	v &= mask
	if types.IsSigned(t) && v&(int64(1)<<(bits-1)) != 0 {
		v -= int64(1) << bits
	}
	return v
}

// ===== 型の変換と代入 =====

// defaultType は型なし定数を、ほかに手がかりがないときに使う型にする。
func defaultType(t types.Type) types.Type {
	switch t {
	case types.TUntypedInt:
		return types.TU16
	case types.TUntypedFixed:
		return types.TFx88
	}
	return t
}

// convertUntyped は型なし定数を target 型にする。収まらなければエラー。
func (c *checker) convertUntyped(x *operand, target types.Type) bool {
	if !types.IsUntyped(x.typ) {
		return true
	}
	ok := false
	switch {
	case types.IsInteger(target):
		if x.val.Fixed {
			c.errorf(x.expr.Pos(), "小数 %s は整数型 %s にできません", x.val, target)
			return false
		}
		lo, hi, _ := types.Range(target)
		ok = x.val.I >= lo && x.val.I <= hi
	case target == types.TFx88:
		ok = fitsFx(x.val)
	default:
		c.errorf(x.expr.Pos(), "定数 %s を %s 型として使えません", x.val, target)
		return false
	}
	if !ok {
		c.errorf(x.expr.Pos(), "定数 %s は %s 型に収まりません", x.val, target)
		return false
	}
	x.typ = target
	if x.expr != nil {
		c.info.Types[x.expr] = target
	}
	return true
}

// assign は値 x を target 型の場所に入れられるかを確かめる。what はエラーメッセージ用の説明。
func (c *checker) assign(x *operand, target types.Type, what string) bool {
	if !c.isValue(x) {
		return false
	}
	if types.IsUntyped(x.typ) {
		return c.convertUntyped(x, target)
	}
	if !types.Identical(x.typ, target) {
		c.errorf(x.expr.Pos(), "%s: %s 型の値を %s 型として使えません(明示キャストしてください)", what, x.typ, target)
		return false
	}
	return true
}

// ===== 呼び出しとキャスト =====

func (c *checker) call(e *ast.CallExpr) operand {
	f := c.expr(e.Fun)
	if f.mode == invalid {
		for _, a := range e.Args {
			c.expr(a)
		}
		return operand{}
	}
	if f.mode != funcval {
		c.errorf(e.P, "関数ではないものを呼び出しています")
		return operand{}
	}
	sig := f.typ.(*types.Func)
	if len(e.Args) != len(sig.Params) {
		c.errorf(e.P, "%s の引数は %d 個ですが、%d 個渡しています", f.obj.FullName(), len(sig.Params), len(e.Args))
		return operand{}
	}
	for i, a := range e.Args {
		x := c.expr(a)
		if x.mode == invalid {
			continue
		}
		c.assign(&x, sig.Params[i], f.obj.FullName()+" の "+strconv.Itoa(i+1)+" 番目の引数")
	}
	if f.obj.Module == "ppu" && f.obj.Name == "mode" {
		if a := c.info.Consts[e.Args[0]]; a == nil || a.Fixed || a.I != 0 {
			c.errorf(e.Args[0].Pos(), "ppu.mode は v0.1 では定数 0 だけを指定できます")
		}
	}
	switch {
	case f.obj.Kind == ObjFunc:
		if c.fn == nil {
			c.errorf(e.P, "定数式の中で関数は呼び出せません")
			return operand{}
		}
		c.addCall(f.obj.Func)
	case f.obj.Kind == ObjBuiltin && f.obj.Shared != "":
		if c.fn == nil {
			c.errorf(e.P, "定数式の中で関数は呼び出せません")
			return operand{}
		}
		c.addCall(c.pseudo(f.obj, e.P))
	}
	if sig.Result == nil {
		return operand{mode: novalue}
	}
	return operand{mode: value, typ: sig.Result}
}

// pseudo は標準モジュールの関数が使う共有資源(または wait_vblank)を表す擬似関数を返す。
// 呼び出しグラフに載せることで、通常の関数と同じ仕組みで競合を検査できる。
func (c *checker) pseudo(o *Object, pos token.Pos) *FuncInfo {
	kind, name := pseudoResource, o.Shared
	if o.Shared == pseudoWait {
		kind, name = pseudoWait, "wait_vblank"
	}
	for _, r := range c.info.Resources {
		if r.Name == name {
			return r
		}
	}
	r := &FuncInfo{Name: name, Pos: pos, Pseudo: kind, Bank: -1}
	c.info.Resources = append(c.info.Resources, r)
	return r
}

func (c *checker) addCall(callee *FuncInfo) {
	if c.fn.called == nil {
		c.fn.called = map[*FuncInfo]bool{}
	}
	if !c.fn.called[callee] {
		c.fn.called[callee] = true
		c.fn.Calls = append(c.fn.Calls, callee)
	}
}

func (c *checker) cast(e *ast.CastExpr) operand {
	target := c.resolveType(e.Type, false)
	x := c.expr(e.X)
	if target == nil || x.mode == invalid || !c.isValue(&x) {
		return operand{}
	}
	res := operand{mode: value, typ: target}

	if types.IsUntyped(x.typ) {
		if p, ok := target.(*types.Pointer); ok && !x.val.Fixed {
			// 整数定数からポインタへのキャスト(固定番地を指す)
			limit := int64(0xFFFF)
			if p.Far {
				limit = 0xFFFFFF
			}
			if x.val.I < 0 || x.val.I > limit {
				c.errorf(e.X.Pos(), "アドレス 0x%X は %s の範囲外です", x.val.I, target)
				return operand{}
			}
			c.info.Types[e.X] = types.TU24
			return res
		}
		if !c.convertUntyped(&x, target) {
			return operand{}
		}
		res.val = x.val
		return res
	}
	if !c.convertible(x.typ, target) {
		c.errorf(e.P, "%s 型から %s 型へはキャストできません", x.typ, target)
		return operand{}
	}
	if x.val != nil {
		switch {
		case types.IsInteger(target) && !x.val.Fixed:
			res.val = intVal(wrap(x.val.I, target))
		case types.IsInteger(target) && x.val.Fixed:
			res.val = intVal(wrap(int64(floorDiv(x.val.FxRaw(), 256)), target))
		case target == types.TFx88:
			res.val = fixedVal(x.val.AsFloat())
		}
	}
	return res
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// convertible は明示キャストで変換できる組み合わせかどうか。
func (c *checker) convertible(from, to types.Type) bool {
	if types.Identical(from, to) {
		return true
	}
	fromNum := types.IsInteger(from) || from == types.TFx88
	toNum := types.IsInteger(to) || to == types.TFx88
	if fromNum && toNum {
		return true // 整数どうし、整数と fx8_8
	}
	fp, fromPtr := from.(*types.Pointer)
	tp, toPtr := to.(*types.Pointer)
	switch {
	case fromPtr && toPtr:
		// near → far(同じ要素型)だけを許す。far → near はバンクの情報が失われる。
		return !fp.Far && tp.Far && types.Identical(fp.Elem, tp.Elem)
	case fromPtr:
		return (fp.Far && to == types.TU24) || (!fp.Far && to == types.TU16)
	case toPtr:
		return (tp.Far && from == types.TU24) || (!tp.Far && from == types.TU16)
	}
	return false
}
