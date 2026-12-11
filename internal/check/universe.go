package check

import (
	"fmt"
	"math"

	"github.com/rimsky-yamatov/blanc/internal/types"
)

// Value は定数の値。整数は I、小数(fx8_8 と型なし小数)は F に入る。
type Value struct {
	Fixed bool
	I     int64
	F     float64
}

func intVal(i int64) *Value     { return &Value{I: i} }
func fixedVal(f float64) *Value { return &Value{Fixed: true, F: f} }

func (v *Value) String() string {
	if v.Fixed {
		return fmt.Sprintf("%g", v.F)
	}
	return fmt.Sprint(v.I)
}

// AsFloat は値を小数として返す。
func (v *Value) AsFloat() float64 {
	if v.Fixed {
		return v.F
	}
	return float64(v.I)
}

// FxRaw は fx8_8 の 16 ビット表現(符号付き 8.8 を 256 倍して丸めた値)を返す。
func (v *Value) FxRaw() int64 { return int64(math.Round(v.AsFloat() * 256)) }

// fitsFx は値が fx8_8(-128.0〜127.99609375)に収まるかどうか。
func fitsFx(v *Value) bool {
	raw := v.FxRaw()
	return raw >= -0x8000 && raw <= 0x7FFF
}

// 共有ハードウェア資源の名前。
const (
	// resVRAM は VRAM・CGRAM・OAM のアドレスレジスタと DMA チャンネル 0。
	resVRAM = "VRAM・CGRAM・OAM へのアクセス(ppu.mode / ppu.print / ppu.clear / dma.*)"
)

// Universe はどのモジュールからでも使える組み込みの名前。
var Universe = map[string]*Object{
	"wait_vblank": waitVBlank(),
}

func waitVBlank() *Object {
	o := builtin("", "wait_vblank", nil)
	o.Shared = pseudoWait
	return o
}

func builtin(mod, name string, result types.Type, params ...types.Type) *Object {
	return &Object{
		Kind:     ObjBuiltin,
		Name:     name,
		Module:   mod,
		Type:     &types.Func{Params: params, Result: result},
		Bank:     -1,
		resolved: true,
	}
}

// shared は共有資源を使う組み込み関数にする。
func shared(res string, o *Object) *Object {
	o.Shared = res
	return o
}

func builtinConst(mod, name string, t types.Type, v int64) *Object {
	return &Object{Kind: ObjConst, Name: name, Module: mod, Type: t, Value: intVal(v), Bank: -1, resolved: true}
}

var farU8 = &types.Pointer{Far: true, Elem: types.TU8}

// StdModules は標準モジュールの公開メンバー(docs/stdlib.md)。
var StdModules = map[string]map[string]*Object{
	"ppu": {
		"mode":       shared(resVRAM, builtin("ppu", "mode", nil, types.TU8)),
		"print":      shared(resVRAM, builtin("ppu", "print", nil, types.TU8, types.TU8, farU8)),
		"clear":      shared(resVRAM, builtin("ppu", "clear", nil)),
		"screen_on":  builtin("ppu", "screen_on", nil),
		"screen_off": builtin("ppu", "screen_off", nil),
	},
	"dma": {
		"vram":  shared(resVRAM, builtin("dma", "vram", nil, types.TU16, farU8, types.TU16)),
		"cgram": shared(resVRAM, builtin("dma", "cgram", nil, types.TU8, farU8, types.TU16)),
		"oam":   shared(resVRAM, builtin("dma", "oam", nil, farU8)),
	},
	"joy": {
		"held":  builtin("joy", "held", types.TBool, types.TU8, types.TU16),
		"state": builtin("joy", "state", types.TU16, types.TU8),
		// ボタンのビット(JOY1L/JOY1H を 16 ビットで読んだときの並び)
		"B":      builtinConst("joy", "B", types.TU16, 0x8000),
		"Y":      builtinConst("joy", "Y", types.TU16, 0x4000),
		"SELECT": builtinConst("joy", "SELECT", types.TU16, 0x2000),
		"START":  builtinConst("joy", "START", types.TU16, 0x1000),
		"UP":     builtinConst("joy", "UP", types.TU16, 0x0800),
		"DOWN":   builtinConst("joy", "DOWN", types.TU16, 0x0400),
		"LEFT":   builtinConst("joy", "LEFT", types.TU16, 0x0200),
		"RIGHT":  builtinConst("joy", "RIGHT", types.TU16, 0x0100),
		"A":      builtinConst("joy", "A", types.TU16, 0x0080),
		"X":      builtinConst("joy", "X", types.TU16, 0x0040),
		"L":      builtinConst("joy", "L", types.TU16, 0x0020),
		"R":      builtinConst("joy", "R", types.TU16, 0x0010),
	},
}
