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

	// コンパイラの作業領域(zp $14〜$1B)。NMI / IRQ は入口で退避して出口で戻すので、
	// どの関数からも(割り込みの前後でも)壊されずに使える。
	zpPtr     = 0x14 // ポインタ参照の作業用(3 バイト:下位・上位・バンク)
	zpFarBank = 0x17 // far ポインタ・u24 の値のバンクバイト(下位 16 ビットは A)。2 バイト確保(STX で書けるように)
	zpTmp     = 0x19 // 2 バイトの作業用(rec 関数の一時値の受け渡しなど)
	zpTmp2    = 0x1B // 2 バイトの作業用
	zpSaveLo  = zpPtr
	zpSaveEnd = 0x1E // 割り込みで退避する範囲の終わり(排他)。$14〜$1D の 5 ワード
)

// PlaceKind はメモリのアドレッシングの種類。
type PlaceKind int

const (
	PlaceDP    PlaceKind = iota // ダイレクトページ($00:00nn)
	PlaceAbs                    // 16 ビット絶対アドレス(DBR = $00)
	PlaceLong                   // 24 ビットのロングアドレス
	PlaceROM                    // ROM 内のラベル(アドレスは配置の後に決まる)
	PlaceStack                  // rec 関数のスタックフレーム内(Addr はフレームの先頭からのずれ)
)

// Place は変数が置かれる場所。
type Place struct {
	Kind PlaceKind
	Addr int    // PlaceDP / PlaceAbs / PlaceLong のアドレス
	Sym  string // PlaceROM のラベル名
	Bank int    // PlaceROM を置くバンク(@bank、指定なしは 0)
}

// Layout は全変数の配置結果。
type Layout struct {
	Places map[*check.Object]*Place
	Temps  map[*check.FuncInfo]int // 関数ごとの一時スロットの先頭アドレス(下位 WRAM)
	Frames map[*check.FuncInfo]*Frame

	ZPEnd   int // 使用済みの zp の終わり
	WRAMEnd int // 使用済みの下位 WRAM の終わり
	FarEnd  int // 使用済みの wram far の終わり
}

// Frame は rec 関数のスタックフレーム。低い番地から、ローカル変数(Locals バイト)、
// 戻り番地(3 バイト)、引数(1 個 2 バイト、最後の引数が低い番地)の順に並ぶ。
type Frame struct {
	Locals     int // ローカル変数の領域(偶数バイト)
	Params     int // 引数の個数
	ParamBytes int // 引数の領域の合計バイト数(1 個が 2 バイト、far ポインタ・u24 は 4 バイト)
}

// frameSlot は rec 関数のスタック上の 1 変数の大きさ(偶数バイトに切り上げる)。
func frameSlot(t types.Type) int { return (t.Size() + 1) &^ 1 }

// Assign は変数と関数の静的領域にアドレスを割り当てる。
// zp は $20 から、下位 WRAM は $0100 から順に詰め、wram far は $7E:2000 から詰める。
// 非 rec 関数の引数とローカル変数は、グローバル変数の後ろに関数ごとの静的領域として置く。
func Assign(info *check.Info) (*Layout, error) {
	l := &Layout{
		Places:  map[*check.Object]*Place{},
		Temps:   map[*check.FuncInfo]int{},
		Frames:  map[*check.FuncInfo]*Frame{},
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
			bank := g.Bank
			if bank < 0 {
				bank = 0
			}
			l.Places[g] = &Place{Kind: PlaceROM, Sym: romSym(g), Bank: bank}
		}
	}
	for _, f := range info.Funcs {
		if f.Rec {
			// rec 関数の引数とローカル変数はスタックに置く(一時値もスタック)。
			fr := &Frame{Params: len(f.Params)}
			for _, v := range f.Locals {
				l.Places[v] = &Place{Kind: PlaceStack, Addr: fr.Locals}
				fr.Locals += frameSlot(v.Type)
			}
			// 引数は呼び出し側が順に積むので、最後の引数が戻り番地の直上(低い番地)にある
			off := fr.Locals + 3
			for j := len(f.Params) - 1; j >= 0; j-- {
				v := f.Params[j]
				l.Places[v] = &Place{Kind: PlaceStack, Addr: off}
				off += frameSlot(v.Type)
			}
			fr.ParamBytes = off - fr.Locals - 3
			if off > 250 {
				return nil, fmt.Errorf("%s の引数とローカル変数が大きすぎて、スタックフレームに収まりません(%d バイト)", f.DisplayName(), off)
			}
			l.Frames[f] = fr
			continue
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

// scalar は、コード生成が A レジスタで扱える型の情報。
// size が 3 の値(u24・far ポインタ)は、下位 16 ビットが A、バンクバイトが zpFarBank に入る。
type scalar struct {
	size   int
	signed bool
}

// wide は A を 16 ビットで扱う型(2 バイト以上)かどうか。
func (s scalar) wide() bool { return s.size >= 2 }

// scalarOf は型が A で扱える型かどうかを返す。
func scalarOf(t types.Type) (scalar, bool) {
	switch t {
	case types.TU8, types.TBool:
		return scalar{1, false}, true
	case types.TI8:
		return scalar{1, true}, true
	case types.TU16:
		return scalar{2, false}, true
	case types.TI16, types.TFx88:
		return scalar{2, true}, true
	case types.TU24:
		return scalar{3, false}, true
	}
	if p, ok := t.(*types.Pointer); ok {
		if p.Far {
			return scalar{3, false}, true
		}
		return scalar{2, false}, true
	}
	return scalar{}, false
}

// constOne は整数の定数 1(for ループの増分に使う)。
var constOne = &check.Value{I: 1}
