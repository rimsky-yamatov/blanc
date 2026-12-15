package codegen

import (
	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/stdlib"
)

// ランタイムルーチンの引数に使う zp(docs/codegen.md)。PPU・DMA は main と割り込みの
// 片方だけから使える(型検査が保証する)ので、全体で共有してよい。
const (
	zpArgX   = 0x0A // ppu.print の x
	zpArgY   = 0x0B // ppu.print の y
	zpArgPtr = 0x0C // far ポインタ(下位・上位・バンクの 3 バイト)
	zpArgLen = 0x0F // dma の転送バイト数(2 バイト。$10 まで)
	zpWork   = 0x12 // ルーチン内の作業用(2 バイト)
)

// 出力するランタイムルーチンのラベル。
const (
	lblWaitVBlank = "rt_wait_vblank"
	lblVRAMReady  = "rt_vram_ready"
	lblPPUMode    = "rt_ppu_mode"
	lblPPUPrint   = "rt_ppu_print"
	lblPPUClear   = "rt_ppu_clear"
	lblDMAVRAM    = "rt_dma_vram"
	lblDMACGRAM   = "rt_dma_cgram"
	lblDMAOAM     = "rt_dma_oam"
	lblJoyState   = "rt_joy_state"
	lblFont       = "rt_font"
	lblSpace      = "rt_space"
	lblMul16      = "rt_mul16"
	lblUDiv16     = "rt_udiv16"
	lblUDivCore   = "rt_udiv16_core"
	lblSDiv16     = "rt_sdiv16"
	lblShl16      = "rt_shl16"
	lblShr16      = "rt_shr16"
	lblSar16      = "rt_sar16"
	lblShl24      = "rt_shl24"
	lblShr24      = "rt_shr24"
	lblMul24      = "rt_mul24"
	lblUDiv24     = "rt_udiv24"
)

func (g *gen) rtLabel(name string) { g.a.Label(name); g.m16 = true }

// runtime は、使われた標準機能のランタイムルーチンを出力する。
// どのルーチンも JSL で呼ばれ、入口と出口で M・X は 16 ビット(正規状態)。
func (g *gen) runtime() {
	g.runtimeWaitVBlank()
	if g.used["ppu.mode"] {
		g.runtimePPUMode()
	}
	if g.used["ppu.print"] || g.used["ppu.clear"] || g.usesDMA() {
		g.runtimeVRAMReady()
	}
	if g.used["dma.vram"] {
		g.runtimeDMA(lblDMAVRAM, "vram")
	}
	if g.used["dma.cgram"] {
		g.runtimeDMA(lblDMACGRAM, "cgram")
	}
	if g.used["dma.oam"] {
		g.runtimeDMA(lblDMAOAM, "oam")
	}
	if g.used["ppu.print"] {
		g.runtimePPUPrint()
	}
	if g.used["ppu.clear"] {
		g.runtimePPUClear()
	}
	if g.used["joy.state"] {
		g.runtimeJoyState()
	}
	if g.used["mul16"] {
		g.runtimeMul16()
	}
	if g.used["udiv16"] || g.used["sdiv16"] {
		g.runtimeUDiv16()
	}
	if g.used["sdiv16"] {
		g.runtimeSDiv16()
	}
	if g.used["shl16"] {
		g.runtimeShift(lblShl16, "shl", "ASL")
	}
	if g.used["shr16"] {
		g.runtimeShift(lblShr16, "shr", "LSR")
	}
	if g.used["sar16"] {
		g.runtimeSar16()
	}
	if g.used["shl24"] || g.used["shr24"] {
		g.runtimeShift24()
	}
	if g.used["mul24"] {
		g.runtimeMul24()
	}
	if g.used["udiv24"] {
		g.runtimeUDiv24()
	}
	// DMA の転送元に使う 0 のバイト
	g.a.Label(".zero")
	g.a.Byte(0)
}

// runtimeData はランタイムが使う ROM 上のデータ(フォントなど)を出力する。
func (g *gen) runtimeData() {
	if g.used["ppu.mode"] {
		g.a.Label(lblFont)
		g.a.Byte(stdlib.Font2BPP()...)
	}
	if g.used["ppu.clear"] {
		g.a.Label(lblSpace)
		g.a.Byte(0x20)
	}
}

// wait_vblank:フレームカウンタが変わるまで待つ。
// WAI は使わない(LDA と WAI の間で NMI が入ると 1 フレーム余計に待ってしまうため)。
func (g *gen) runtimeWaitVBlank() {
	g.rtLabel(lblWaitVBlank)
	g.setM(false)
	g.emit("LDA", asm.Dir(zpFrameCounter))
	g.a.Label(".wv")
	g.emit("CMP", asm.Dir(zpFrameCounter))
	g.emit("BEQ", asm.Branch(".wv"))
	g.canon()
	g.emit("RTL", asm.None)
}

// rt_vram_ready(JSR で呼ぶ):VRAM・OAM・CGRAM に書ける状態になるまで待つ。
// 強制ブランク中なら待たない。画面表示中なら VBlank が始まるまで待つ。
func (g *gen) runtimeVRAMReady() {
	g.rtLabel(lblVRAMReady)
	g.setM(false)
	g.emit("LDA", asm.Dir(zpScreenState))
	g.emit("BMI", asm.Branch(".vr_ok")) // bit 7 = 強制ブランク中
	g.a.Label(".vr_wait")
	g.emit("LDA", asm.AbsAt(0x4212)) // HVBJOY:bit 7 = VBlank 中
	g.emit("BPL", asm.Branch(".vr_wait"))
	g.a.Label(".vr_ok")
	g.canon()
	g.emit("RTS", asm.None)
}

// ppu.mode(0):テキスト表示の準備。終わっても強制ブランクのまま。
func (g *gen) runtimePPUMode() {
	g.rtLabel(lblPPUMode)
	g.setM(false)
	g.emit("LDA", asm.I8(0x8F)) // 強制ブランク
	g.emit("STA", asm.AbsAt(0x2100))
	g.emit("LDA", asm.I8(0x80))
	g.emit("STA", asm.Dir(zpScreenState))
	g.emit("STZ", asm.AbsAt(0x2105)) // BGMODE = 0
	g.emit("LDA", asm.I8(0x04))
	g.emit("STA", asm.AbsAt(0x2107)) // BG1 のタイルマップ = VRAM ワード $0400、32x32
	g.emit("STZ", asm.AbsAt(0x210B)) // BG1 のキャラクタ = VRAM ワード $0000
	g.emit("LDA", asm.I8(0x01))
	g.emit("STA", asm.AbsAt(0x212C)) // メイン画面に BG1 だけ

	// フォントを VRAM ワード $0000 から転送する(DMA、2 バイトずつ $2118 / $2119 へ)
	g.emit("LDA", asm.I8(0x80))
	g.emit("STA", asm.AbsAt(0x2115)) // VMAIN:$2119 への書き込みでアドレスを進める
	g.setM(true)
	g.emit("LDA", asm.I16(0))
	g.emit("STA", asm.AbsAt(0x2116))
	g.setM(false)
	g.emit("LDA", asm.I8(0x01)) // モード 1(2 レジスタ)、A → B
	g.emit("STA", asm.AbsAt(0x4300))
	g.emit("LDA", asm.I8(0x18)) // B バスの $2118
	g.emit("STA", asm.AbsAt(0x4301))
	g.emit("LDA", asm.Imm8Low(lblFont, 0))
	g.emit("STA", asm.AbsAt(0x4302))
	g.emit("LDA", asm.Imm8High(lblFont, 0))
	g.emit("STA", asm.AbsAt(0x4303))
	g.emit("STZ", asm.AbsAt(0x4304)) // バンク 0
	g.setM(true)
	g.emit("LDA", asm.I16(stdlib.FontTiles*stdlib.FontTileBytes))
	g.emit("STA", asm.AbsAt(0x4305))
	g.setM(false)
	g.emit("LDA", asm.I8(0x01))
	g.emit("STA", asm.AbsAt(0x420B))

	// パレット:色 0 = 黒、色 1〜3 = 白
	g.emit("STZ", asm.AbsAt(0x2121))
	g.emit("STZ", asm.AbsAt(0x2122))
	g.emit("STZ", asm.AbsAt(0x2122))
	for i := 0; i < 3; i++ {
		g.emit("LDA", asm.I8(0xFF))
		g.emit("STA", asm.AbsAt(0x2122))
		g.emit("LDA", asm.I8(0x7F))
		g.emit("STA", asm.AbsAt(0x2122))
	}

	// タイルマップを空白(タイル $20、属性 0)で埋める
	g.setM(true)
	g.emit("LDA", asm.I16(0x0400))
	g.emit("STA", asm.AbsAt(0x2116))
	g.emit("LDA", asm.I16(0x0020))
	g.emit("LDX", asm.I16(0x0400))
	g.a.Label(".pm_clear")
	g.emit("STA", asm.AbsAt(0x2118)) // 16 ビットで書くと $2118 と $2119 に 1 ワード
	g.op("DEX")
	g.emit("BNE", asm.Branch(".pm_clear"))
	g.canon()
	g.emit("RTL", asm.None)
}

// ppu.print(x, y, s):引数は zp の zpArgX / zpArgY / zpArgPtr。
func (g *gen) runtimePPUPrint() {
	g.rtLabel(lblPPUPrint)
	g.emit("JSR", asm.AbsLabel(lblVRAMReady, 0))
	g.m16 = true
	// VRAM ワードアドレス = $0400 + (y & 31) * 32 + (x & 31)
	g.emit("LDA", asm.Dir(zpArgY))
	g.emit("AND", asm.I16(0x001F))
	for i := 0; i < 5; i++ {
		g.emit("ASL", asm.A)
	}
	g.emit("STA", asm.Dir(zpWork))
	g.emit("LDA", asm.Dir(zpArgX))
	g.emit("AND", asm.I16(0x001F))
	g.op("CLC")
	g.emit("ADC", asm.Dir(zpWork))
	g.emit("ADC", asm.I16(0x0400))
	g.emit("STA", asm.AbsAt(0x2116))
	g.emit("STA", asm.Dir(zpWork))
	// 書ける文字数 = タイルマップの終わり($0800) - 開始アドレス(はみ出して VRAM を壊さないため)
	g.emit("LDA", asm.I16(0x0800))
	g.op("SEC")
	g.emit("SBC", asm.Dir(zpWork))
	g.emit("STA", asm.Dir(zpWork))

	g.setM(false)
	g.emit("STZ", asm.AbsAt(0x2115)) // VMAIN:$2118 への書き込みでアドレスを進める(下位バイトだけ書く)
	g.emit("LDY", asm.I16(0))
	g.a.Label(".pp_loop")
	g.emit("LDA", asm.DirIndLY(zpArgPtr))
	g.emit("BEQ", asm.Branch(".pp_done"))
	g.emit("CMP", asm.I8(0x20))
	g.emit("BCC", asm.Branch(".pp_space")) // 制御文字は空白にする
	g.emit("CMP", asm.I8(0x7F))
	g.emit("BCC", asm.Branch(".pp_out"))
	g.a.Label(".pp_space")
	g.emit("LDA", asm.I8(0x20))
	g.a.Label(".pp_out")
	g.emit("STA", asm.AbsAt(0x2118))
	g.op("INY")
	g.emit("CPY", asm.Dir(zpWork))
	g.emit("BNE", asm.Branch(".pp_loop"))
	g.a.Label(".pp_done")
	g.emit("LDA", asm.I8(0x80))
	g.emit("STA", asm.AbsAt(0x2115)) // 既定の VMAIN に戻す
	g.canon()
	g.emit("RTL", asm.None)
}

// ppu.clear():タイルマップを空白で埋める(DMA の固定転送元で下位バイトだけ書く)。
func (g *gen) runtimePPUClear() {
	g.rtLabel(lblPPUClear)
	g.emit("JSR", asm.AbsLabel(lblVRAMReady, 0))
	g.m16 = true
	g.setM(false)
	g.emit("STZ", asm.AbsAt(0x2115)) // 下位バイトの書き込みでアドレスを進める
	g.setM(true)
	g.emit("LDA", asm.I16(0x0400))
	g.emit("STA", asm.AbsAt(0x2116))
	g.setM(false)
	g.emit("LDA", asm.I8(0x08)) // 固定の転送元、モード 0
	g.emit("STA", asm.AbsAt(0x4300))
	g.emit("LDA", asm.I8(0x18))
	g.emit("STA", asm.AbsAt(0x4301))
	g.emit("LDA", asm.Imm8Low(lblSpace, 0))
	g.emit("STA", asm.AbsAt(0x4302))
	g.emit("LDA", asm.Imm8High(lblSpace, 0))
	g.emit("STA", asm.AbsAt(0x4303))
	g.emit("STZ", asm.AbsAt(0x4304))
	g.setM(true)
	g.emit("LDA", asm.I16(0x0400)) // 1024 バイト
	g.emit("STA", asm.AbsAt(0x4305))
	g.setM(false)
	g.emit("LDA", asm.I8(0x01))
	g.emit("STA", asm.AbsAt(0x420B))
	g.emit("LDA", asm.I8(0x80))
	g.emit("STA", asm.AbsAt(0x2115))
	g.canon()
	g.emit("RTL", asm.None)
}

// joy.state(port):A の下位バイトがポート番号。自動読み取りの最中なら終わるまで待つ。
func (g *gen) runtimeJoyState() {
	g.rtLabel(lblJoyState)
	g.emit("AND", asm.I16(0x0001))
	g.emit("ASL", asm.A)
	g.op("TAX")
	g.setM(false)
	g.a.Label(".js_wait")
	g.emit("LDA", asm.AbsAt(0x4212))
	g.emit("AND", asm.I8(0x01)) // bit 0 = 自動読み取り中
	g.emit("BNE", asm.Branch(".js_wait"))
	g.canon()
	g.emit("LDA", asm.AbsXAt(0x4218))
	g.emit("RTL", asm.None)
}

// ===== 算術のランタイム =====
//
// どのルーチンも JSL で呼ばれ、入口と出口で M・X は 16 ビット。レジスタとスタックだけを使い
// (zp を使わない)、割り込みから呼ばれても、割り込まれた側の途中の計算を壊さない。

// rt_mul16:A × X の下位 16 ビットを A に返す(符号付きでも同じ)。X・Y を壊す。
// X(乗数)の 1 のビットだけ、A(被乗数)を左へ送りながら足していく。
func (g *gen) runtimeMul16() {
	g.rtLabel(lblMul16)
	g.op("PHA")               // 被乗数 @ 3,S(下の PEA のあと)
	g.emit("PEA", asm.I16(0)) // 積 @ 1,S
	g.a.Label(".mul_l")
	g.emit("CPX", asm.I16(0))
	g.emit("BEQ", asm.Branch(".mul_d"))
	g.op("TXA")
	g.emit("LSR", asm.A)
	g.op("TAX")
	g.emit("BCC", asm.Branch(".mul_s"))
	g.emit("LDA", asm.StackRel(3))
	g.op("CLC")
	g.emit("ADC", asm.StackRel(1))
	g.emit("STA", asm.StackRel(1))
	g.a.Label(".mul_s")
	g.emit("LDA", asm.StackRel(3))
	g.emit("ASL", asm.A)
	g.emit("STA", asm.StackRel(3))
	g.emit("BRA", asm.Branch(".mul_l"))
	g.a.Label(".mul_d")
	g.op("PLA")
	g.op("PLX")
	g.emit("RTL", asm.None)
}

// rt_udiv16:符号なしの A ÷ X。商を A、剰余を X に返す。Y を壊す。
// 0 で割ると、商は 0xFFFF、剰余は被除数になる。
// 本体(rt_udiv16_core)は JSR で呼べる形にして、符号付きの除算と共有する。
func (g *gen) runtimeUDiv16() {
	g.rtLabel(lblUDiv16)
	g.emit("JSR", asm.AbsLabel(lblUDivCore, 0))
	g.emit("RTL", asm.None)

	g.rtLabel(lblUDivCore)
	g.op("PHX")               // 除数 @ 3,S(ループの中で、被除数のあとに積む PHA のぶんずれる)
	g.emit("LDY", asm.I16(0)) // Y = 剰余
	g.emit("LDX", asm.I16(16))
	g.a.Label(".ud_l")
	g.emit("ASL", asm.A) // 被除数(商)を 1 ビット送り出して、C に最上位ビット
	g.op("PHA")
	g.op("TYA")
	g.emit("ROL", asm.A) // 剰余 = 剰余 × 2 + C。繰り上がりが出たら 17 ビット目があるので必ず引く
	g.emit("BCS", asm.Branch(".ud_sub"))
	g.emit("CMP", asm.StackRel(3))
	g.emit("BCC", asm.Branch(".ud_keep"))
	g.a.Label(".ud_sub")
	g.emit("SBC", asm.StackRel(3)) // ここでは C = 1
	g.op("TAY")
	g.op("PLA")
	g.emit("INC", asm.A) // 商のビットを立てる
	g.emit("BRA", asm.Branch(".ud_nx"))
	g.a.Label(".ud_keep")
	g.op("TAY")
	g.op("PLA")
	g.a.Label(".ud_nx")
	g.op("DEX")
	g.emit("BNE", asm.Branch(".ud_l"))
	g.op("PLX") // 除数を捨てる
	g.op("TYX") // X = 剰余
	g.emit("RTS", asm.None)
}

// rt_sdiv16:符号付きの A ÷ X。商(0 に向かって丸める)を A、剰余(被除数と同じ符号)を X に返す。
func (g *gen) runtimeSDiv16() {
	g.rtLabel(lblSDiv16)
	g.op("PHA") // 被除数 a
	g.op("PHX") // 除数 b。ここまでで b @ 1,S、a @ 3,S
	g.emit("CMP", asm.I16(0))
	g.emit("BPL", asm.Branch(".sd_a"))
	g.emit("EOR", asm.I16(0xFFFF))
	g.emit("INC", asm.A)
	g.a.Label(".sd_a")
	g.op("PHA") // |a|
	g.op("TXA")
	g.emit("BPL", asm.Branch(".sd_b"))
	g.emit("EOR", asm.I16(0xFFFF))
	g.emit("INC", asm.A)
	g.a.Label(".sd_b")
	g.op("TAX") // X = |b|
	g.op("PLA") // A = |a|
	g.emit("JSR", asm.AbsLabel(lblUDivCore, 0))
	g.op("PHX") // 剰余
	g.op("PHA") // 商。ここまでで 商 @ 1、剰余 @ 3、b @ 5、a @ 7
	g.emit("LDA", asm.StackRel(7))
	g.emit("EOR", asm.StackRel(5))
	g.emit("BPL", asm.Branch(".sd_q"))
	g.emit("LDA", asm.StackRel(1))
	g.emit("EOR", asm.I16(0xFFFF))
	g.emit("INC", asm.A)
	g.emit("STA", asm.StackRel(1))
	g.a.Label(".sd_q")
	g.emit("LDA", asm.StackRel(7))
	g.emit("BPL", asm.Branch(".sd_r"))
	g.emit("LDA", asm.StackRel(3))
	g.emit("EOR", asm.I16(0xFFFF))
	g.emit("INC", asm.A)
	g.emit("STA", asm.StackRel(3))
	g.a.Label(".sd_r")
	g.op("PLA")
	g.op("PLX")
	g.op("TAY")
	g.op("PLA") // b を捨てる
	g.op("PLA") // a を捨てる
	g.op("TYA")
	g.emit("RTL", asm.None)
}

// rt_shl16 / rt_shr16:A を X ビット、左 / 右(論理)へシフトする。16 以上なら 0。
func (g *gen) runtimeShift(label, prefix, mn string) {
	g.rtLabel(label)
	g.emit("CPX", asm.I16(0))
	g.emit("BEQ", asm.Branch("."+prefix+"_d"))
	g.emit("CPX", asm.I16(16))
	g.emit("BCS", asm.Branch("."+prefix+"_z"))
	g.a.Label("." + prefix + "_l")
	g.emit(mn, asm.A)
	g.op("DEX")
	g.emit("BNE", asm.Branch("."+prefix+"_l"))
	g.a.Label("." + prefix + "_d")
	g.emit("RTL", asm.None)
	g.a.Label("." + prefix + "_z")
	g.emit("LDA", asm.I16(0))
	g.emit("RTL", asm.None)
}

// rt_sar16:A を X ビット、算術右シフトする。16 以上は 15 と同じ(符号ビットで埋まる)。
func (g *gen) runtimeSar16() {
	g.rtLabel(lblSar16)
	g.emit("CPX", asm.I16(0))
	g.emit("BEQ", asm.Branch(".sar_d"))
	g.emit("CPX", asm.I16(16))
	g.emit("BCC", asm.Branch(".sar_l"))
	g.emit("LDX", asm.I16(15))
	g.a.Label(".sar_l")
	g.emit("CMP", asm.I16(0x8000)) // 符号ビットを C に入れて、ROR で送り込む
	g.emit("ROR", asm.A)
	g.op("DEX")
	g.emit("BNE", asm.Branch(".sar_l"))
	g.a.Label(".sar_d")
	g.emit("RTL", asm.None)
}

func (g *gen) usesDMA() bool {
	return g.used["dma.vram"] || g.used["dma.cgram"] || g.used["dma.oam"]
}

// runtimeDMA は dma.vram / dma.cgram / dma.oam。DMA チャンネル 0 で、元データ(zpArgPtr、far)から
// 転送先へ書く。引数は zp:
//
//	vram:  zpArgX/Y = ワードアドレス、zpArgLen = バイト数
//	cgram: zpArgX = 色番号、zpArgLen = バイト数
//	oam:   (なし。544 バイト)
//
// 画面表示中で VBlank でもないときは、VBlank を待ってから転送する。長さ 0 なら何もしない。
func (g *gen) runtimeDMA(label, kind string) {
	g.rtLabel(label)
	g.emit("JSR", asm.AbsLabel(lblVRAMReady, 0))
	g.m16 = true
	done := ".dma_" + kind + "_end"
	if kind != "oam" {
		g.emit("LDA", asm.Dir(zpArgLen))
		g.emit("BEQ", asm.Branch(done))
	}
	g.setM(false)
	var dmap, bbad int
	switch kind {
	case "vram":
		g.emit("LDA", asm.I8(0x80))
		g.emit("STA", asm.AbsAt(0x2115)) // $2119 への書き込みでアドレスを進める
		g.setM(true)
		g.emit("LDA", asm.Dir(zpArgX))
		g.emit("STA", asm.AbsAt(0x2116))
		dmap, bbad = 0x01, 0x18 // 2 レジスタ($2118 / $2119)に交互に書く
	case "cgram":
		g.emit("LDA", asm.Dir(zpArgX))
		g.emit("STA", asm.AbsAt(0x2121))
		dmap, bbad = 0x00, 0x22
	case "oam":
		g.emit("STZ", asm.AbsAt(0x2102))
		g.emit("STZ", asm.AbsAt(0x2103))
		dmap, bbad = 0x00, 0x04
	}
	g.setM(false)
	g.emit("LDA", asm.I8(dmap))
	g.emit("STA", asm.AbsAt(0x4300))
	g.emit("LDA", asm.I8(bbad))
	g.emit("STA", asm.AbsAt(0x4301))
	g.emit("LDA", asm.Dir(zpArgPtr+2))
	g.emit("STA", asm.AbsAt(0x4304))
	g.setM(true)
	g.emit("LDA", asm.Dir(zpArgPtr))
	g.emit("STA", asm.AbsAt(0x4302))
	if kind == "oam" {
		g.emit("LDA", asm.I16(544))
	} else {
		g.emit("LDA", asm.Dir(zpArgLen))
	}
	g.emit("STA", asm.AbsAt(0x4305))
	g.setM(false)
	g.emit("LDA", asm.I8(0x01))
	g.emit("STA", asm.AbsAt(0x420B))
	g.canon()
	g.a.Label(done)
	g.emit("RTL", asm.None)
}

// ===== 3 バイトの値のランタイム =====
//
// 値は A(下位 16 ビット)+ zpFarBank(バンク)。割り込みはこの領域を退避するので、zpFarBank を使ってよい。

// rt_shl24 / rt_shr24:X ビットのシフト(24 以上なら 0)。
func (g *gen) runtimeShift24() {
	for _, r := range []struct {
		label, p string
		left     bool
	}{{lblShl24, "shl24", true}, {lblShr24, "shr24", false}} {
		if !g.used[r.p] {
			continue
		}
		g.rtLabel(r.label)
		g.emit("CPX", asm.I16(0))
		g.emit("BEQ", asm.Branch("."+r.p+"_d"))
		g.emit("CPX", asm.I16(24))
		g.emit("BCS", asm.Branch("."+r.p+"_z"))
		g.a.Label("." + r.p + "_l")
		if r.left {
			g.emit("ASL", asm.A)
			g.emit("ROL", asm.Dir(zpFarBank))
		} else {
			g.setM(false)
			g.emit("LSR", asm.Dir(zpFarBank))
			g.setM(true)
			g.emit("ROR", asm.A)
		}
		g.op("DEX")
		g.emit("BNE", asm.Branch("."+r.p+"_l"))
		g.a.Label("." + r.p + "_d")
		g.emit("RTL", asm.None)
		g.a.Label("." + r.p + "_z")
		g.emit("LDA", asm.I16(0))
		g.emit("STZ", asm.Dir(zpFarBank))
		g.emit("RTL", asm.None)
	}
}

// rt_mul24:(A + zpFarBank)× (X + Y)の下位 24 ビットを A + zpFarBank に返す。X・Y を壊す。
// スタックに 16 ビットの語を 6 つ置く(積 1・3、被乗数 5・7、乗数 9・11。いずれもバンクの語は下位 8 ビットだけ有効)。
func (g *gen) runtimeMul24() {
	g.rtLabel(lblMul24)
	g.op("PHY") // 乗数のバンク @ 11
	g.op("PHX") // 乗数の下位 @ 9
	g.emit("LDX", asm.Dir(zpFarBank))
	g.op("PHX")               // 被乗数のバンク @ 7
	g.op("PHA")               // 被乗数の下位 @ 5
	g.emit("PEA", asm.I16(0)) // 積のバンク @ 3
	g.emit("PEA", asm.I16(0)) // 積の下位 @ 1
	g.emit("LDX", asm.I16(24))
	g.a.Label(".m24_l")
	g.emit("LDA", asm.StackRel(11)) // 乗数を右へ 1 ビット。C = 最下位ビット
	g.emit("AND", asm.I16(0x00FF))
	g.emit("LSR", asm.A)
	g.emit("STA", asm.StackRel(11))
	g.emit("LDA", asm.StackRel(9))
	g.emit("ROR", asm.A)
	g.emit("STA", asm.StackRel(9))
	g.emit("BCC", asm.Branch(".m24_s"))
	g.emit("LDA", asm.StackRel(5)) // 積 += 被乗数
	g.op("CLC")
	g.emit("ADC", asm.StackRel(1))
	g.emit("STA", asm.StackRel(1))
	g.emit("LDA", asm.StackRel(7))
	g.emit("AND", asm.I16(0x00FF))
	g.emit("ADC", asm.StackRel(3))
	g.emit("STA", asm.StackRel(3))
	g.a.Label(".m24_s")
	g.emit("LDA", asm.StackRel(5)) // 被乗数 <<= 1
	g.emit("ASL", asm.A)
	g.emit("STA", asm.StackRel(5))
	g.emit("LDA", asm.StackRel(7))
	g.emit("ROL", asm.A)
	g.emit("STA", asm.StackRel(7))
	g.op("DEX")
	g.emit("BNE", asm.Branch(".m24_l"))
	g.emit("LDA", asm.StackRel(3))
	g.emit("AND", asm.I16(0x00FF))
	g.emit("STA", asm.Dir(zpFarBank))
	g.op("PLA") // 積の下位
	g.op("PLX") // 積のバンクの語(捨てる)
	g.op("TAY")
	g.op("PLA")
	g.op("PLA")
	g.op("PLA")
	g.op("PLA")
	g.op("TYA")
	g.emit("RTL", asm.None)
}

// rt_udiv24:(A + zpFarBank)÷(X + Y)(符号なし)。商を A + zpFarBank、剰余を X(下位)+ Y(バンク)に返す。
// 0 で割ると、商は $FFFFFF、剰余は被除数。
func (g *gen) runtimeUDiv24() {
	g.rtLabel(lblUDiv24)
	g.op("PHY") // 除数のバンク @ 11
	g.op("PHX") // 除数の下位 @ 9
	g.emit("LDX", asm.Dir(zpFarBank))
	g.op("PHX")               // 被除数(商)のバンク @ 7
	g.op("PHA")               // 被除数(商)の下位 @ 5
	g.emit("PEA", asm.I16(0)) // 剰余のバンク @ 3
	g.emit("PEA", asm.I16(0)) // 剰余の下位 @ 1
	g.emit("LDX", asm.I16(24))
	g.a.Label(".d24_l")
	g.emit("LDA", asm.StackRel(5)) // 被除数を左へ 1 ビット。C = 押し出された最上位ビット
	g.emit("ASL", asm.A)
	g.emit("STA", asm.StackRel(5))
	g.setM(false)
	g.emit("LDA", asm.StackRel(7))
	g.emit("ROL", asm.A)
	g.emit("STA", asm.StackRel(7))
	g.setM(true) // 剰余 = 剰余 × 2 + C(バンクは 8 ビットで回して、溢れを C に)
	g.emit("LDA", asm.StackRel(1))
	g.emit("ROL", asm.A)
	g.emit("STA", asm.StackRel(1))
	g.setM(false)
	g.emit("LDA", asm.StackRel(3))
	g.emit("ROL", asm.A)
	g.emit("STA", asm.StackRel(3))
	g.setM(true)
	g.emit("BCS", asm.Branch(".d24_sub")) // 25 ビット目があれば必ず引ける
	g.setM(false)
	g.emit("LDA", asm.StackRel(3)) // 剰余 >= 除数 か(バンク → 下位の順に比べる)
	g.emit("CMP", asm.StackRel(11))
	g.setM(true)
	g.emit("BNE", asm.Branch(".d24_dec"))
	g.emit("LDA", asm.StackRel(1))
	g.emit("CMP", asm.StackRel(9))
	g.a.Label(".d24_dec")
	g.emit("BCC", asm.Branch(".d24_keep"))
	g.a.Label(".d24_sub")
	g.emit("LDA", asm.StackRel(1)) // 剰余 -= 除数
	g.op("SEC")
	g.emit("SBC", asm.StackRel(9))
	g.emit("STA", asm.StackRel(1))
	g.setM(false)
	g.emit("LDA", asm.StackRel(3))
	g.emit("SBC", asm.StackRel(11))
	g.emit("STA", asm.StackRel(3))
	g.setM(true)
	g.emit("LDA", asm.StackRel(5)) // 商のビットを立てる
	g.emit("ORA", asm.I16(1))
	g.emit("STA", asm.StackRel(5))
	g.a.Label(".d24_keep")
	g.op("DEX")
	g.emit("BNE", asm.Branch(".d24_l"))
	g.emit("LDA", asm.StackRel(7))
	g.emit("AND", asm.I16(0x00FF))
	g.emit("STA", asm.Dir(zpFarBank))
	g.op("PLX") // 剰余の下位
	g.op("PLY") // 剰余のバンク(上位バイトは不定)
	g.op("PLA") // 商の下位
	g.emit("STA", asm.Dir(zpTmp))
	g.op("PLA")
	g.op("PLA")
	g.op("PLA")
	g.emit("LDA", asm.Dir(zpTmp))
	g.emit("RTL", asm.None)
}
