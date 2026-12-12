package codegen

import (
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/emutest"
	"github.com/rimsky-yamatov/blanc/internal/manifest"
	"github.com/rimsky-yamatov/blanc/internal/parser"
)

// compile は main モジュールだけのソースをコンパイルする。
func compile(t *testing.T, src string) (*Result, []error) {
	t.Helper()
	f, perrs := parser.ParseFile("main.blc", []byte(src))
	if len(perrs) > 0 {
		t.Fatalf("構文エラー: %v\n%s", perrs, src)
	}
	m := manifest.Default("test")
	info, cerrs := check.Check(map[string]*ast.File{"main": f}, check.Config{ROMBanks: m.ROM.SizeInBytes() / check.ROMBankSize})
	if len(cerrs) > 0 {
		t.Fatalf("型エラー: %v\n%s", cerrs, src)
	}
	return Compile(info, m)
}

// runProgram はソースをコンパイルしてエミュレータで frames フレーム実行し、変数の値を読めるようにする。
type ran struct {
	t   *testing.T
	res *Result
	em  *emutest.Result
}

// startupFrames は起動時の WRAM クリア(128KB の DMA、約 2.5 フレーム)にかかるフレーム数。
// runProgram は、指定したフレーム数に加えてこの分も実行する。
const startupFrames = 4

func runProgram(t *testing.T, src string, frames int, joy ...emutest.JoyEvent) *ran {
	t.Helper()
	frames += startupFrames
	res, errs := compile(t, src)
	if len(errs) > 0 {
		t.Fatalf("コンパイルエラー: %v\n%s", errs, src)
	}
	return &ran{t: t, res: res, em: emutest.Run(t, res.ROM, frames, joy...)}
}

// get は変数の値を符号なしで返す。
func (r *ran) get(name string) int {
	r.t.Helper()
	v, ok := r.res.Vars[name]
	if !ok {
		r.t.Fatalf("変数 %s がありません", name)
	}
	n := 0
	for i := v.Size - 1; i >= 0; i-- {
		n = n<<8 | int(r.em.WRAM[v.Addr+i])
	}
	return n
}

// expectVars は、変数の期待値(符号なしのビット列)を確かめる。
func (r *ran) expectVars(want map[string]int) {
	r.t.Helper()
	for name, w := range want {
		if got := r.get(name); got != w {
			r.t.Errorf("%s = %d (0x%X), want %d (0x%X)", name, got, got, w, w)
		}
	}
}

func TestEmptyMainStartsAndRuns(t *testing.T) {
	r := runProgram(t, "fn main() {\n loop { wait_vblank() }\n}\n", 6)
	// NMI が毎フレーム動いて、フレームカウンタ(zp $00)が進んでいる。
	// 起動の WRAM クリアの間(約 3 フレーム)は NMI が有効でないので、10 フレーム実行して 6〜8 になる。
	if c := r.em.WRAM[zpFrameCounter]; c < 5 || c > 8 {
		t.Errorf("フレームカウンタ = %d(起動後 6 フレーム実行)", c)
	}
}

func TestInitialValuesAndWRAMClear(t *testing.T) {
	r := runProgram(t, `
zp u8 a = 5
zp u16 b = 0x1234
wram u8 c = 200
wram u16 d
wram far u16 e = 7
zp i8 f = -3
zp i16 g = -1000
fn main() { }
`, 2)
	r.expectVars(map[string]int{"a": 5, "b": 0x1234, "c": 200, "d": 0, "e": 7, "f": 0xFD, "g": 0xFC18})
}

func TestArithmetic(t *testing.T) {
	r := runProgram(t, `
zp u8  a
zp u8  b
zp u16 c
zp u16 d
zp u8  e
zp u16 f
zp i8  g
zp i16 h
wram u8 k = 10
wram u16 m = 1000
wram i16 mm = 1000
fn main() {
  a = 200 + 55
  b = k - 3
  c = m + 300
  d = m - 1
  e = (k & 0x0C) | 0x01
  f = (m ^ 0xFF00) & 0xF0F0
  g = -5
  h = -mm
  loop { wait_vblank() }
}
`, 3)
	r.expectVars(map[string]int{
		"a": 255, "b": 7, "c": 1300, "d": 999,
		"e": (10 & 0x0C) | 1, "f": (1000 ^ 0xFF00) & 0xF0F0,
		"g": 0xFB, "h": 0x10000 - 1000,
	})
}

func TestShifts(t *testing.T) {
	r := runProgram(t, `
zp u8  a
zp u16 b
zp i8  c
zp i16 d
zp u8  e
zp i8  f
wram u8 x = 0x81
wram u16 y = 0x8001
wram i8 s = -64
wram i16 t = -1024
fn main() {
  a = x << 1
  b = y >> 3
  c = s >> 2
  d = t >> 4
  e = x >> 9
  f = s >> 9
  loop { wait_vblank() }
}
`, 3)
	r.expectVars(map[string]int{
		"a": (0x81 << 1) & 0xFF, "b": 0x8001 >> 3,
		"c": 0xF0,         // -64 >> 2 = -16
		"d": 0x10000 - 64, // -1024 >> 4 = -64
		"e": 0,
		"f": 0xFF, // -64 >> 9(符号は伸びる)= -1
	})
}

func TestControlFlow(t *testing.T) {
	r := runProgram(t, `
zp u16 sum
zp u8  i
zp u8  evens
zp u8  found
zp u16 w
fn main() {
  for i in 0..10 {
    sum += u16(i)
  }
  i = 0
  while i < 20 {
    i += 1
    if (i & 1) == 1 { continue }
    evens += 1
    if i == 12 { break }
  }
  loop {
    found += 1
    if found == 5 { break }
  }
  if sum == 45 && evens == 6 {
    w = 1
  } else if sum == 0 {
    w = 2
  } else {
    w = 3
  }
}
`, 3)
	r.expectVars(map[string]int{"sum": 45, "evens": 6, "found": 5, "w": 1, "i": 12})
}

func TestComparisons(t *testing.T) {
	// 符号なし・符号付き、定数・変数の両方で、すべての比較演算子を確かめる。
	r := runProgram(t, `
zp u8 ult
zp u8 ule
zp u8 ugt
zp u8 uge
zp u8 ueq
zp u8 une
zp u8 slt
zp u8 sle
zp u8 sgt
zp u8 sge
zp u8 slt_c
zp u8 sgt_c
zp u8 w16
wram u8  ua = 5
wram u8  ub = 200
wram i8  sa = -5
wram i8  sb = 100
wram u16 wa = 40000
wram u16 wb = 300
fn main() {
  if ua < ub  { ult = 1 }
  if ua <= ub { ule = 1 }
  if ub > ua  { ugt = 1 }
  if ub >= ua { uge = 1 }
  if ua == 5  { ueq = 1 }
  if ua != ub { une = 1 }
  if sa < sb  { slt = 1 }
  if sa <= sb { sle = 1 }
  if sb > sa  { sgt = 1 }
  if sb >= sa { sge = 1 }
  if sa < 0   { slt_c = 1 }
  if sa > -10 { sgt_c = 1 }
  if wa > wb  { w16 = 1 }
}
`, 3)
	r.expectVars(map[string]int{
		"ult": 1, "ule": 1, "ugt": 1, "uge": 1, "ueq": 1, "une": 1,
		"slt": 1, "sle": 1, "sgt": 1, "sge": 1, "slt_c": 1, "sgt_c": 1, "w16": 1,
	})
}

func TestComparisonsFalseCases(t *testing.T) {
	r := runProgram(t, `
zp u8 r0
zp u8 r1
zp u8 r2
zp u8 r3
zp u8 r4
zp u8 r5
zp u8 r6
zp u8 r7
wram u8  ua = 5
wram u8  ub = 5
wram i8  sa = -5
wram i8  sb = -5
fn main() {
  if ua < ub  { r0 = 1 }
  if ua > ub  { r1 = 1 }
  if ua <= ub { r2 = 1 }
  if ua >= ub { r3 = 1 }
  if sa < sb  { r4 = 1 }
  if sa > sb  { r5 = 1 }
  if sa <= sb { r6 = 1 }
  if sa != sb { r7 = 1 }
}
`, 3)
	r.expectVars(map[string]int{"r0": 0, "r1": 0, "r2": 1, "r3": 1, "r4": 0, "r5": 0, "r6": 1, "r7": 0})
}

func TestBooleanValuesAndLogic(t *testing.T) {
	r := runProgram(t, `
zp bool a
zp bool b
zp bool c
zp bool d
zp bool e
zp u8 n
wram u8 x = 3
wram u8 y = 9
fn main() {
  a = x < y
  b = x > y
  c = !b && a
  d = b || (x == 3 && y == 9)
  e = !(a || b)
  if a && !b { n += 1 }
  if b || !a { n += 10 }
  if a || b { n += 100 }
}
`, 3)
	r.expectVars(map[string]int{"a": 1, "b": 0, "c": 1, "d": 1, "e": 0, "n": 101})
}

func TestFunctionsAndArguments(t *testing.T) {
	r := runProgram(t, `
zp u16 r1
zp u8  r2
zp u16 r3
zp u16 r4
zp i16 r5

fn add(u16 a, u16 b) -> u16 {
  return a + b
}
fn low(u16 v) -> u8 {
  return u8(v)
}
fn max(u8 a, u8 b) -> u8 {
  if a > b { return a }
  return b
}
fn twice(u16 v) -> u16 {
  return add(v, v)
}
fn neg(i16 v) -> i16 {
  return -v
}

fn main() {
  r1 = add(1000, 234)
  r2 = low(0x1234)
  r3 = twice(add(10, 20))
  r4 = add(twice(5), add(1, 2))
  r2 += max(7, 9)
  r5 = neg(500)
}
`, 3)
	r.expectVars(map[string]int{"r1": 1234, "r2": 0x34 + 9, "r3": 60, "r4": 13, "r5": 0x10000 - 500})
}

func TestCasts(t *testing.T) {
	r := runProgram(t, `
zp u16 a
zp u16 b
zp i16 c
zp u8  d
zp u16 e
wram u8  x = 200
wram i8  y = -3
wram u16 z = 0x1234
fn main() {
  a = u16(x)
  b = u16(y)
  c = i16(y)
  d = u8(z)
  e = u16(x) + 100
}
`, 3)
	r.expectVars(map[string]int{"a": 200, "b": 0xFFFD, "c": 0xFFFD, "d": 0x34, "e": 300})
}

func TestVBlankHandlerAndWait(t *testing.T) {
	r := runProgram(t, `
zp u16 ticks
zp u8  seen
fn main() {
  loop {
    wait_vblank()
    seen += 1
  }
}
on vblank {
  ticks += 1
}
`, 10)
	ticks, seen := r.get("ticks"), r.get("seen")
	if ticks < 8 || ticks > 11 {
		t.Errorf("ticks = %d(起動後 10 フレーム)", ticks)
	}
	// main は wait_vblank で 1 フレームに 1 回だけ進む
	if seen < 8 || seen > ticks {
		t.Errorf("seen = %d, ticks = %d", seen, ticks)
	}
}

func TestNestedExpressionsUseTemps(t *testing.T) {
	r := runProgram(t, `
zp u16 a
zp u16 b
zp u8  c
wram u16 p = 100
wram u16 q = 20
wram u16 r = 3
fn id(u16 v) -> u16 { return v }
fn main() {
  a = (p + q) - (r + id(4))
  b = id(p) + id(q) + (id(r) - 1)
  if (p - q) > (r + 70) && id(q) == 20 { c = 1 }
}
`, 3)
	r.expectVars(map[string]int{"a": 113, "b": 122, "c": 1})
}

func TestUnsupportedFeaturesAreReported(t *testing.T) {
	cases := []struct{ name, src string }{
		{"rec", "rec fn f(u8 n) -> u8 { return n }\nfn main() { u8 a = f(1) }\n"},
		{"mul", "zp u8 a\nwram u8 b = 3\nfn main() { a = b * 2 }\n"},
		{"asm", "fn main() {\n asm { nop }\n}\n"},
		{"index", "wram u8[4] t\nzp u8 a\nfn main() { a = t[1] }\n"},
		{"dma", "use dma\nrom u8[] d = [1]\nfn main() { dma.oam(&d[0]) }\n"},
	}
	for _, c := range cases {
		f, _ := parser.ParseFile("main.blc", []byte(c.src))
		m := manifest.Default("test")
		info, errs := check.Check(map[string]*ast.File{"main": f}, check.Config{ROMBanks: 4})
		if len(errs) > 0 {
			t.Fatalf("%s: 型エラー %v", c.name, errs)
		}
		res, cerrs := Compile(info, m)
		if res != nil || len(cerrs) == 0 {
			t.Errorf("%s: 未対応なのにコンパイルが成功しました", c.name)
			continue
		}
		if msg := cerrs[0].Error(); !contains(msg, "コード生成が未対応です") {
			t.Errorf("%s: エラーメッセージ: %v", c.name, msg)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
