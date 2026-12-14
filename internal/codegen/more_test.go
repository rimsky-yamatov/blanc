package codegen

import "testing"

func TestFixedAndCasts(t *testing.T) {
	r := runProgram(t, `
wram fx8_8 f = 1.5
wram fx8_8 g = -2.25
wram fx8_8 h
wram i16 i1
wram i16 i2
wram u8 u1
wram fx8_8 h2
wram fx8_8 h3
wram u24 w = 0x123456
wram u16 w16
wram u24 w2
wram i16 neg = -3
wram u24 w3
wram u8 lt
fn main() {
  h = f + g
  i1 = i16(g)
  i2 = i16(f) + 10
  u1 = u8(f + f + f)
  h2 = fx8_8(neg)
  h3 = fx8_8(u8(5)) + f
  w16 = u16(w)
  w2 = u24(w16)
  w3 = u24(neg)
  if g < f { lt = 1 }
  loop { wait_vblank() }
}
`, 3)
	r.expectVars(map[string]int{
		"h":   0xFF40, // 1.5 - 2.25 = -0.75
		"i1":  0xFFFD, // i16(-2.25) は床で -3(定数のキャストと同じ)
		"i2":  11,
		"u1":  4,
		"h2":  0xFD00,
		"h3":  0x0680,
		"w16": 0x3456,
		"w2":  0x3456,
		"w3":  0xFFFFFD,
		"lt":  1,
	})
}

// 割り込みが main の途中のポインタ参照(作業領域)を壊さないこと、rec 関数が main と割り込みの
// 両方から呼ばれても壊れないことを確かめる。
func TestInterruptKeepsScratch(t *testing.T) {
	r := runProgram(t, `
wram u8[32] buf
wram u8[32] buf2
wram u16 bad
wram u16 vb
rec fn sum(*u8 p, u8 n) -> u16 {
  if n == 0 { return 0 }
  return u16(p[0]) + sum(&p[1], n - 1)
}
on vblank {
  u16 t = sum(&buf2[0], 10)
  if t != 55 { bad += 1 }
  vb += 1
}
fn addrev(*u8 d, *u8 s) {
  u8 i
  for i in 0..32 { d[i] = s[31 - i] + s[i] }
}
fn main() {
  u8 i
  for i in 0..32 { buf2[i] = i + 1 }
  loop {
    addrev(&buf[0], &buf2[0])
    for i in 0..32 { if buf[i] != 33 { bad += 1 } }
    wait_vblank()
  }
}
`, 40)
	if r.get("bad") != 0 {
		t.Errorf("bad = %d", r.get("bad"))
	}
	if r.get("vb") < 20 {
		t.Errorf("vb = %d", r.get("vb"))
	}
}
