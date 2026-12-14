package codegen

import "testing"

func TestArraysAndStructs(t *testing.T) {
	r := runProgram(t, `
struct P { u8 x
 u16 w
 i8 d }
struct Q { P a
 P[3] ps
 u8 tail }
wram u8[8] arr
zp u8[4] zarr
wram far u16[6] far16
wram P p
wram Q q
wram P[5] pa
wram u8 s1
wram u16 s2
wram u8 s3
wram u16 s4
wram i8 s5
wram u8 s6
wram u16 s7
wram u8 s8
wram u8 s9
rom u16[] TB = [100, 200, 300, 400]
fn main() {
  u8 i
  for i in 0..8 { arr[i] = i * 3 }
  for i in 0..4 { zarr[i] = arr[i + 2] }
  for i in 0..6 { far16[i] = u16(i) * 1000 }
  p.x = 7
  p.w = 0x1234
  p.d = -5
  q.a.w = 99
  q.tail = 42
  for i in 0..3 { q.ps[i].x = i + 10
   q.ps[i].w = u16(i) * 300 }
  for i in 0..5 { pa[i].x = i
   pa[i].w = TB[i & 3]
   pa[i].d = -1 }
  s1 = arr[5]
  s2 = far16[4] + far16[i - 3]
  s3 = zarr[3]
  s4 = pa[3].w + p.w
  s5 = p.d
  s6 = q.ps[2].x
  s7 = q.ps[1].w
  s8 = q.tail
  i = 2
  pa[i].x += 50
  s9 = pa[i].x
  loop { wait_vblank() }
}
`, 4)
	r.expectVars(map[string]int{"s1": 15, "s2": 4000 + 2000, "s3": 15, "s4": 400 + 0x1234,
		"s5": 0xFB, "s6": 12, "s7": 300, "s8": 42, "s9": 52})
	// 配列の中身
	for i := 0; i < 8; i++ {
		if got := wordAt(r, "arr", i, 1); got != i*3 {
			t.Errorf("arr[%d] = %d", i, got)
		}
	}
	for i := 0; i < 6; i++ {
		if got := wordAt(r, "far16", i, 2); got != i*1000 {
			t.Errorf("far16[%d] = %d", i, got)
		}
	}
}

func TestPointers(t *testing.T) {
	r := runProgram(t, `
struct P { u8 x
 u8 y
 u16 score }
wram P p1
wram P p2
wram u8[16] work
wram far u8[16] fwork
zp u8 zv
zp *u8 zp_ptr
rom u8[] greeting = "HEY"
wram u16 r1
wram u8 r2
wram u8 r3
wram u8 r4
wram u8 r5
wram u16 r6
wram u8 r7
wram u8 r8
wram u8 r9
fn swap(*u8 a, *u8 b) {
  u8 t = *a
  *a = *b
  *b = t
}
fn add_score(*P p, u16 pts) { p.score += pts }
fn fill(*u8 dst, u8 v, u16 n) {
  u16 i
  for i in 0..n { dst[i] = v }
}
fn copy_str(*u8 dst, far *u8 src) -> u16 {
  u16 i = 0
  while src[i] != 0 {
    dst[i] = src[i]
    i += 1
  }
  dst[i] = 0
  return i
}
fn ffill(far *u8 d, u8 v) { u8 i
 for i in 0..4 { d[i] = v + i } }
fn main() {
  p1.x = 10
  p2.x = 30
  swap(&p1.x, &p2.x)
  add_score(&p1, 100)
  add_score(&p1, 250)
  fill(&work[0], 'z', 8)
  r1 = copy_str(&work[2], &greeting[0])
  r2 = work[2]
  r3 = work[4]
  r4 = work[1]
  r5 = work[6]
  r6 = p1.score
  r7 = p1.x
  r8 = p2.x
  ffill(&fwork[3], 50)
  r9 = fwork[5]
  zv = 5
  zp_ptr = &zv
  *zp_ptr += 4
  *zp_ptr = *zp_ptr * 2
  loop { wait_vblank() }
}
`, 4)
	r.expectVars(map[string]int{"r1": 3, "r2": 'H', "r3": 'Y', "r4": 'z', "r5": 'z',
		"r6": 350, "r7": 30, "r8": 10, "r9": 52, "zv": 18})
}

func TestRecursion(t *testing.T) {
	r := runProgram(t, `
zp u16 moves
wram u16 f15
wram u16 g
wram u16 fa
wram u16 cnt
wram u8 b8
rec fn fib(u16 n) -> u16 {
  if n < 2 { return n }
  return fib(n - 1) + fib(n - 2)
}
rec fn gcd(u16 a, u16 b) -> u16 {
  if b == 0 { return a }
  return gcd(b, a % b)
}
rec fn hanoi(u8 n, u8 from, u8 to, u8 via) {
  if n == 0 { return }
  hanoi(n - 1, from, via, to)
  moves += 1
  hanoi(n - 1, via, to, from)
}
rec fn fact(u16 n) -> u16 {
  u16[3] tmp
  u16 k = n
  tmp[0] = n
  if k <= 1 { return 1 }
  tmp[1] = fact(k - 1)
  return tmp[1] * tmp[0]
}
rec fn sum8(u8 n) -> u8 {
  if n == 0 { return 0 }
  return n + sum8(n - 1)
}
on vblank { cnt += fib(6) }
fn main() {
  f15 = fib(15)
  g = gcd(1071, 1029)
  hanoi(8, 0, 2, 1)
  fa = fact(6)
  b8 = sum8(20)
  loop { wait_vblank() }
}
`, 30)
	r.expectVars(map[string]int{"f15": 610, "g": 21, "moves": 255, "fa": 720, "b8": 210})
	if r.get("cnt")%8 != 0 || r.get("cnt") == 0 {
		t.Errorf("on vblank の中の再帰: cnt = %d", r.get("cnt"))
	}
}
