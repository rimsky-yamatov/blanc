package codegen

import (
	"fmt"
	"strings"
	"testing"
)

func TestU24Arithmetic(t *testing.T) {
	as := []int{0, 1, 5, 255, 256, 65535, 65536, 0x123456, 0x7FFFFF, 0x800000, 0xFFFFFF, 1000000, 0xABCDEF}
	bs := []int{1, 3, 7, 16, 255, 257, 65535, 65537, 0x100000, 0xFFFFFF, 999, 123456, 0x800001}
	n := len(as)
	list := func(v []int) string {
		var p []string
		for _, x := range v {
			p = append(p, fmt.Sprint(x))
		}
		return strings.Join(p, ", ")
	}
	src := fmt.Sprintf(`
rom u24[] A = [%s]
rom u24[] B = [%s]
wram u24[%d] add
wram u24[%d] sub
wram u24[%d] mul
wram u24[%d] div
wram u24[%d] mod
wram u24[%d] and
wram u24[%d] or
wram u24[%d] xor
wram u24[%d] shl
wram u24[%d] shr
wram u24[%d] not
wram u8[%d] lt
wram u8[%d] eq
wram u8[%d] ge
wram u16 done
fn main() {
  u8 i
  for i in 0..%d {
    u24 a = A[i]
    u24 b = B[i]
    add[i] = a + b
    sub[i] = a - b
    mul[i] = a * b
    div[i] = a / b
    mod[i] = a %% b
    and[i] = a & b
    or[i] = a | b
    xor[i] = a ^ b
    shl[i] = a << u8(i)
    shr[i] = a >> u8(i + 5)
    not[i] = ~a
    if a < b { lt[i] = 1 }
    if a == b { eq[i] = 1 }
    if a >= b { ge[i] = 1 }
  }
  done = 1
  loop { wait_vblank() }
}
`, list(as), list(bs), n, n, n, n, n, n, n, n, n, n, n, n, n, n, n)
	r := runProgram(t, src, 40)
	if r.get("done") != 1 {
		t.Fatal("終わっていません")
	}
	const m = 0xFFFFFF
	for i := 0; i < n; i++ {
		a, b := as[i], bs[i]
		chk := func(name string, want int) {
			if got := wordAt(r, name, i, 3); got != want&m {
				t.Errorf("%s[%d] (a=%#x b=%#x) = %#x, want %#x", name, i, a, b, got, want&m)
			}
		}
		b2i := func(c bool) int {
			if c {
				return 1
			}
			return 0
		}
		chk("add", a+b)
		chk("sub", a-b)
		chk("mul", a*b)
		chk("div", a/b)
		chk("mod", a%b)
		chk("and", a&b)
		chk("or", a|b)
		chk("xor", a^b)
		chk("shl", a<<uint(i))
		chk("shr", a>>uint(i+5))
		chk("not", ^a)
		if got := wordAt(r, "lt", i, 1); got != b2i(a < b) {
			t.Errorf("lt[%d] = %d", i, got)
		}
		if got := wordAt(r, "eq", i, 1); got != b2i(a == b) {
			t.Errorf("eq[%d] = %d", i, got)
		}
		if got := wordAt(r, "ge", i, 1); got != b2i(a >= b) {
			t.Errorf("ge[%d] = %d", i, got)
		}
	}
}
