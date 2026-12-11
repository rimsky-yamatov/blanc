package check

import "testing"

func TestModuleAccess(t *testing.T) {
	player := "use util\nzp u8 x\nstruct Hero {\n u8 hp\n}\nfn step() -> u8 {\n return util.clamp(x, 1, 9)\n}\n"
	util := "fn clamp(u8 v, u8 lo, u8 hi) -> u8 {\n if v < lo { return lo }\n if v > hi { return hi }\n return v\n}\n"
	info := mustPass(t, "use player\nfn main() {\n player.x = 3\n u8 s = player.step()\n}\n", "player", player, "util", util)
	if info.Funcs == nil {
		t.Fatal("関数が記録されていません")
	}
	// main から player.step、player.step から util.clamp への呼び出しが記録される
	var step *FuncInfo
	for _, f := range info.Funcs {
		if f.Name == "step" {
			step = f
		}
	}
	if step == nil || len(step.Calls) != 1 || step.Calls[0].Name != "clamp" {
		t.Errorf("step の呼び出し: %+v", step)
	}
	if len(info.Main.Calls) != 1 || info.Main.Calls[0] != step {
		t.Errorf("main の呼び出し: %+v", info.Main.Calls)
	}
}

func TestModuleErrors(t *testing.T) {
	player := "zp u8 x\nfn step() { }\n"
	mustFail(t, "use player が必要", "fn main() {\n player.step()\n}\n", "player", player)
	mustFail(t, "ありません", "use player\nfn main() {\n player.nope()\n}\n", "player", player)
	mustFail(t, "見つかりません", "fn main() {\n x = 1\n}\n", "player", player) // 修飾なしでは見えない
	mustFail(t, "値として使えません", "use player\nfn main() {\n u8 a = player\n}\n", "player", player)
	mustFail(t, "use ppu が必要", "fn main() {\n ppu.screen_on()\n}\n")
}

func TestStdModules(t *testing.T) {
	mustPass(t, "use ppu, dma, joy\nrom u8[] font = [1, 2]\nfn main() {\n ppu.mode(0)\n ppu.print(1, 2, \"HI\")\n ppu.screen_on()\n ppu.screen_off()\n dma.vram(0, &font[0], 2)\n dma.cgram(0, &font[0], 2)\n dma.oam(&font[0])\n ppu.clear()\n bool b = joy.held(0, joy.LEFT | joy.UP)\n u16 st = joy.state(1)\n wait_vblank()\n}\n")
	mustFail(t, "明示キャスト", "use joy\nfn main() {\n u8 b = joy.A\n}\n") // joy.A は u16
	mustFail(t, "引数は 2 個", "use joy\nfn main() {\n joy.held(0)\n}\n")
	mustFail(t, "*u8 型", "use ppu\nwram u8 c\nfn main() {\n ppu.print(0, 0, &c)\n}\n") // near を far 引数に渡せない
}

func TestStdModuleSignatures(t *testing.T) {
	mustFail(t, "引数は 3 個", "use dma\nrom u8[] f = [1]\nfn main() {\n dma.vram(0, &f[0])\n}\n")
	mustFail(t, "明示キャスト", "use joy\nfn main() {\n u8 s = joy.state(0)\n}\n") // state は u16
	mustFail(t, "定数 0 だけ", "use ppu\nfn main() {\n ppu.mode(1)\n}\n")
	mustFail(t, "定数 0 だけ", "use ppu\nfn main() {\n u8 m\n ppu.mode(m)\n}\n")
	mustPass(t, "use ppu\nconst u8 TEXT = 0\nfn main() {\n ppu.mode(TEXT)\n}\n")
}
