package check

import (
	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/token"
)

// メモリ領域の大きさ(仕様書 12 章)。
const (
	ZPSize      = 0xE0   // $00:0020-$00FF(224 バイト)
	WRAMSize    = 0x1E00 // $00:0100-$1EFF
	WRAMFarSize = 0x1E000
	ROMBankSize = 0x8000 // LoROM の 1 バンク(32KB)
	StackSize   = 0x100  // $00:1F00-$1FFF
)

// ===== 5. メモリ使用量の検査 =====

func (c *checker) checkLayout() {
	var zp, wram, far int
	var lastZP, lastWRAM, lastFar *Object
	for _, g := range c.info.Globals {
		if g.Type == nil {
			continue
		}
		size := g.Type.Size()
		switch g.Place {
		case ast.PlaceZP:
			zp += size
			lastZP = g
		case ast.PlaceWRAM:
			wram += size
			lastWRAM = g
		case ast.PlaceWRAMFar:
			far += size
			lastFar = g
		case ast.PlaceROM:
			if size > ROMBankSize {
				c.errorf(g.Pos, "rom 変数 %s は %d バイトで、1 バンク(%d バイト)に収まりません", g.FullName(), size, ROMBankSize)
			}
		}
	}
	if zp > ZPSize {
		c.errorf(lastZP.Pos, "zp 変数の合計が %d バイトで、ダイレクトページの %d バイトを超えています", zp, ZPSize)
	}
	if far > WRAMFarSize {
		c.errorf(lastFar.Pos, "wram far 変数の合計が %d バイトで、%d バイトを超えています", far, WRAMFarSize)
	}
	// 非再入関数の引数とローカル変数は、関数ごとの静的領域として下位 WRAM に置かれる。
	frames := 0
	for _, f := range c.info.Funcs {
		if !f.Rec {
			frames += f.FrameSize()
		}
	}
	if wram+frames > WRAMSize {
		var pos token.Pos
		if lastWRAM != nil {
			pos = lastWRAM.Pos
		} else if c.info.Main != nil {
			pos = c.info.Main.Pos
		}
		c.errorf(pos, "下位 WRAM の使用量が %d バイト(変数 %d + 関数の静的領域 %d)で、%d バイトを超えています",
			wram+frames, wram, frames, WRAMSize)
	}
	// rec 関数のフレームは実行時にスタックへ積まれる。1 回の呼び出しで 256 バイトを超えるものは無理。
	for _, f := range c.info.Funcs {
		if f.Rec && f.FrameSize()+3 > StackSize {
			c.errorf(f.Pos, "%s の引数とローカル変数が %d バイトで、スタック(%d バイト)に収まりません", f.DisplayName(), f.FrameSize(), StackSize)
		}
	}
}
