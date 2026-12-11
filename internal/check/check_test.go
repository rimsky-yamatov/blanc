package check

import (
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/parser"
)

// run は main モジュール(と、必要なら他のモジュール)を検査して結果を返す。
func run(t *testing.T, mainSrc string, others ...string) (*Info, []error) {
	t.Helper()
	mods := map[string]*ast.File{}
	parse := func(name, src string) {
		f, errs := parser.ParseFile(name+".blc", []byte(src))
		if len(errs) > 0 {
			t.Fatalf("%s の構文エラー: %v\n%s", name, errs, src)
		}
		mods[name] = f
	}
	parse("main", mainSrc)
	for i := 0; i+1 < len(others); i += 2 {
		parse(others[i], others[i+1])
	}
	return Check(mods, Config{
		EmbedSize: func(path string) (int, error) { return 100, nil },
		ROMBanks:  4,
	})
}

func mustPass(t *testing.T, src string, others ...string) *Info {
	t.Helper()
	info, errs := run(t, src, others...)
	for _, e := range errs {
		t.Errorf("予期しないエラー: %v", e)
	}
	if len(errs) > 0 {
		t.Logf("ソース:\n%s", src)
		t.FailNow()
	}
	return info
}

func mustFail(t *testing.T, want, src string, others ...string) {
	t.Helper()
	_, errs := run(t, src, others...)
	if len(errs) == 0 {
		t.Errorf("エラーになりませんでした(期待: %q)\n%s", want, src)
		return
	}
	for _, e := range errs {
		if strings.Contains(e.Error(), want) {
			return
		}
	}
	t.Errorf("期待したエラー %q がありません:\n%v\n%s", want, errs, src)
}

// inMain は文を fn main の本体に入れたプログラムを作る。
func inMain(prelude, body string) string {
	return prelude + "\nfn main() {\n" + body + "\n}\n"
}

func TestValidProgram(t *testing.T) {
	info := mustPass(t, `
use ppu, joy

const u8  SPEED = 2
const u16 SIZE  = 32 * 28
const fx8_8 G   = 0.25

reg u8 INIDISP @ 0x2100

struct Sprite {
  u8 x
  u8 y
}

zp u16 frame
wram Sprite[4] sprites
wram far u8[0x4000] big
rom u8[] msg = "HELLO"
rom i8[] tab = [1, -2, 3]

fn add(u8 a, u8 b) -> u16 {
  return u16(a) + u16(b)
}

rec fn fib(u16 n) -> u16 {
  if n < 2 { return n }
  return fib(n - 1) + fib(n - 2)
}

fn main() {
  u8 i
  *u8 p = &sprites[0].x
  for i in 0..4 {
    sprites[i].x = i * 2
  }
  *p = 3
  INIDISP = 0x0F
  if joy.held(0, joy.A) && frame > 10 {
    ppu.print(1, 2, &msg[0])
  }
}

on vblank { frame += 1 }
`)
	if info.Main == nil || info.Main.Name != "main" {
		t.Error("main が記録されていません")
	}
	if got := info.Modules["main"].Scope["msg"].Type.String(); got != "u8[6]" {
		t.Errorf("msg の型: %s", got)
	}
	if got := info.Modules["main"].Scope["tab"].Type.String(); got != "i8[3]" {
		t.Errorf("tab の型: %s", got)
	}
}
