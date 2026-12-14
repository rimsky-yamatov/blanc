package codegen

import (
	"fmt"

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
	g := newGen(info, lay)
	for _, o := range opts {
		o(g)
	}
	g.generate()
	if len(g.errs) > 0 {
		return nil, g.errs
	}
	im, err := rom.New(m.ROM.SizeInBytes())
	if err != nil {
		return nil, []error{err}
	}
	codeSize := 0
	for bank, a := range g.banks {
		code, err := a.Finish()
		if err != nil {
			return nil, []error{err}
		}
		limit := rom.BankSize
		if bank == 0 {
			limit = rom.ReservedStart - rom.BankBase
			codeSize = len(code)
		}
		if len(code) > limit {
			return nil, []error{fmt.Errorf("バンク %d のコードとデータが %d バイトで、収まる %d バイトを超えています(@bank(n) で別のバンクに分けてください)", bank, len(code), limit)}
		}
		if err := im.Write(bank, rom.BankBase, code); err != nil {
			return nil, []error{err}
		}
	}
	region := rom.NTSC
	if m.ROM.Region == "pal" {
		region = rom.PAL
	}
	if err := im.SetHeader(rom.Header{Title: m.ROM.Title, Region: region}); err != nil {
		return nil, []error{err}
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
	return &Result{ROM: im.Finalize(), CodeSize: codeSize, Vars: vars}, nil
}
