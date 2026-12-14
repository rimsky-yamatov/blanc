package codegen

import (
	"fmt"
	"strings"
	"testing"
)

// 乗除算・変数シフトを、ROM の表の値で実行して、Go の計算と突き合わせる。
func TestMulDivShiftRuntime(t *testing.T) {
	as := []int{0, 1, 2, 3, 7, 10, 100, 255, 256, 1000, 12345, 32767, 32768, 40000, 65535}
	bs := []int{1, 2, 3, 5, 7, 10, 16, 100, 255, 256, 999, 4096, 32767, 32768, 65535}
	n := len(as)
	list := func(v []int) string {
		var p []string
		for _, x := range v {
			p = append(p, fmt.Sprint(x))
		}
		return strings.Join(p, ", ")
	}
	ia := []int{}
	ib := []int{}
	for _, a := range as {
		ia = append(ia, int(int16(uint16(a))))
	}
	for _, b := range bs {
		ib = append(ib, int(int16(uint16(b))))
	}
	_ = ia
	src := fmt.Sprintf(`
rom u16[] A = [%s]
rom u16[] B = [%s]
rom i16[] SA = [%s]
rom i16[] SB = [%s]
wram u16[%d] mul
wram u16[%d] div
wram u16[%d] mod
wram u16[%d] shl
wram u16[%d] shr
wram i16[%d] smul
wram i16[%d] sdiv
wram i16[%d] smod
wram i16[%d] sar
wram u8[%d] m8
wram u8[%d] d8
wram u8[%d] r8
wram u16 done
fn main() {
  u8 i
  for i in 0..%d {
    u16 a = A[i]
    u16 b = B[i]
    mul[i] = a * b
    div[i] = a / b
    mod[i] = a %% b
    shl[i] = a << u8(b & 31)
    shr[i] = a >> u8(b & 31)
    i16 sa = SA[i]
    i16 sb = SB[i]
    smul[i] = sa * sb
    sdiv[i] = sa / sb
    smod[i] = sa %% sb
    sar[i] = sa >> u8(b & 31)
    u8 x = u8(a)
    u8 y = u8(b)
    m8[i] = x * y
    d8[i] = x / y
    r8[i] = x %% y
  }
  done = 1
  loop { wait_vblank() }
}
`, list(as), list(bs[:n]), list(ia), list(ib), n, n, n, n, n, n, n, n, n, n, n, n, n)
	r := runProgram(t, src, 30)
	if r.get("done") != 1 {
		t.Fatal("終わっていません")
	}
	word := func(name string, i int) int { return r.get(name+"")&0 + wordAt(r, name, i, 2) }
	for i := 0; i < n; i++ {
		a, b := as[i], bs[i]
		sa, sb := ia[i], ib[i]
		chk := func(name string, got, want int, mask int) {
			if got&mask != want&mask {
				t.Errorf("%s[%d] (a=%d b=%d sa=%d sb=%d) = %d, want %d", name, i, a, b, sa, sb, got&mask, want&mask)
			}
		}
		chk("mul", word("mul", i), a*b, 0xFFFF)
		chk("div", word("div", i), a/b, 0xFFFF)
		chk("mod", word("mod", i), a%b, 0xFFFF)
		sh := b & 31
		shl, shr := 0, 0
		if sh < 16 {
			shl, shr = a<<uint(sh), a>>uint(sh)
		}
		chk("shl", word("shl", i), shl, 0xFFFF)
		chk("shr", word("shr", i), shr, 0xFFFF)
		chk("smul", word("smul", i), sa*sb, 0xFFFF)
		if sb != 0 {
			chk("sdiv", word("sdiv", i), sa/sb, 0xFFFF)
			chk("smod", word("smod", i), sa%sb, 0xFFFF)
		}
		if sh > 15 {
			sh = 15
		}
		chk("sar", word("sar", i), sa>>uint(sh), 0xFFFF)
		x, y := a&0xFF, b&0xFF
		chk("m8", wordAt(r, "m8", i, 1), x*y, 0xFF)
		if y != 0 {
			chk("d8", wordAt(r, "d8", i, 1), x/y, 0xFF)
			chk("r8", wordAt(r, "r8", i, 1), x%y, 0xFF)
		}
	}
}

// wordAt は配列変数 name の i 番目の要素(size バイト)。
func wordAt(r *ran, name string, i, size int) int {
	v := r.res.Vars[name]
	n := 0
	for k := size - 1; k >= 0; k-- {
		n = n<<8 | int(r.em.WRAM[v.Addr+i*size+k])
	}
	return n
}

func TestMulDivConstants(t *testing.T) {
	r := runProgram(t, `
wram u16 v = 1234
wram i16 s = -1234
wram u8 b = 200
wram u16 a1
wram u16 a2
wram u16 a3
wram u16 a4
wram u16 a5
wram i16 a6
wram i16 a7
wram u8 a8
wram u8 a9
wram u16 a10
fn main() {
  a1 = v * 8
  a2 = v / 16
  a3 = v %% 32
  a4 = v * 10
  a5 = v / 7
  a6 = s / 4
  a7 = s %% 100
  a8 = b * 3
  a9 = b / 7
  a10 = v %% 1000
  loop { wait_vblank() }
}
`[:0]+strings.ReplaceAll(`
wram u16 v = 1234
wram i16 s = -1234
wram u8 b = 200
wram u16 a1
wram u16 a2
wram u16 a3
wram u16 a4
wram u16 a5
wram i16 a6
wram i16 a7
wram u8 a8
wram u8 a9
wram u16 a10
fn main() {
  a1 = v * 8
  a2 = v / 16
  a3 = v %% 32
  a4 = v * 10
  a5 = v / 7
  a6 = s / 4
  a7 = s %% 100
  a8 = b * 3
  a9 = b / 7
  a10 = v %% 1000
  loop { wait_vblank() }
}
`, "%%", "%"), 3)
	r.expectVars(map[string]int{"a1": 9872, "a2": 77, "a3": 18, "a4": 12340, "a5": 176,
		"a6": 0xFFFF & -308, "a7": 0xFFFF & -34, "a8": (200 * 3) & 0xFF, "a9": 28, "a10": 234})
}
