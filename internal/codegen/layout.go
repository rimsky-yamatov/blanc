// Package codegen は型検査済みのプログラムから 65816 のコードを生成し、ROM を組み立てる。
// 生成コードの約束事は docs/codegen.md にある。
package codegen

import (
	"fmt"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// 固定のメモリマップ(docs/codegen.md)。
const (
	zpFrameCounter = 0x00 // NMI ごとに +1
	zpScreenState  = 0x01 // 画面状態
	tempSlots      = 8    // 関数ごとの一時スロット数(2 バイト × tempSlots)
	zpUserBase     = 0x20
	zpUserEnd      = 0x100 // 排他
	wramBase       = 0x0100
	wramEnd        = 0x1F00 // 排他(以降はスタック)
	stackTop       = 0x1FFF
	wramFarBase    = 0x7E2000
	wramFarEnd     = 0x800000 // 排他
)

// PlaceKind はメモリのアドレッシングの種類。
type PlaceKind int

const (
	PlaceDP   PlaceKind = iota // ダイレクトページ($00:00nn)
	PlaceAbs                   // 16 ビット絶対アドレス(DBR = $00)
	PlaceLong                  // 24 ビットのロングアドレス
	PlaceROM                   // ROM 内のラベル(アドレスは配置の後に決まる)
)

// Place は変数が置かれる場所。
type Place struct {
	Kind PlaceKind
	Addr int    // PlaceDP / PlaceAbs / PlaceLong のアドレス
	Sym  string // PlaceROM のラベル名
}

// Layout は全変数の配置結果。
type Layout struct {
	Places map[*check.Object]*Place
	Temps  map[*check.FuncInfo]int // 関数ごとの一時スロットの先頭アドレス(下位 WRAM)

	ZPEnd   int // 使用済みの zp の終わり
	WRAMEnd int // 使用済みの下位 WRAM の終わり
	FarEnd  int // 使用済みの wram far の終わり
}

// Assign は変数と関数の静的領域にアドレスを割り当てる。
// zp は $20 から、下位 WRAM は $0100 から順に詰め、wram far は $7E:2000 から詰める。
// 非 rec 関数の引数とローカル変数は、グローバル変数の後ろに関数ごとの静的領域として置く。
func Assign(info *check.Info) (*Layout, error) {
	l := &Layout{
		Places:  map[*check.Object]*Place{},
		Temps:   map[*check.FuncInfo]int{},
		ZPEnd:   zpUserBase,
		WRAMEnd: wramBase,
		FarEnd:  wramFarBase,
	}
	for _, g := range info.Globals {
		switch g.Place {
		case ast.PlaceZP:
			l.Places[g] = &Place{Kind: PlaceDP, Addr: l.ZPEnd}
			l.ZPEnd += g.Type.Size()
		case ast.PlaceWRAM:
			l.Places[g] = &Place{Kind: PlaceAbs, Addr: l.WRAMEnd}
			l.WRAMEnd += g.Type.Size()
		case ast.PlaceWRAMFar:
			l.Places[g] = &Place{Kind: PlaceLong, Addr: l.FarEnd}
			l.FarEnd += g.Type.Size()
		case ast.PlaceROM:
			l.Places[g] = &Place{Kind: PlaceROM, Sym: romSym(g)}
		}
	}
	for _, f := range info.Funcs {
		if f.Rec {
			continue // rec 関数はスタックに置く(後の段階で対応)
		}
		for _, v := range append(append([]*check.Object{}, f.Params...), f.Locals...) {
			l.Places[v] = &Place{Kind: PlaceAbs, Addr: l.WRAMEnd}
			l.WRAMEnd += v.Type.Size()
		}
		// 式の途中結果を置く一時スロット。関数(と割り込みハンドラ)ごとに別の領域にして、
		// 呼び出した先の関数や、割り込みが一時スロットを壊さないようにする。
		l.Temps[f] = l.WRAMEnd
		l.WRAMEnd += tempSlots * 2
	}
	for _, m := range info.Modules {
		for _, o := range m.Scope {
			if o.Kind == check.ObjReg {
				l.Places[o] = &Place{Kind: PlaceAbs, Addr: o.Addr}
			}
		}
	}
	if l.ZPEnd > zpUserEnd {
		return nil, fmt.Errorf("zp 変数が %d バイトで、ダイレクトページに収まりません", l.ZPEnd-zpUserBase)
	}
	if l.WRAMEnd > wramEnd {
		return nil, fmt.Errorf("下位 WRAM の使用量が %d バイトで、%d バイトに収まりません", l.WRAMEnd-wramBase, wramEnd-wramBase)
	}
	if l.FarEnd > wramFarEnd {
		return nil, fmt.Errorf("wram far の使用量が上限を超えています")
	}
	return l, nil
}

// romSym は rom 変数のラベル名。
func romSym(o *check.Object) string { return "rom_" + o.Module + "_" + o.Name }

// scalar は、v0.1 のコード生成が A レジスタで扱える型の情報。
type scalar struct {
	size   int
	signed bool
}

// scalarOf は型が A で扱える型かどうかを返す。fx8_8・u24・far ポインタは後の段階で対応する。
func scalarOf(t types.Type) (scalar, bool) {
	switch t {
	case types.TU8, types.TBool:
		return scalar{1, false}, true
	case types.TI8:
		return scalar{1, true}, true
	case types.TU16:
		return scalar{2, false}, true
	case types.TI16:
		return scalar{2, true}, true
	}
	if p, ok := t.(*types.Pointer); ok && !p.Far {
		return scalar{2, false}, true
	}
	return scalar{}, false
}

// constOne は整数の定数 1(for ループの増分に使う)。
var constOne = &check.Value{I: 1}
