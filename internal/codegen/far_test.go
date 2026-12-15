package codegen

import "testing"

func TestFarValuesEverywhere(t *testing.T) {
	r := runProgram(t, `
struct H { far *u8 p
 u8 tag }
wram far u8[8] big
wram H[3] hs
wram u24[4] ws
wram u8 r1
wram u8 r2
wram u8 r3
wram u16 r4
wram u16 r5
wram u16 calls
wram u8[4] cnt
wram u16[4] cnt16
rom u8[] DATA = [11, 22, 33, 44]

fn next() -> u8 {
  calls += 1
  return u8(calls & 1)
}
fn first(far *u8 p, u8 i) -> u8 { return p[i] }
fn sum2(far *u8 a, far *u8 b) -> u8 { return a[0] + b[1] }
rec fn rsum(far *u8 p, u8 n) -> u16 {
  if n == 0 { return 0 }
  return u16(p[0]) + rsum(far *u8(u24(p) + 1), n - 1)
}
rec fn rbank(u24 v, u8 k) -> u24 {
  if k == 0 { return v }
  return rbank(v + 0x10001, k - 1)
}
fn main() {
  u8 i
  for i in 0..8 { big[i] = i * 2 }
  u8 j = 2
  hs[j].p = &DATA[1]
  hs[1].p = &big[3]
  hs[1].tag = 9
  ws[j] = 0x123456
  ws[next()] = u24(&DATA[0])
  r1 = hs[j].p[0]
  r2 = hs[1].p[2]
  r3 = first(&big[0], first(&DATA[0], 0) - 8)
  r4 = u16(sum2(&DATA[0], &big[0]))
  r5 = rsum(&DATA[0], 4)
  ws[3] = rbank(0x100000, 3)
  cnt[next()] += 5
  cnt16[next() + 2] += 300
  cnt16[next() + 2] *= 3
  loop { wait_vblank() }
}
`, 6)
	r.expectVars(map[string]int{"r1": 22, "r2": 10, "r3": 6, "r4": 11 + 2, "r5": 11 + 22 + 33 + 44, "calls": 4})
	if got := wordAt(r, "ws", 2, 3); got != 0x123456 {
		t.Errorf("ws[2] = %#x", got)
	}
	if got := wordAt(r, "ws", 3, 3); got != 0x100000+3*0x10001 {
		t.Errorf("ws[3] = %#x", got)
	}
	// ws[next()]: 1 回目の next() = 1 → ws[1] = DATA の番地(バンク 0)
	if got := wordAt(r, "ws", 1, 3); got>>16 != 0 || got < 0x8000 {
		t.Errorf("ws[1] = %#x", got)
	}
	if got := wordAt(r, "cnt", 0, 1) + wordAt(r, "cnt", 1, 1); got != 5 {
		t.Errorf("cnt = %d(複合代入の左辺の関数は 1 回だけ呼ばれるはず)", got)
	}
	// next() は 1, 0, 1, 0 の順に返す(ws → cnt → +=300 → *=3)
	if a, b := wordAt(r, "cnt16", 3, 2), wordAt(r, "cnt16", 2, 2); a != 300 || b != 0 {
		t.Errorf("cnt16[3] = %d, cnt16[2] = %d", a, b)
	}
}
