package codegen

import (
	"fmt"
	"sort"

	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/manifest"
	"github.com/rimsky-yamatov/blanc/internal/rom"
)

// Result はコンパイル結果。
type Result struct {
	ROM      []byte // 完成した .sfc
	CodeSize int    // バンク 0 に置いたコードとデータのバイト数

	// Vars は RAM 上の変数のアドレス(テストとデバッグ用)。キーはモジュール名なしの変数名
	// (main 以外のモジュールの変数は "モジュール名.変数名")。アドレスは $7E:0000 からの WRAM 内の位置。
	Vars map[string]VarInfo

	// Listing は、WithListing を付けたときの命令の一覧(アドレス・ラベル・命令)。
	Listing string
}

// VarInfo は RAM 上の変数の位置と大きさ。
type VarInfo struct {
	Addr int // WRAM 内の位置(0〜0x1FFFF)
	Size int
}

// Option はコンパイルの設定。
type Option func(*gen)

// WithAssets は embed "ファイル" の読み込み方を指定する(path は embed に書かれたパス)。
func WithAssets(read func(path string) ([]byte, error)) Option {
	return func(g *gen) { g.assets = read }
}

// WithListing は、生成した命令の一覧(Result.Listing)を作る。
func WithListing() Option {
	return func(g *gen) {
		g.listing = true
		for _, a := range g.banks { // 作成済みのバンク 0 にも付ける
			a.Trace = true
		}
	}
}

// Compile は型検査済みのプログラムから ROM を作る。
// 未対応の構文があるときは、誤った ROM を出さずにエラーを返す。
func Compile(info *check.Info, m *manifest.Manifest, opts ...Option) (*Result, []error) {
	if info.Main == nil {
		return nil, []error{fmt.Errorf("fn main がありません")}
	}
	lay, err := Assign(info)
	if err != nil {
		return nil, []error{err}
	}
	// 分岐の緩和:長い形で出して距離を測り、届く分岐を短い形にして出し直す(縮むので、数回で収束する)
	var relax []bool
	for pass := 0; ; pass++ {
		res, g, errs, assemblyFailed := compilePass(info, m, lay, relax, opts)
		if len(errs) > 0 {
			if assemblyFailed && relax != nil {
				// 緩和の前提(出力順の対応)が崩れて、短い分岐が届かなかった。緩和なしでやり直す
				res, _, errs, _ = compilePass(info, m, lay, nil, opts)
				return res, errs
			}
			return nil, errs
		}
		next, changed := g.nextRelax()
		if !changed || pass >= 4 {
			return res, nil
		}
		relax = next
	}
}

// compilePass は 1 回のコード生成とアセンブル。assemblyFailed は、エラーがアセンブル(ラベルの
// 解決)の段階のものであること。
func compilePass(info *check.Info, m *manifest.Manifest, lay *Layout, relax []bool, opts []Option) (*Result, *gen, []error, bool) {
	g := newGen(info, lay)
	for _, o := range opts {
		o(g)
	}
	g.relax = relax
	g.generate()
	if len(g.errs) > 0 {
		return nil, g, g.errs, false
	}
	im, err := rom.New(m.ROM.SizeInBytes())
	if err != nil {
		return nil, g, []error{err}, false
	}
	codeSize := 0
	listing := ""
	banks := make([]int, 0, len(g.banks))
	for bank := range g.banks {
		banks = append(banks, bank)
	}
	sort.Ints(banks)
	for _, bank := range banks {
		a := g.banks[bank]
		if g.listing {
			listing += fmt.Sprintf("; ===== バンク %d =====\n%s\n", bank, a.Listing())
		}
		code, err := a.Finish()
		if err != nil {
			return nil, g, []error{err}, true
		}
		limit := rom.BankSize
		if bank == 0 {
			limit = rom.ReservedStart - rom.BankBase
			codeSize = len(code)
		}
		if len(code) > limit {
			return nil, g, []error{fmt.Errorf("バンク %d のコードとデータが %d バイトで、収まる %d バイトを超えています(@bank(n) で別のバンクに分けてください)", bank, len(code), limit)}, false
		}
		if err := im.Write(bank, rom.BankBase, code); err != nil {
			return nil, g, []error{err}, false
		}
	}

	region := rom.NTSC
	if m.ROM.Region == "pal" {
		region = rom.PAL
	}
	if err := im.SetHeader(rom.Header{Title: m.ROM.Title, Region: region}); err != nil {
		return nil, g, []error{err}, false
	}
	addr := func(name string) uint16 {
		a, ok := g.asmFor(0).Address(name)
		if !ok {
			panic("ベクタのラベルがありません: " + name)
		}
		return uint16(a)
	}
	im.SetVectors(rom.Vectors{
		Reset: addr(lblReset), NMI: addr(lblNMI), IRQ: addr(lblIRQ),
		COP: addr(lblRTI), BRK: addr(lblRTI), Abort: addr(lblRTI),
	})
	vars := map[string]VarInfo{}
	for _, o := range info.Globals {
		p := lay.Places[o]
		if p == nil || p.Kind == PlaceROM {
			continue
		}
		vars[o.FullName()] = VarInfo{Addr: p.Addr & 0x1FFFF, Size: o.Type.Size()}
	}
	return &Result{ROM: im.Finalize(), CodeSize: codeSize, Vars: vars, Listing: listing}, g, nil, false
}
