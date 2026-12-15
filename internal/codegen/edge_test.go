package codegen

import "testing"

func TestEdgeCases(t *testing.T) {
	r := runProgram(t, `
struct Node { u8 v
 *Node next }
struct Grid { u8[4] row
 u16 total }
wram Node[4] nodes
wram *Node head
wram *u8 pp
wram u8 target
wram **u8 ppp
wram u16 r1
wram u16 r2
wram u16 r3
wram u16 r4
wram u16 r5
wram u16 r6
wram i16 r7
wram u8[3] r8
rec fn walk(*Node n, u8 k) -> u16 {
  if k == 0 { return 0 }
  return u16(n.v) + walk(n.next, k - 1)
}
rec fn local_arr(u8 n) -> u16 {
  u8[6] a
  Grid g
  u8 i
  for i in 0..6 { a[i] = i * n }
  g.total = 0
  for i in 0..4 { g.row[i] = a[i + 1] + a[n & 1] }
  *u8 q
  q = &a[2]
  g.total = u16(q[1]) + u16(g.row[3])
  if n > 0 { g.total += local_arr(n - 1) }
  return g.total
}
fn sgn(i8 x) -> i16 {
  i16[4] t
  t[0] = -300
  t[1] = 300
  t[2] = i16(x) * 100
  t[3] = t[2] / -7 + t[0] % 7
  return t[3]
}
fn main() {
  u8 i
  for i in 0..4 { nodes[i].v = (i + 1) * 10 }
  nodes[0].next = &nodes[1]
  nodes[1].next = &nodes[2]
  nodes[2].next = &nodes[3]
  head = &nodes[0]
  r1 = walk(head, 4)
  target = 77
  pp = &target
  ppp = &pp
  **ppp += 1
  r2 = u16(**ppp)
  r3 = local_arr(3)
  r4 = u16(head.next.next.v)
  head.next.next.v = 99
  r5 = u16(nodes[2].v)
  r7 = sgn(-5)
  r8[0] = 250
  r8[1] = 10
  r8[2] = r8[0] + r8[1] - 3
  r6 = u16(r8[2]) + u16(r8[0] >> 1)
  loop { wait_vblank() }
}
`, 10)
	// local_arr(n): a[i] = i*n; g.row[3] = a[4] + a[n&1]; q = &a[2] → total = a[3] + row[3] (+ 再帰)
	loc := func(n int) int {
		a := make([]int, 6)
		for i := range a {
			a[i] = (i * n) & 0xFF
		}
		row3 := (a[4] + a[n&1]) & 0xFF
		return (a[3] + row3) & 0xFFFF
	}
	want3 := 0
	for n := 3; n >= 0; n-- {
		want3 += loc(n)
	}
	sg := func() int {
		t2 := -500
		return t2/-7 + (-300 % 7)
	}()
	r.expectVars(map[string]int{"r1": 100, "r2": 78, "r3": want3 & 0xFFFF, "r4": 30, "r5": 99,
		"r7": sg & 0xFFFF, "r6": ((250 + 10 - 3) & 0xFF) + 125})
}
