package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
)

// ===== 関数呼び出し =====

func containsCall(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.CallExpr:
		return true
	case *ast.UnaryExpr:
		return containsCall(e.X)
	case *ast.BinaryExpr:
		return containsCall(e.X) || containsCall(e.Y)
	case *ast.CastExpr:
		return containsCall(e.X)
	case *ast.IndexExpr:
		return containsCall(e.X) || containsCall(e.Index)
	case *ast.FieldExpr:
		return containsCall(e.X)
	}
	return false
}

func (g *gen) call(e *ast.CallExpr) {
	o := g.objOf(e.Fun)
	if o == nil {
		g.unsupported(e.P, "この関数の呼び出し")
		return
	}
	if o.Kind == check.ObjBuiltin {
		g.builtinCall(o, e)
		return
	}
	f := o.Func
	if f.Rec {
		g.callRec(e, f)
		return
	}
	g.storeArgs(e, f.Params)
	g.canon()
	g.emit("JSL", asm.LongLabel(fnLabel(f), 0))
	g.m16 = true // 戻ったときは常に正規状態。戻り値は A の下位(u8 なら下位バイト)、3 バイトならバンクは zpFarBank
}

// callRec は rec 関数の呼び出し。引数を順にスタックへ積み(1 個 2 バイト)、JSL のあと、
// 呼び出し側が引数を捨てる。戻り値は A に残る。
func (g *gen) callRec(e *ast.CallExpr, f *check.FuncInfo) {
	n := 0
	for i, a := range e.Args {
		sc, ok := scalarOf(f.Params[i].Type)
		if !ok {
			g.unsupported(a.Pos(), "rec 関数の型 %v の引数", f.Params[i].Type)
			return
		}
		g.expr(a)
		g.canon() // 8 ビットの値も 2 バイトのスロットに積む(上位バイトは使われない)
		if sc.size == 3 {
			// far ポインタ・u24 は 4 バイトのスロット:下位 16 ビットが低い番地、バンクがその上
			g.op("TAX")
			g.emit("LDA", asm.Dir(zpFarBank))
			g.op("PHA")
			g.op("TXA")
			g.pushed += 2
			n += 2
		}
		g.op("PHA")
		g.pushed += 2
		n += 2
	}
	g.canon()
	g.emit("JSL", asm.LongLabel(fnLabel(f), 0))
	g.m16 = true
	g.dropBytes(n)
	g.pushed -= n
}

// storeArgs は引数を評価して、呼び出し先の引数スロットに書き込む。
func (g *gen) storeArgs(e *ast.CallExpr, params []*check.Object) {
	nested := false
	for _, a := range e.Args {
		if containsCall(a) {
			nested = true
		}
	}
	type slot struct {
		t, hi temp // hi は 3 バイトの値のバンク
		p     *check.Object
		sc    scalar
	}
	var held []slot
	for i, a := range e.Args {
		sc, ok := scalarOf(params[i].Type)
		if !ok {
			g.unsupported(a.Pos(), "型 %v の引数", params[i].Type)
			return
		}
		wide := sc.wide()
		g.expr(a)
		g.setM(wide)
		if nested {
			// 引数の評価の途中で同じ関数が呼ばれて引数スロットを書き換えないよう、いったん退避する。
			h := slot{p: params[i], sc: sc}
			h.t = g.saveTemp(a.Pos())
			if sc.size == 3 {
				g.setM(false)
				g.emit("LDA", asm.Dir(zpFarBank))
				h.hi = g.saveTemp(a.Pos())
			}
			held = append(held, h)
		} else {
			g.storeAcc(&access{kind: accStatic, place: g.lay.Places[params[i]]}, sc)
		}
	}
	// 退避した値は、積んだ順の逆に取り出す(スロットへの書き込み順は関係ない)。
	for i := len(held) - 1; i >= 0; i-- {
		h := held[i]
		dst := g.lay.Places[h.p]
		if h.sc.size == 3 {
			g.popTempA(h.hi)
			g.setM(false)
			g.emit("STA", placeOperand(dst, 2))
		}
		g.popTempA(h.t)
		g.setM(h.sc.wide())
		g.emit("STA", placeOperand(dst, 0))
	}
}

// builtinCall は標準モジュールの関数と wait_vblank の呼び出しを生成する。
func (g *gen) builtinCall(o *check.Object, e *ast.CallExpr) {
	name := o.Name
	if o.Module != "" {
		name = o.Module + "." + o.Name
	}
	g.used[name] = true
	switch name {
	case "wait_vblank":
		g.rtCall(lblWaitVBlank)
	case "ppu.mode":
		g.rtCall(lblPPUMode) // 引数は定数 0 だけ(型検査が保証する)
	case "ppu.clear":
		g.rtCall(lblPPUClear)
	case "ppu.print":
		g.storeBuiltinArgs(e, []argSpec{{argByte, zpArgX}, {argByte, zpArgY}, {argFar, zpArgPtr}})
		g.rtCall(lblPPUPrint)
	case "dma.vram":
		g.storeBuiltinArgs(e, []argSpec{{argWord, zpArgX}, {argFar, zpArgPtr}, {argWord, zpArgLen}})
		g.rtCall(lblDMAVRAM)
	case "dma.cgram":
		g.storeBuiltinArgs(e, []argSpec{{argByte, zpArgX}, {argFar, zpArgPtr}, {argWord, zpArgLen}})
		g.rtCall(lblDMACGRAM)
	case "dma.oam":
		g.storeBuiltinArgs(e, []argSpec{{argFar, zpArgPtr}})
		g.rtCall(lblDMAOAM)
	case "ppu.screen_on":
		g.setM(false)
		g.emit("LDA", asm.I8(0x0F))
		g.emit("STA", asm.AbsAt(0x2100))
		g.emit("STZ", asm.Dir(zpScreenState))
	case "ppu.screen_off":
		g.setM(false)
		g.emit("LDA", asm.I8(0x8F))
		g.emit("STA", asm.AbsAt(0x2100))
		g.emit("LDA", asm.I8(0x80))
		g.emit("STA", asm.Dir(zpScreenState))
	case "joy.state":
		g.expr(e.Args[0])
		g.rtCall(lblJoyState)
	case "joy.held":
		g.joyHeld(e)
	default:
		g.unsupported(e.P, "%s(この標準モジュールの関数は次の段階で対応します)", name)
	}
}

// rtCall はランタイムルーチンを JSL で呼ぶ。戻ったときは正規状態。
func (g *gen) rtCall(label string) {
	g.canon()
	g.emit("JSL", asm.LongLabel(label, 0))
	g.m16 = true
}

// joyHeld は joy.held(port, button) = (joy.state(port) & button) == button。
func (g *gen) joyHeld(e *ast.CallExpr) {
	g.used["joy.state"] = true // joy.state のランタイムを使う
	g.expr(e.Args[1])          // ボタンのビット(u16)
	g.setM(true)
	tmp := g.saveTemp(e.P)
	g.expr(e.Args[0]) // ポート番号(u8)
	g.rtCall(lblJoyState)
	g.setM(true)
	mask := g.takeTemp(tmp)
	g.emit("AND", mask)
	g.emit("CMP", mask)
	pressed, end := g.label("held"), g.label("hend")
	g.jcc("BEQ", pressed)
	g.setM(false)
	g.emit("LDA", asm.I8(0))
	g.jmp(end)
	g.place(pressed)
	g.setM(false)
	g.emit("LDA", asm.I8(1))
	g.place(end)
}

// 標準モジュールの関数に渡す引数の種類。
type argKind int

const (
	argByte argKind = iota // u8
	argWord                // u16
	argFar                 // far ポインタ(静的な参照)
)

type argSpec struct {
	kind argKind
	zp   int // 書き込み先の zp アドレス
}

// storeBuiltinArgs はランタイムルーチンに渡す引数を、zp の所定の場所に書き込む。
func (g *gen) storeBuiltinArgs(e *ast.CallExpr, specs []argSpec) {
	nested := false
	for i, a := range e.Args {
		if specs[i].kind != argFar && containsCall(a) {
			nested = true
		}
	}
	type held struct {
		t    temp
		spec argSpec
	}
	var hs []held
	for i, a := range e.Args {
		spec := specs[i]
		if spec.kind == argFar {
			continue // 後でまとめて
		}
		g.expr(a)
		g.setM(spec.kind == argWord)
		if nested {
			// 引数の評価の途中でほかの呼び出しが同じ zp を書き換えないよう、いったん退避する。
			hs = append(hs, held{g.saveTemp(a.Pos()), spec})
		} else {
			g.emit("STA", asm.Dir(spec.zp))
		}
	}
	for i := len(hs) - 1; i >= 0; i-- {
		g.popTempA(hs[i].t)
		g.setM(hs[i].spec.kind == argWord)
		g.emit("STA", asm.Dir(hs[i].spec.zp))
	}
	for i, a := range e.Args {
		if specs[i].kind != argFar {
			continue
		}
		if ref, ok := g.farRefOf(a); ok {
			g.storeFar(ref, specs[i].zp) // 静的な参照は、A を使わずに書ける
			continue
		}
		g.expr(a) // 一般の far ポインタ:A とバンク(zpFarBank)
		g.setM(true)
		g.emit("STA", asm.Dir(specs[i].zp))
		g.setM(false)
		g.emit("LDA", asm.Dir(zpFarBank))
		g.emit("STA", asm.Dir(specs[i].zp+2))
	}
}
