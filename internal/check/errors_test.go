package check

import "testing"

// 型の規則:暗黙の変換はしない
func TestTypeRules(t *testing.T) {
	cases := []struct{ want, body string }{
		{"明示キャスト", "u8 a\n u16 b\n b = a"},
		{"両辺の型が違います", "u8 a\n u16 b\n u16 c = a + b"},
		{"両辺の型が違います", "u8 a\n i8 b\n bool c = a == b"},
		{"収まりません", "u8 a = 256"},
		{"収まりません", "i8 a = 128"},
		{"収まりません", "u8 a = -1"},
		{"符号なしの u8 には単項 -", "u8 a\n u8 b = -a"},
		{"bool にしてください", "u8 a\n if a { }"},
		{"bool にしてください", "u8 a = 1\n while a { }"},
		{"bool にしか使えません", "u8 a\n bool b = !a"},
		{"両辺は bool", "u8 a\n bool b = a && true"},
		{"小数 1.5 は整数型", "u8 a = 1.5"},
		{"fx8_8 の * は v0.1", "fx8_8 a\n fx8_8 b = a * a"},
		{"シフト量が変数", "u8 n\n u16 a = 1 << n"},
		{"~ を定数に使うとき", "u8 a = ~1"},
		{"0 で割って", "u8 a = 4 / 0"},
		{"整数にしか使えません", "fx8_8 a\n fx8_8 b = a & a"},
		{"丸ごと代入できません", "u8[4] a\n u8[4] b\n a = b"},
		{"丸ごと代入できません", "Foo a\n Foo b\n a = b"},
		{"ポインタだけ", "u8 a\n u8 b = *a"},
		{"アドレスを取れる", "u8 a = &(1 + 2)"},
		{"添字は u8 か u16", "u8[4] a\n i8 i\n a[i] = 1"},
		{"範囲外", "u8[4] a\n a[4] = 1"},
		{"添字を付けられません", "u8 a\n a[0] = 1"},
		{"フィールドがありません", "u8 a\n u8 b = a.x"},
		{"フィールド nope はありません", "Foo f\n f.nope = 1"},
		{"式の値が使われていません", "u8 a\n a + 1"},
		{"代入できない", "1 = 2"},
		{"値として使えません", "u8 a = nothing()"},
		{"関数は値として使えません", "u8 a = nothing"},
	}
	for _, c := range cases {
		mustFail(t, c.want, inMain("struct Foo {\n u8 x\n}\nfn nothing() { }", c.body))
	}
}

func TestCasts(t *testing.T) {
	ok := []string{
		"u8 a\n u16 b = u16(a)",
		"u16 a\n u8 b = u8(a)",
		"u8 a\n fx8_8 b = fx8_8(a)",
		"fx8_8 a\n i16 b = i16(a)",
		"wram_buf[0] = u8(300 - 100)",
		"*u8 p = &wram_buf[0]\n far *u8 q = far *u8(p)",
		"far *u8 q = far *u8(0x7E2000)",
		"*u8 p\n u16 a = u16(p)",
		"far *u8 q\n u24 a = u24(q)",
	}
	for _, body := range ok {
		mustPass(t, inMain("wram u8[4] wram_buf", body))
	}
	bad := []struct{ want, body string }{
		{"bool 型として使えません", "bool a = bool(1)"},
		{"キャストできません", "bool b = true\n u8 a = u8(b)"},
		{"キャストできません", "far *u8 q\n *u8 p = *u8(q)"},
		{"キャストできません", "*u8 p\n far *u16 q = far *u16(p)"},
		{"キャストできません", "u8[4] a\n u8 b = u8(a)"},
		{"収まりません", "u8 a = u8(300)"},
	}
	for _, c := range bad {
		mustFail(t, c.want, inMain("wram u8[4] wram_buf", c.body))
	}
}

func TestConstantFolding(t *testing.T) {
	info := mustPass(t, `
const u16 W = 32
const u16 H = 28
const u16 AREA = W * H
const u8 MASK = ~u8(0xF0)
const u8 WRAPPED = u8(200) + 100
const bool B = !(W > H)
const fx8_8 HALF = 0.5 + 0.25
const u8 SH = 3 << 2
wram u8[AREA] map
fn main() { }
`)
	m := info.Modules["main"].Scope
	check := func(name string, want int64) {
		t.Helper()
		if v := m[name].Value; v == nil || v.I != want {
			t.Errorf("%s = %v, want %d", name, v, want)
		}
	}
	check("AREA", 896)
	check("MASK", 0x0F)
	check("WRAPPED", 44) // 300 を u8 に切り詰める
	check("SH", 12)
	check("B", 0)
	if v := m["HALF"].Value; v == nil || v.AsFloat() != 0.75 {
		t.Errorf("HALF = %v", v)
	}
	if m["map"].Type.Size() != 896 {
		t.Errorf("map のサイズ: %d", m["map"].Type.Size())
	}
}

func TestUntypedConstantsAdaptToContext(t *testing.T) {
	mustPass(t, inMain("", `
u8 a = 200
u16 b = 60000
i16 c = -300
u16 d = b + 1
u8 e = a & 0x0F
fx8_8 f = 3
fx8_8 g = 0.5
bool h = a < 10 && b >= 1000
u16 i = u16(1) << 4
a += 1
a <<= 2
`))
}

func TestCallsAndReturns(t *testing.T) {
	prelude := `
fn two(u8 a, u16 b) -> u16 { return b }
fn none() { }
fn ptr(*u8 p) { }
wram u8 v
`
	mustPass(t, inMain(prelude, "u16 r = two(1, 2)\n none()\n ptr(&v)\n two(3, 4)"))
	bad := []struct{ want, body string }{
		{"引数は 2 個ですが、1 個", "two(1)"},
		{"明示キャスト", "u8 x\n two(1, x)"},
		{"収まりません", "two(300, 1)"},
		{"関数ではない", "u8 x\n x(1)"},
		{"戻り値のない関数", "u8 a = none()"},
		{"*u8 型", "ptr(1)"},
	}
	for _, c := range bad {
		mustFail(t, c.want, inMain(prelude, c.body))
	}
}

func TestReturnChecks(t *testing.T) {
	mustPass(t, "fn f(u8 a) -> u8 {\n if a == 0 { return 1 } else { return 2 }\n}\nfn g() -> u8 {\n loop { }\n}\nfn main() { }\n")
	mustPass(t, "fn f() -> u8 {\n loop {\n return 1\n }\n}\nfn main() { }\n")
	cases := []struct{ want, src string }{
		{"返さずに終わる", "fn f(u8 a) -> u8 {\n if a == 0 { return 1 }\n}\nfn main() { }\n"},
		{"返さずに終わる", "fn f() -> u8 {\n loop { break }\n}\nfn main() { }\n"},
		{"返さずに終わる", "fn f() -> u8 {\n while true { return 1 }\n}\nfn main() { }\n"},
		{"値を返す必要", "fn f() -> u8 {\n return\n}\nfn main() { }\n"},
		{"値を返さない関数", "fn f() {\n return 1\n}\nfn main() { }\n"},
		{"収まりません", "fn f() -> u8 {\n return 300\n}\nfn main() { }\n"},
		{"割り込みハンドラは値を返せません", "on vblank { return 1 }\nfn main() { }\n"},
		{"ループの中でしか", "fn main() {\n break\n}\n"},
		{"ループの中でしか", "fn main() {\n continue\n}\n"},
	}
	for _, c := range cases {
		mustFail(t, c.want, c.src)
	}
}

func TestForLoops(t *testing.T) {
	mustPass(t, inMain("wram u16 g", "u8 i\n for i in 0..255 { }\n for g in 0..1000 { }"))
	mustFail(t, "収まりません", inMain("", "u8 i\n for i in 0..256 { }"))
	mustFail(t, "整数型", inMain("", "bool b\n for b in 0..2 { }"))
	mustFail(t, "明示キャスト", inMain("", "u8 i\n u16 n\n for i in 0..n { }"))
	mustFail(t, "変数にしてください", inMain("const u8 K = 1", "for K in 0..2 { }"))
	mustFail(t, "見つかりません", inMain("", "for i in 0..2 { }"))
}

func TestScopes(t *testing.T) {
	mustPass(t, inMain("", "u8 a\n if a == 0 {\n u8 b = 1\n }\n if a == 1 {\n u8 b = 2\n }"))
	mustPass(t, inMain("wram u8 x", "u8 x\n x = 1")) // ローカルがグローバルを隠す
	mustFail(t, "既に宣言", inMain("", "u8 a\n u8 a"))
	mustFail(t, "既に宣言", "fn f(u8 a) {\n u8 a\n}\nfn main() { }\n")
	mustFail(t, "見つかりません", inMain("", "if true {\n u8 b = 1\n }\n b = 2"))
	mustFail(t, "既に宣言", "fn a() { }\nfn a() { }\nfn main() { }\n")
	mustFail(t, "組み込みの名前", "fn wait_vblank() { }\nfn main() { }\n")
}

func TestAssignmentTargets(t *testing.T) {
	prelude := "const u8 K = 1\nrom u8[] ROMDATA = \"AB\"\nrom u8 RV = 5\nwram u8 w\nfn f() -> u8 { return 1 }\n"
	mustFail(t, "代入できない", inMain(prelude, "K = 2"))
	mustFail(t, "書き換えられません", inMain(prelude, "ROMDATA[0] = 1"))
	mustFail(t, "書き換えられません", inMain(prelude, "RV = 1"))
	mustFail(t, "代入できない", inMain(prelude, "f() = 1"))
	mustPass(t, inMain(prelude, "w = RV\n w += K"))
	// far ポインタ経由なら型の上では書ける(rom を指していても v0.1 では検査しない)
	mustPass(t, inMain(prelude, "far *u8 q = &ROMDATA[0]\n *q = 1"))
}

func TestPointerKinds(t *testing.T) {
	prelude := "wram u8 near_v\nwram far u8[10] far_v\nrom u8[] r = \"x\"\nreg u8 R @ 0x2100\nzp u8 z\n"
	mustPass(t, inMain(prelude, "*u8 a = &near_v\n *u8 b = &z\n *u8 c = &R\n far *u8 d = &far_v[0]\n far *u8 e = &r[0]"))
	mustFail(t, "*u8 型", inMain(prelude, "*u8 a = &far_v[0]"))
	mustFail(t, "far *u8 型", inMain(prelude, "far *u8 a = &near_v"))
	mustFail(t, "far *u8 型", inMain(prelude, "far *u8 a = \"text\"\n *u8 b = \"text\""))
	mustPass(t, inMain(prelude, "far *u8 a = \"text\"\n u8 c = a[1]\n *u8 p = &near_v\n p[2] = 1"))
}

func TestStructs(t *testing.T) {
	prelude := "struct P {\n u8 x\n u16 s\n}\nstruct Node {\n u8 v\n *Node next\n}\nwram P p\nwram Node n\n"
	mustPass(t, inMain(prelude, "p.x = 1\n p.s += 2\n *P q = &p\n q.x = 3\n n.next = &n\n n.next.v = 1"))
	mustFail(t, "自分自身を値として含んで", "struct A {\n A a\n}\nfn main() { }\n")
	mustFail(t, "自分自身を値として含んで", "struct A {\n B b\n}\nstruct B {\n A a\n}\nfn main() { }\n")
	mustFail(t, "重複", "struct A {\n u8 x\n u8 x\n}\nfn main() { }\n")
	mustFail(t, "フィールドがありません", "struct A { }\nfn main() { }\n")
	mustFail(t, "型 Nope が見つかりません", "wram Nope x\nfn main() { }\n")
	mustFail(t, "型ではありません", "fn f() { }\nwram f x\nfn main() { }\n")
	mustFail(t, "引数にできません", "struct A {\n u8 x\n}\nfn f(A a) { }\nfn main() { }\n")
	mustFail(t, "戻り値にできません", "fn f() -> u8[4] { return 1 }\nfn main() { }\n")
}

func TestGlobalDeclarations(t *testing.T) {
	cases := []struct{ want, src string }{
		{"要素数を省略できる", "wram u8[] x\nfn main() { }\n"},
		{"要素数は 1〜65535", "wram u8[0] x\nfn main() { }\n"},
		{"整数の定数", "wram u8[n] x\nwram u8 n\nfn main() { }\n"},
		{"コンパイル時に決まる", "wram u8 a\nzp u8 b = a\nfn main() { }\n"},
		{"初期値を書けるのは", "wram u8[2] a = 1\nfn main() { }\n"},
		{"要素数は 2 ですが、初期値は 3", "rom u8[2] a = [1, 2, 3]\nfn main() { }\n"},
		{"要素数は 3 ですが、初期値は 6", "rom u8[3] a = \"hello\"\nfn main() { }\n"},
		{"文字列で初期化できるのは u8", "rom u16[] a = \"hi\"\nfn main() { }\n"},
		{"収まりません", "rom u8[] a = [1, 256]\nfn main() { }\n"},
		{"配列リテラルは rom", "fn main() {\n u8 a = [1]\n}\n"},
		{"embed は rom", "fn main() {\n u8 a = embed \"x\"\n}\n"},
		{"レジスタの型", "reg bool R @ 0x2100\nfn main() { }\n"},
		{"範囲(0x0000〜0xFFFF)外", "reg u8 R @ 0x10000\nfn main() { }\n"},
		{"定数の型は組み込み型", "const u8[2] K = 1\nfn main() { }\n"},
		{"循環", "const u8 A = B\nconst u8 B = A\nfn main() { }\n"},
		{"use したモジュールと同じ名前", "use ppu\nfn ppu() { }\nfn main() { }\n"},
		{"既に定義", "on vblank { }\non vblank { }\nfn main() { }\n"},
	}
	for _, c := range cases {
		mustFail(t, c.want, c.src)
	}
}

func TestConstOrderIndependent(t *testing.T) {
	info := mustPass(t, "const u16 B = A * 2\nconst u16 A = 21\nwram u8[B] buf\nfn main() { }\n")
	if info.Modules["main"].Scope["buf"].Type.Size() != 42 {
		t.Error("後ろで宣言された定数を使えていません")
	}
}

func TestBankAttributes(t *testing.T) {
	mustPass(t, "@bank(2)\nrom u8[] a = [1]\n@bank(3)\nfn f() { }\nfn main() { }\n")
	mustFail(t, "予約", "@bank(0)\nfn f() { }\nfn main() { }\n")
	mustFail(t, "範囲外", "@bank(4)\nfn f() { }\nfn main() { }\n")
	mustFail(t, "不明な属性", "@align(2)\nfn f() { }\nfn main() { }\n")
	mustFail(t, "重複", "@bank(1)\n@bank(2)\nfn f() { }\nfn main() { }\n")
	mustFail(t, "1 つ指定", "@bank()\nfn f() { }\nfn main() { }\n")
}
