package check

import (
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/parser"
)

func TestRecursionRequiresRec(t *testing.T) {
	mustPass(t, "rec fn f(u8 n) -> u8 {\n if n == 0 { return 0 }\n return f(n - 1)\n}\nfn main() {\n f(3)\n}\n")
	mustFail(t, "rec fn にしてください", "fn f(u8 n) -> u8 {\n if n == 0 { return 0 }\n return f(n - 1)\n}\nfn main() {\n f(3)\n}\n")
	// 相互再帰:両方が rec でなければならない
	mutual := "%s fn even(u8 n) -> bool {\n if n == 0 { return true }\n return odd(n - 1)\n}\n%s fn odd(u8 n) -> bool {\n if n == 0 { return false }\n return even(n - 1)\n}\nfn main() {\n bool b = even(4)\n}\n"
	mustPass(t, strings.NewReplacer("%s", "rec").Replace(mutual))
	mustFail(t, "fn odd は自分自身を", strings.Replace(strings.Replace(mutual, "%s", "rec", 1), "%s", "", 1))
}

func TestInterruptSharing(t *testing.T) {
	// main と割り込みの両方から呼ばれる非 rec 関数は禁止
	shared := "wram u8 v\nfn bump() { v += 1 }\nfn main() {\n bump()\n}\non vblank { bump() }\n"
	mustFail(t, "fn main と on vblank から呼ばれています", shared)
	mustPass(t, strings.Replace(shared, "fn bump()", "rec fn bump()", 1))
	// 間接的な共有も検出する
	indirect := "wram u8 v\nfn leaf() { v += 1 }\nfn a() { leaf() }\nfn b() { leaf() }\nfn main() {\n a()\n}\non vblank { b() }\n"
	mustFail(t, "fn leaf は", indirect)
	// 割り込みどうし(NMI は IRQ を中断できる)
	two := "wram u8 v\nfn leaf() { v += 1 }\non vblank { leaf() }\non irq { leaf() }\nfn main() { }\n"
	mustFail(t, "on vblank と on irq", two)
	// 別々の関数なら問題ない
	mustPass(t, "wram u8 v\nfn m() { v += 1 }\nfn h() { v += 2 }\nfn main() {\n m()\n}\non vblank { h() }\n")
}

func TestLayoutLimits(t *testing.T) {
	mustFail(t, "ダイレクトページ", "zp u8[200] a\nzp u8[100] b\nfn main() { }\n")
	mustPass(t, "zp u8[224] a\nfn main() { }\n")
	mustFail(t, "下位 WRAM", "wram u8[7000] a\nwram u8[1000] b\nfn main() { }\n")
	mustFail(t, "wram far", "wram far u8[0xFFFF] a\nwram far u8[0xFFFF] b\nwram far u8[0xFFFF] c\nwram far u8[0xFFFF] d\nfn main() { }\n")
	// 関数の静的領域も下位 WRAM を使う
	mustFail(t, "関数の静的領域", "fn big() {\n u8[8000] buf\n}\nfn main() {\n big()\n}\n")
	// rec 関数はスタックに置かれるので、静的領域には数えない
	mustFail(t, "スタック", "rec fn big() {\n u8[300] buf\n}\nfn main() {\n big()\n}\n")
	// rom の 1 つのデータは 1 バンク(32KB)に収まらなければならない
	f, errs := parser.ParseFile("main.blc", []byte("rom u8[] a = embed \"big.bin\"\nfn main() { }\n"))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	_, cerrs := Check(map[string]*ast.File{"main": f}, Config{
		EmbedSize: func(string) (int, error) { return 40000, nil },
	})
	if len(cerrs) != 1 || !strings.Contains(cerrs[0].Error(), "1 バンク") {
		t.Errorf("rom のバンク超過: %v", cerrs)
	}
}

func TestSharedHardwareResources(t *testing.T) {
	// PPU/DMA を main と割り込みの両方から使うのは禁止(関数をまたいでも同じ)
	both := "use ppu, dma\nrom u8[] d = [1, 2]\nfn main() {\n ppu.print(0, 0, \"A\")\n}\non vblank {\n dma.oam(&d[0])\n}\n"
	mustFail(t, "VRAM・CGRAM・OAM へのアクセス", both)
	mustFail(t, "fn main と on vblank の両方", both)
	viaFunc := "use ppu\nfn show() {\n ppu.print(0, 0, \"A\")\n}\nfn main() {\n show()\n}\non vblank {\n show()\n}\n"
	mustFail(t, "両方から行われています", viaFunc)
	// 割り込みどうし
	mustFail(t, "on vblank と on irq", "use ppu\non vblank {\n ppu.clear()\n}\non irq {\n ppu.clear()\n}\nfn main() { }\n")
	// どちらか一方だけなら良い
	mustPass(t, "use ppu, dma\nrom u8[] d = [1, 2]\nfn main() {\n ppu.print(0, 0, \"A\")\n}\non vblank {\n u16 s = joy_free()\n}\nfn joy_free() -> u16 { return 1 }\n")
	mustPass(t, "use dma\nrom u8[] d = [1, 2]\nfn main() { }\non vblank {\n dma.oam(&d[0])\n}\n")
	// 状態を持たない関数(screen_on/off、joy)はどこからでも呼べる
	mustPass(t, "use ppu, joy\nfn main() {\n ppu.screen_on()\n bool b = joy.held(0, joy.A)\n}\non vblank {\n ppu.screen_off()\n u16 s = joy.state(0)\n}\n")
}

func TestWaitVBlankNotInHandlers(t *testing.T) {
	mustPass(t, "fn main() {\n wait_vblank()\n}\n")
	mustFail(t, "wait_vblank を呼んでいます", "fn main() { }\non vblank {\n wait_vblank()\n}\n")
	mustFail(t, "fn helper は割り込みハンドラ(on irq)", "fn helper() {\n wait_vblank()\n}\nfn main() { }\non irq {\n helper()\n}\n")
	// main からだけなら良い
	mustPass(t, "fn helper() {\n wait_vblank()\n}\nfn main() {\n helper()\n}\non vblank { }\n")
}
