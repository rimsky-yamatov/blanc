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
	zpWork   = 0x12 // ルーチン内の作業用(2 バイト)
)

// 出力するランタイムルーチンのラベル。
const (
	lblWaitVBlank = "rt_wait_vblank"
	lblVRAMReady  = "rt_vram_ready"
	lblPPUMode    = "rt_ppu_mode"
	lblPPUPrint   = "rt_ppu_print"
	lblPPUClear   = "rt_ppu_clear"
	lblJoyState   = "rt_joy_state"
	lblFont       = "rt_font"
	lblSpace      = "rt_space"
)

func (g *gen) rtLabel(name string) { g.a.Label(name); g.m16 = true }

// runtime は、使われた標準機能のランタイムルーチンを出力する。
// どのルーチンも JSL で呼ばれ、入口と出口で M・X は 16 ビット(正規状態)。
func (g *gen) runtime() {
	g.runtimeWaitVBlank()
	if g.used["ppu.mode"] {
		g.runtimePPUMode()
	}
	if g.used["ppu.print"] || g.used["ppu.clear"] {
		g.runtimeVRAMReady()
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
