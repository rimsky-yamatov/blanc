package codegen

import (
	"fmt"

	"github.com/rimsky-yamatov/blanc/internal/asm"
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/token"
	"github.com/rimsky-yamatov/blanc/internal/types"
)

// loop は break / continue の飛び先。
type loop struct{ brk, cont string }

// gen はコード生成の状態。コードとデータは、既定ではバンク 0($00:8000〜)に出力する。
// @bank(n) を付けた関数と rom データは、バンク n($0n:8000〜)に出力する。
type gen struct {
	info    *check.Info
	lay     *Layout
	a       *asm.Asm // いま出力している領域(バンクごとに 1 つ)
	banks   map[int]*asm.Asm
	assets  func(path string) ([]byte, error)
	listing bool

	// 分岐の緩和:条件分岐とジャンプは、まず 16 ビット相対の長い形(反転した短い分岐 + BRL)で出し、
	// 前のパスで距離を測って届くと分かったものを、2 回目以降のパスで短い分岐にする。
	relax []bool     // 前のパスの結果:分岐 n(出力順)を短くしてよいか
	sites []jumpSite // このパスで出した分岐
	errs  []error

	m16      bool // いま A が 16 ビットか(コンパイラの静的な追跡)
	nlabel   int
	fn       *check.FuncInfo
	loops    []loop
	retLabel string // 割り込みハンドラの終わり(return の飛び先)

	used    map[string]bool // 呼び出された標準モジュールの関数(ランタイムを必要な分だけ出力する)
	strings []string        // 文字列リテラルの内容(ラベル .str<番号>)
	strIdx  map[string]int
	temps   int // 使用中の一時スロット数
	pushed  int // rec 関数の中で、フレームの下にスタックへ積んでいるバイト数(スタック相対の参照を補正する)
}

func newGen(info *check.Info, lay *Layout) *gen {
	g := &gen{info: info, lay: lay, m16: true, banks: map[int]*asm.Asm{},
		used: map[string]bool{}, strIdx: map[string]int{}}
	g.a = g.asmFor(0)
	return g
}

// asmFor はバンク bank の出力先を返す(なければ作る)。別のバンクのラベルは、ほかのバンクから引く。
func (g *gen) asmFor(bank int) *asm.Asm {
	if a, ok := g.banks[bank]; ok {
		return a
	}
	a := asm.New(uint32(bank)<<16 | 0x8000)
	a.Trace = g.listing
	a.Extern = func(name string) (uint32, bool) {
		for _, o := range g.banks {
			if v, ok := o.Address(name); ok {
				return v, true
			}
		}
		return 0, false
	}
	g.banks[bank] = a
	return a
}

// unsupported は、まだコード生成が対応していない構文を報告する。
func (g *gen) unsupported(pos token.Pos, format string, args ...any) {
	g.errs = append(g.errs, fmt.Errorf("%s: コード生成が未対応です: %s", pos, fmt.Sprintf(format, args...)))
}

// ===== 命令の出力 =====

func (g *gen) op(mn string)                  { g.a.Emit(mn, asm.None) }
func (g *gen) emit(mn string, o asm.Operand) { g.a.Emit(mn, o) }
func (g *gen) label(prefix string) string    { g.nlabel++; return fmt.Sprintf(".%s%d", prefix, g.nlabel) }
func (g *gen) imm(v int64, wide bool) asm.Operand {
	if wide {
		return asm.I16(int(v & 0xFFFF))
	}
	return asm.I8(int(v & 0xFF))
}

// setM は A の幅を wide(true で 16 ビット)にする。必要なときだけ REP / SEP を出す。
func (g *gen) setM(wide bool) {
	if g.m16 == wide {
		return
	}
	if wide {
		g.emit("REP", asm.I8(0x20))
	} else {
		g.emit("SEP", asm.I8(0x20))
	}
	g.m16 = wide
}

// canon は M フラグを正規状態(16 ビット)にする。REP / SEP は N・Z・C・V を変えない。
func (g *gen) canon() { g.setM(true) }

// place はジャンプの合流点にラベルを置く。合流点は必ず正規状態。
func (g *gen) place(label string) {
	g.canon()
	g.a.Label(label)
}

// jmp は無条件ジャンプ。BRL(16 ビット相対)なので、バンク内のどこへでも届く。
func (g *gen) jmp(label string) {
	g.canon()
	if g.site(label, 3) {
		g.emit("BRA", asm.Branch(label))
		return
	}
	g.emit("BRL", asm.BranchLong(label))
}

// jumpSite は出力した分岐の記録(長い形のサイズ long バイト)。
type jumpSite struct {
	a      *asm.Asm
	pc     uint32
	target string
	short  bool // 短い形で出した
}

// site は分岐を記録して、短い形で出すべきなら true を返す。
func (g *gen) site(target string, long int) bool {
	n := len(g.sites)
	short := n < len(g.relax) && g.relax[n]
	g.sites = append(g.sites, jumpSite{a: g.a, pc: g.a.PC(), target: target, short: short})
	return short
}

// nextRelax は、このパスで測った距離から、短くできる分岐の集合を返す(前のパスで短くしたものは保つ)。
// 短くするとコードは縮むだけなので、いったん届くと分かった分岐は、縮んだあとも届く。
func (g *gen) nextRelax() (relax []bool, changed bool) {
	relax = make([]bool, len(g.sites))
	for i, s := range g.sites {
		if s.short {
			relax[i] = true
			continue
		}
		tgt, ok := s.a.Address(s.target)
		if !ok {
			continue
		}
		if d := int(tgt) - int(s.pc+2); d >= -128 && d <= 127 {
			relax[i] = true
			changed = true
		}
	}
	return relax, changed
}

// invert は条件分岐の反転。
var invert = map[string]string{
	"BEQ": "BNE", "BNE": "BEQ", "BCC": "BCS", "BCS": "BCC",
	"BMI": "BPL", "BPL": "BMI", "BVC": "BVS", "BVS": "BVC",
}

// jcc は条件分岐。反転した短い分岐で BRL を飛び越える形にして、分岐距離の制限をなくす。
func (g *gen) jcc(mn string, label string) {
	g.canon()
	if g.site(label, 5) {
		g.emit(mn, asm.Branch(label))
		return
	}
	skip := g.label("skip")
	g.emit(invert[mn], asm.Branch(skip))
	g.emit("BRL", asm.BranchLong(label))
	g.a.Label(skip)
}

// strLabel は文字列リテラルの ROM 上のラベルを返す(同じ内容は 1 つにまとめる)。
func (g *gen) strLabel(s string) string {
	i, ok := g.strIdx[s]
	if !ok {
		i = len(g.strings)
		g.strings = append(g.strings, s)
		g.strIdx[s] = i
	}
	return fmt.Sprintf(".str%d", i)
}

// ===== 一時スロット =====

// tempAlloc は一時スロットを 1 つ確保してそのアドレス(下位 WRAM)を返す。
func (g *gen) tempAlloc(pos token.Pos) int {
	base, ok := g.lay.Temps[g.fn]
	if !ok {
		g.unsupported(pos, "一時領域のない関数での式の評価")
		return wramBase
	}
	if g.temps >= tempSlots {
		g.errs = append(g.errs, fmt.Errorf("%s: 式が複雑すぎます(一時領域が足りません)。途中の結果を変数に分けてください", pos))
		return base
	}
	addr := base + 2*g.temps
	g.temps++
	return addr
}

func (g *gen) tempFree() { g.temps-- }

// ===== 変数の場所 =====

// placeOperand は配置先のオペランド(off はバイトのずれ)。
func placeOperand(p *Place, off int) asm.Operand {
	switch p.Kind {
	case PlaceDP:
		return asm.Dir(p.Addr + off)
	case PlaceAbs:
		return asm.AbsAt(p.Addr + off)
	case PlaceLong:
		return asm.LongAt(p.Addr + off)
	case PlaceROM:
		if p.Bank != 0 {
			return asm.LongLabel(p.Sym, off) // DBR は 0 なので、別のバンクのデータは 24 ビットで参照する
		}
		return asm.AbsLabel(p.Sym, off)
	}
	panic("不明な配置")
}

// ===== 全体の組み立て =====

// vectorLabels は ROM のベクタが指すラベル。
const (
	lblReset = "reset"
	lblNMI   = "nmi"
	lblRTI   = "rti_stub"
	lblIRQ   = "irq"
)

func fnLabel(f *check.FuncInfo) string {
	if f.Handler != "" {
		return "h_" + f.Handler
	}
	return "fn_" + f.Module + "_" + f.Name
}

// generate はプログラム全体のコードを出力する。
func (g *gen) generate() {
	g.startup()
	g.nmiHandler()
	g.irqHandler()
	for _, f := range g.info.Funcs {
		if f.Handler != "" {
			continue // ハンドラは NMI / IRQ の中に展開する
		}
		g.function(f)
	}
	g.runtime() // 使われた機能のランタイムだけを出力する(関数の生成が済んでから)
	g.romData()
}

// ===== 起動コード =====

// ppuSkip は、起動時に 0 で初期化しない PPU レジスタ(データポートで、書くと VRAM・OAM・CGRAM が変わるもの)。
var ppuSkip = map[int]bool{0x2104: true, 0x2118: true, 0x2119: true, 0x2122: true}

func (g *gen) startup() {
	a := g.a
	a.Label(lblReset)
	g.op("SEI")
	g.op("CLC")
	g.op("XCE")                 // ネイティブモードへ
	g.emit("REP", asm.I8(0x38)) // A・X・Y を 16 ビット、D フラグをクリア
	g.m16 = true
	g.emit("LDX", asm.I16(stackTop))
	g.op("TXS")
	g.op("PHK")
	g.op("PLB") // DBR = $00
	g.emit("LDA", asm.I16(0))
	g.op("TCD") // DP = $0000

	g.setM(false)
	g.emit("LDA", asm.I8(0x8F)) // 強制ブランク
	g.emit("STA", asm.AbsAt(0x2100))
	g.emit("STZ", asm.AbsAt(0x4200)) // NMI・IRQ・自動ジョイパッド読み取りを止める
	g.emit("STZ", asm.AbsAt(0x420B)) // DMA を止める
	g.emit("STZ", asm.AbsAt(0x420C)) // HDMA を止める
	for r := 0x2101; r <= 0x2133; r++ {
		if ppuSkip[r] {
			continue
		}
		g.emit("STZ", asm.AbsAt(r))
		if (r >= 0x210D && r <= 0x2114) || (r >= 0x211B && r <= 0x2120) {
			g.emit("STZ", asm.AbsAt(r)) // 2 回書きのレジスタ
		}
	}
	g.emit("LDA", asm.I8(0x80))
	g.emit("STA", asm.AbsAt(0x2115)) // VMAIN: $2119 への書き込みでアドレスを進める

	g.clearWRAM()
	g.setM(false)
	g.emit("LDA", asm.I8(0x80)) // 画面は強制ブランク
	g.emit("STA", asm.Dir(zpScreenState))

	// 定数の初期値を持つ変数
	for _, v := range g.info.Globals {
		if v.Value == nil || v.Place == ast.PlaceROM {
			continue
		}
		p := g.lay.Places[v]
		sc, ok := scalarOf(v.Type)
		if !ok {
			g.unsupported(v.Pos, "変数 %s の型 %s の初期値", v.Name, v.Type)
			continue
		}
		g.constToA(v.Value, v.Type, sc)
		g.storeAcc(&access{kind: accStatic, place: p}, sc)
	}

	g.setM(false)
	g.emit("LDA", asm.I8(0x81)) // NMI と自動ジョイパッド読み取り
	g.emit("STA", asm.AbsAt(0x4200))
	g.canon()
	g.emit("JSL", asm.LongLabel(fnLabelOf(g.info.Main), 0))
	g.canon()
	a.Label(".halt")
	g.emit("BRA", asm.Branch(".halt"))
}

func fnLabelOf(f *check.FuncInfo) string { return fnLabel(f) }

// clearWRAM は DMA(固定の転送元)で WRAM の 128KB を 0 で埋める。
func (g *gen) clearWRAM() {
	g.setM(false)
	g.emit("LDA", asm.I8(0x08)) // 固定の転送元、CPU → B バス、モード 0
	g.emit("STA", asm.AbsAt(0x4300))
	g.emit("LDA", asm.I8(0x80)) // B バスの $2180(WMDATA)
	g.emit("STA", asm.AbsAt(0x4301))
	g.emit("LDA", asm.Imm8Low(".zero", 0))
	g.emit("STA", asm.AbsAt(0x4302))
	g.emit("LDA", asm.Imm8High(".zero", 0))
	g.emit("STA", asm.AbsAt(0x4303))
	g.emit("STZ", asm.AbsAt(0x4304)) // 転送元はバンク 0
	g.emit("STZ", asm.AbsAt(0x2181)) // WRAM アドレス = $00000
	g.emit("STZ", asm.AbsAt(0x2182))
	g.emit("STZ", asm.AbsAt(0x2183))
	g.emit("LDA", asm.I8(0x01))
	for i := 0; i < 2; i++ { // 64KB ずつ 2 回。WRAM アドレスは自動で進む
		g.emit("STZ", asm.AbsAt(0x4305)) // 長さ 0 = 65536 バイト
		g.emit("STZ", asm.AbsAt(0x4306))
		g.emit("STA", asm.AbsAt(0x420B))
	}
}

// ===== 割り込みハンドラ =====

// saveRegs / restoreRegs は割り込みハンドラの入口と出口。
func (g *gen) saveRegs() {
	g.emit("REP", asm.I8(0x30))
	g.m16 = true
	g.op("PHA")
	g.op("PHX")
	g.op("PHY")
	g.op("PHD")
	g.op("PHB")
	g.op("PHK")
	g.op("PLB") // DBR = $00
	g.emit("LDA", asm.I16(0))
	g.op("TCD") // DP = $0000
	// 作業領域(zp $14〜$1D)を退避する。割り込まれた側の途中の計算を壊さないため。
	for a := zpSaveLo; a < zpSaveEnd; a += 2 {
		g.emit("LDA", asm.Dir(a))
		g.op("PHA")
	}
}

func (g *gen) restoreRegs() {
	g.canon()
	for a := zpSaveEnd - 2; a >= zpSaveLo; a -= 2 {
		g.op("PLA")
		g.emit("STA", asm.Dir(a))
	}
	g.op("PLB")
	g.op("PLD")
	g.op("PLY")
	g.op("PLX")
	g.op("PLA")
	g.op("RTI")
}

func (g *gen) handler(event string) *check.FuncInfo {
	for _, f := range g.info.Funcs {
		if f.Handler == event {
			return f
		}
	}
	return nil
}

func (g *gen) nmiHandler() {
	g.a.Label(lblNMI)
	g.saveRegs()
	g.setM(false)
	g.emit("LDA", asm.AbsAt(0x4210)) // RDNMI:NMI フラグの確認応答
	g.emit("INC", asm.Dir(zpFrameCounter))
	g.canon()
	if h := g.handler("vblank"); h != nil {
		g.body(h)
	}
	g.restoreRegs()
}

func (g *gen) irqHandler() {
	h := g.handler("irq")
	if h == nil {
		g.a.Label(lblIRQ)
		g.a.Label(lblRTI)
		g.op("RTI")
		return
	}
	g.a.Label(lblIRQ)
	g.saveRegs()
	g.body(h)
	g.restoreRegs()
	g.a.Label(lblRTI) // COP・BRK・ABORT 用
	g.op("RTI")
}

// ===== 関数 =====

func (g *gen) function(f *check.FuncInfo) {
	prev := g.a
	if f.Bank > 0 {
		g.a = g.asmFor(f.Bank)
	}
	defer func() { g.a = prev }()
	g.a.Label(fnLabel(f))
	g.m16 = true
	g.beginBody(f)
	if f.Rec {
		// ローカル変数の領域をスタックに確保する(引数は呼び出し側が積んである)
		if n := g.lay.Frames[f].Locals; n > 0 {
			g.op("TSC")
			g.op("SEC")
			g.emit("SBC", asm.I16(n))
			g.op("TCS")
		}
	}
	g.stmts(f.Decl.Body.Stmts)
	g.canon()
	g.releaseFrame()
	g.endBody()
	g.emit("RTL", asm.None)
}

// releaseFrame は rec 関数のローカル変数の領域を捨てる(A は保たれる)。return の直前に出す。
func (g *gen) releaseFrame() {
	if g.fn != nil && g.fn.Rec {
		g.dropBytes(g.lay.Frames[g.fn].Locals)
	}
}

// body は割り込みハンドラの本体を、その場に展開する。
func (g *gen) body(f *check.FuncInfo) {
	g.beginBody(f)
	g.retLabel = g.label("hret")
	g.stmts(f.HDecl.Body.Stmts)
	g.place(g.retLabel)
	g.endBody()
}

func (g *gen) beginBody(f *check.FuncInfo) {
	g.fn = f
	g.loops = nil
	g.temps = 0
	g.pushed = 0
}

func (g *gen) endBody() { g.fn = nil }

// ===== ROM データ =====

func (g *gen) romData() {
	g.a = g.asmFor(0)
	for i, str := range g.strings {
		g.a.Label(fmt.Sprintf(".str%d", i))
		g.a.Byte([]byte(str)...)
		g.a.Byte(0)
	}
	g.runtimeData()
	for _, o := range g.info.Globals {
		if o.Place != ast.PlaceROM {
			continue
		}
		g.a = g.asmFor(g.lay.Places[o].Bank)
		g.a.Label(romSym(o))
		switch init := o.Init.(type) {
		case *ast.StringLit:
			g.a.Byte([]byte(init.Value)...)
			g.a.Byte(0)
		case *ast.ArrayLit:
			elem := o.Type.(*types.Array).Elem
			for _, e := range init.Elems {
				c := g.info.Consts[e]
				if c == nil {
					g.unsupported(e.Pos(), "rom 配列の要素が定数ではありません")
					continue
				}
				g.constData(elem, c, e.Pos())
			}
		case *ast.EmbedExpr:
			if g.assets == nil {
				g.unsupported(init.P, "embed(アセットを読めません)")
				break
			}
			data, err := g.assets(init.Path)
			if err != nil {
				g.errs = append(g.errs, fmt.Errorf("%s: embed %q を読めません: %v", init.P, init.Path, err))
				break
			}
			g.a.Byte(data...)
		default:
			if o.Value != nil {
				g.constData(o.Type, o.Value, o.Pos)
			}
		}
	}
}

// constData は定数を型の幅でデータとして出力する。
func (g *gen) constData(t types.Type, v *check.Value, pos token.Pos) {
	sc, ok := scalarOf(t)
	if !ok {
		g.unsupported(pos, "rom データの型 %s", t)
		return
	}
	bits := constBits(v, t)
	switch sc.size {
	case 1:
		g.a.Byte(byte(bits))
	case 2:
		g.a.Word(uint16(bits))
	default:
		g.a.Long(uint32(bits) & 0xFFFFFF)
	}
}

// constBits は定数の値を、型の幅の 2 の補数のビット列にする。
func constBits(v *check.Value, t types.Type) int64 {
	if v.Fixed {
		return v.FxRaw() & 0xFFFF
	}
	return v.I
}
