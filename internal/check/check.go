// Package check は Blanc の型検査を行う。
//
// 検査は次の順に進む。
//  1. 各モジュールのトップレベルの名前を集める(collect)
//  2. 構造体・定数・レジスタ・変数・関数シグネチャを解決する(resolve)
//  3. 関数と割り込みハンドラの本体を検査する(body)
//  4. 呼び出しグラフを検査する(再帰と割り込みの再入)
//  5. メモリの使用量を検査する(layout)
//
// 結果の Info はコード生成で使う。
package check

import (
	"fmt"
	"sort"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// ObjKind は名前が指すものの種類。
type ObjKind int

const (
	ObjConst   ObjKind = iota // const
	ObjReg                    // reg
	ObjGlobal                 // zp / wram / wram far / rom の変数
	ObjLocal                  // 関数内の変数
	ObjParam                  // 関数の引数
	ObjFunc                   // fn
	ObjStruct                 // struct の型名
	ObjBuiltin                // 標準モジュールの関数・wait_vblank
)

func (k ObjKind) String() string {
	return [...]string{"定数", "レジスタ", "変数", "ローカル変数", "引数", "関数", "構造体", "組み込み関数"}[k]
}

// Object は名前が指す実体。
type Object struct {
	Kind   ObjKind
	Name   string
	Module string
	Pos    token.Pos
	Type   types.Type

	Place ast.Placement // ObjGlobal の配置
	Value *Value        // ObjConst の値、または初期値が定数の ObjGlobal の値
	Addr  int           // ObjReg のアドレス
	Func  *FuncInfo     // ObjFunc
	Bank  int           // @bank で指定されたバンク(指定なしは -1)

	// Shared は、ObjBuiltin が共有ハードウェア資源(PPU のアドレスや DMA)を使う場合の資源名。
	// 空なら、どこからでも呼べる。
	Shared string

	// Init は rom 変数の初期値(ArrayLit / StringLit / EmbedExpr / 定数)。
	Init ast.Expr

	decl     ast.Node
	resolved bool
	pending  bool // 解決中(循環の検出用)
}

// FullName はモジュール名付きの名前(main モジュールは省略)。
func (o *Object) FullName() string {
	if o.Module == "" || o.Module == "main" {
		return o.Name
	}
	return o.Module + "." + o.Name
}

// FuncInfo は関数または割り込みハンドラの情報。
type FuncInfo struct {
	Name    string
	Module  string
	Pos     token.Pos
	Rec     bool
	Handler string // 割り込みハンドラなら "vblank" / "irq"
	Sig     *types.Func
	Params  []*Object
	Locals  []*Object
	Calls   []*FuncInfo // 本体から呼んでいる関数(重複なし、呼び出し順)
	HasAsm  bool
	Bank    int

	// Pseudo は、標準モジュールの呼び出しを表す擬似的な関数のとき、その種類(pseudoResource / pseudoWait)。
	Pseudo string

	Decl   *ast.FuncDecl    // 関数のとき
	HDecl  *ast.HandlerDecl // ハンドラのとき
	called map[*FuncInfo]bool
}

// DisplayName はエラーメッセージ用の名前。
func (f *FuncInfo) DisplayName() string {
	if f.Pseudo != "" {
		return f.Name
	}
	if f.Handler != "" {
		return "on " + f.Handler
	}
	if f.Module == "main" {
		return "fn " + f.Name
	}
	return "fn " + f.Module + "." + f.Name
}

// FrameSize は非再入関数の静的領域(引数とローカル変数)のバイト数。
func (f *FuncInfo) FrameSize() int {
	n := 0
	for _, p := range f.Params {
		n += p.Type.Size()
	}
	for _, l := range f.Locals {
		n += l.Type.Size()
	}
	return n
}

// Module は 1 モジュール分の名前表。
type Module struct {
	Name  string
	File  *ast.File
	Scope map[string]*Object
	Uses  map[string]bool // use したモジュール名
}

// Info は型検査の結果。
type Info struct {
	Types   map[ast.Expr]types.Type    // 各式の型(型なし定数は変換後の型)
	Consts  map[ast.Expr]*Value        // 定数式の値
	Uses    map[*ast.Ident]*Object     // 識別子が指す実体
	Members map[*ast.FieldExpr]*Object // モジュールのメンバー参照(ppu.print、player.steps など)
	Fields  map[*ast.FieldExpr]*types.Field
	Modules map[string]*Module
	Funcs   []*FuncInfo // 関数とハンドラ(モジュール名順・宣言順)
	Globals []*Object   // トップレベルの変数(モジュール名順・宣言順)
	Main    *FuncInfo

	// Resources は共有資源ごとの擬似関数(呼び出しグラフの検査用)。
	Resources []*FuncInfo
}

// 擬似関数の種類。
const (
	pseudoResource = "resource"
	pseudoWait     = "wait_vblank"
)

// Config は検査の設定。
type Config struct {
	// EmbedSize は embed "path" のファイルのバイト数を返す。
	EmbedSize func(path string) (int, error)
	// ROMBanks は ROM のバンク数(@bank の範囲検査に使う)。0 なら検査しない。
	ROMBanks int
}

// Error は型エラー。
type Error struct {
	Pos token.Pos
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

type checker struct {
	conf Config
	info *Info
	errs []error

	// 関数本体の検査中の状態
	mod       *Module
	fn        *FuncInfo
	scopes    []map[string]*Object
	loopDepth int
}

// Check はモジュール群を型検査する。modules のキーはモジュール名で、"main" が必要。
func Check(modules map[string]*ast.File, conf Config) (*Info, []error) {
	c := &checker{
		conf: conf,
		info: &Info{
			Types:   map[ast.Expr]types.Type{},
			Consts:  map[ast.Expr]*Value{},
			Uses:    map[*ast.Ident]*Object{},
			Members: map[*ast.FieldExpr]*Object{},
			Fields:  map[*ast.FieldExpr]*types.Field{},
			Modules: map[string]*Module{},
		},
	}
	names := make([]string, 0, len(modules))
	for n := range modules {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		c.collect(n, modules[n])
	}
	for _, n := range names {
		c.resolveModule(c.info.Modules[n])
	}
	for _, f := range c.info.Funcs {
		c.body(f)
	}
	if len(c.errs) == 0 {
		c.checkCallGraph()
		c.checkLayout()
	}
	return c.info, c.errs
}

func (c *checker) errorf(pos token.Pos, format string, args ...any) {
	c.errs = append(c.errs, &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

// ===== スコープ =====

func (c *checker) pushScope() { c.scopes = append(c.scopes, map[string]*Object{}) }
func (c *checker) popScope()  { c.scopes = c.scopes[:len(c.scopes)-1] }

// declareLocal は現在のスコープに名前を追加する。
func (c *checker) declareLocal(obj *Object) {
	top := c.scopes[len(c.scopes)-1]
	if prev, ok := top[obj.Name]; ok {
		c.errorf(obj.Pos, "%s は %s で既に宣言されています", obj.Name, prev.Pos)
		return
	}
	top[obj.Name] = obj
}

// lookup は名前を、ローカル(内側から) → モジュール → 組み込み の順に探す。
func (c *checker) lookup(name string) *Object {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if o, ok := c.scopes[i][name]; ok {
			return o
		}
	}
	if c.mod != nil {
		if o, ok := c.mod.Scope[name]; ok {
			return o
		}
	}
	return Universe[name]
}
