package codegen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/ast"
	"github.com/rimsky-yamatov/blanc/internal/check"
	"github.com/rimsky-yamatov/blanc/internal/manifest"
	"github.com/rimsky-yamatov/blanc/internal/parser"
)

// `場所 op= 値` を、場所の計算を 1 回だけにして読み書きする最適化(rmwDirect)の確かめ。
func TestCompoundAssignOnLocations(t *testing.T) {
	r := runProgram(t, `
struct S { u8 a
 u16 b
 i16 c }
wram u8[8] ba
wram u16[8] wa
wram i16[4] ia
wram S[4] ss
wram far u8[8] fa
zp u8[4] za
wram u8 k = 3
wram u16 kw = 1000
wram i16 ki = -5
wram u8 mask = 0x0F
fn bump(*S p, u16 n) {
  p.b += n
  p.c -= 7
  p.a |= 0x80
}
rec fn rbump(u8 n) -> u16 {
  u16[4] loc
  u8 i
  for i in 0..4 { loc[i] = 100 }
  loc[n & 3] += 23
  loc[(n + 1) & 3] -= 1
  return loc[n & 3] + loc[(n + 1) & 3]
}
fn main() {
  u8 i
  for i in 0..8 {
    ba[i] = 10
    wa[i] = 1000
    fa[i] = 0xF0
  }
  ba[2] += 5
  ba[k] += k
  ba[i - 7] -= 3
  ba[5] &= mask
  ba[6] |= 0x40
  ba[7] ^= 0xFF
  wa[1] += kw
  wa[k] -= 1
  wa[7] ^= kw
  ia[2] = 10
  ia[2] += ki
  ia[1] -= ki
  ss[2].b = 5
  ss[2].b += kw
  ss[1].a = 1
  ss[1].a |= 6
  ss[k].c = 100
  ss[k].c += ki
  bump(&ss[2], 50)
  fa[1] &= mask
  fa[k] |= 3
  za[1] = 7
  za[1] += k
  za[k] ^= 0x55
}
`, 4)
	get := func(name string, i, size int) int { return wordAt(r, name, i, size) }
	checks := []struct {
		name       string
		i, size, w int
	}{
		{"ba", 2, 1, 15}, {"ba", 3, 1, 13},
		{"ba", 5, 1, 10 & 0x0F}, {"ba", 6, 1, 10 | 0x40}, {"ba", 7, 1, 10 ^ 0xFF},
		{"wa", 1, 2, 2000}, {"wa", 3, 2, 999}, {"wa", 7, 2, 1000 ^ 1000},
		{"ia", 2, 2, 5 & 0xFFFF}, {"ia", 1, 2, 5},
	}
	for _, c := range checks {
		if got := get(c.name, c.i, c.size); got != c.w {
			t.Errorf("%s[%d] = %d, want %d", c.name, c.i, got, c.w)
		}
	}
	if got := get("ba", 1, 1); got != 7 { // ba[i - 7] は i = 8 のとき ba[1]
		t.Errorf("ba[1] = %d, want 7", got)
	}
	// 構造体 S は 5 バイト(a は +0、b は +1、c は +3 にパックされる)
	field := func(idx, off, size int) int {
		v := r.res.Vars["ss"]
		n := 0
		for k := size - 1; k >= 0; k-- {
			n = n<<8 | int(r.em.WRAM[v.Addr+idx*5+off+k])
		}
		return n
	}
	if got := field(2, 1, 2); got != 5+1000+50 {
		t.Errorf("ss[2].b = %d, want 1055", got)
	}
	if got := field(2, 0, 1); got != 0x80 {
		t.Errorf("ss[2].a = %#x, want 0x80", got)
	}
	if got := field(2, 3, 2); got != (0-7)&0xFFFF {
		t.Errorf("ss[2].c = %#x, want -7", got)
	}
	if got := field(1, 0, 1); got != 7 {
		t.Errorf("ss[1].a = %d, want 7", got)
	}
	if got := field(3, 3, 2); got != 95 {
		t.Errorf("ss[3].c = %d, want 95", got)
	}
	if got := get("fa", 1, 1); got != 0xF0&0x0F {
		t.Errorf("fa[1] = %#x", got)
	}
	if got := get("fa", 3, 1); got != 0xF3 {
		t.Errorf("fa[3] = %#x", got)
	}
	if got := get("za", 1, 1); got != 10 {
		t.Errorf("za[1] = %d", got)
	}
	if got := get("za", 3, 1); got != 0x55 {
		t.Errorf("za[3] = %#x", got)
	}
}

func TestCompoundAssignInRecursiveFunction(t *testing.T) {
	r := runProgram(t, `
wram u16 out
rec fn rbump(u8 n) -> u16 {
  u16[4] loc
  u8 i
  for i in 0..4 { loc[i] = 100 }
  loc[n & 3] += 23
  loc[(n + 1) & 3] -= 1
  if n > 0 { loc[2] += rbump(n - 1) }
  return loc[n & 3] + loc[(n + 1) & 3] + loc[2]
}
fn main() { out = rbump(2) }
`, 4)
	// rbump(0): loc = [123, 99, 100, 100] → 123 + 99 + 100 = 322
	// rbump(1): loc = [100, 123, 99, 100]、loc[2] += 322 → 421 → 123 + 421 + 421 = 965
	// rbump(2): loc = [100, 100, 123, 99]、loc[2] += 965 → 1088 → 1088 + 99 + 1088 = 2275
	r.expectVars(map[string]int{"out": 2275})
}

// 定数のシフト(特に 8 ビット以上は XBA を使う)
func TestConstantShifts(t *testing.T) {
	r := runProgram(t, `
wram u16 v = 0xABCD
wram u16 r0
wram u16 r1
wram u16 r2
wram u16 r3
wram u16 r4
wram u16 r5
wram u16 r6
wram u16 r7
wram i16 s = -1234
wram i16 r8
wram i16 r9
wram u8 b = 0xB7
wram u8 r10
wram u8 r11
fn main() {
  r0 = v >> 8
  r1 = v << 8
  r2 = v >> 9
  r3 = v << 12
  r4 = v >> 15
  r5 = v << 15
  r6 = v >> 11
  r7 = v << 9
  r8 = s >> 8
  r9 = s << 8
  r10 = b >> 4
  r11 = b << 3
}
`, 3)
	var v uint16 = 0xABCD
	var b uint8 = 0xB7
	s := int16(-1234)
	r.expectVars(map[string]int{
		"r0": int(v >> 8), "r1": int(v << 8), "r2": int(v >> 9), "r3": int(v << 12),
		"r4": int(v >> 15), "r5": int(v << 15), "r6": int(v >> 11), "r7": int(v << 9),
		"r8": int(uint16(s >> 8)), "r9": int(uint16(s << 8)), "r10": int(b >> 4), "r11": int(b << 3 & 0xFF),
	})
}

// 分岐の緩和:近い分岐は短い形になり、遠い分岐は長い形のまま。どちらも正しく動く。
func TestBranchRelaxation(t *testing.T) {
	var big strings.Builder
	for i := 0; i < 90; i++ { // 長い本体:1 文が数十バイトになるので、先頭の分岐は ±127 バイトを超える
		fmt.Fprintf(&big, "    acc += u16(a[%d]) * 3 + u16(c) %% 7\n", i%8)
	}
	src := fmt.Sprintf(`
wram u8[8] a
wram u16 acc
wram u16 near
wram u16 farv
fn main() {
  u8 c = 5
  u8 i
  for i in 0..8 { a[i] = i + 1 }
  if c == 5 { near += 1 }
  if c != 5 { near += 100 }
  if c == 5 {
%s
    farv = acc
  }
  if c == 6 {
%s
    farv = 0xFFFF
  }
  loop { wait_vblank() }
}
`, big.String(), big.String())
	r := runProgram(t, src, 3)
	want := 0
	for i := 0; i < 90; i++ {
		want += (i%8+1)*3 + 5%7
	}
	r.expectVars(map[string]int{"near": 1, "farv": want & 0xFFFF})
}

// 近い分岐は短い形(2 バイト)になり、遠い分岐は長い形(BRL)のまま残る。
func TestBranchRelaxationShrinksNearBranches(t *testing.T) {
	src := "wram u8 x\nfn main() {\n  u8 i\n  for i in 0..10 { if i == 3 { x += 1 } }\n  loop { wait_vblank() }\n}\n"
	f, _ := parser.ParseFile("main.blc", []byte(src))
	info, errs := check.Check(map[string]*ast.File{"main": f}, check.Config{ROMBanks: 4})
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	m := manifest.Default("test")
	res, cerrs := Compile(info, m, WithListing())
	if len(cerrs) > 0 {
		t.Fatal(cerrs)
	}
	i := strings.Index(res.Listing, "fn_main_main:")
	if i < 0 {
		t.Fatalf("main の一覧がありません:\n%s", res.Listing)
	}
	fn := res.Listing[i:]
	if j := strings.Index(fn, "\nrt_"); j >= 0 {
		fn = fn[:j]
	}
	if strings.Contains(fn, "BRL") {
		t.Errorf("近い分岐が長い形のまま:\n%s", fn)
	}
}
