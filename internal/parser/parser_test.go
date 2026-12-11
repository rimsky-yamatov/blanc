package parser

import (
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/ast"
)

func parseOK(t *testing.T, src string) *ast.File {
	t.Helper()
	f, errs := ParseFile("test.blc", []byte(src))
	for _, e := range errs {
		t.Errorf("予期しないエラー: %v", e)
	}
	if len(errs) > 0 {
		t.FailNow()
	}
	return f
}

// exprOf は fn f() { x = <expr> } を解析して右辺を文字列化する。
func exprOf(t *testing.T, src string) string {
	t.Helper()
	f := parseOK(t, "fn f() {\n  x = "+src+"\n}\n")
	fn := f.Decls[0].(*ast.FuncDecl)
	return ast.ExprString(fn.Body.Stmts[0].(*ast.AssignStmt).RHS)
}

func TestPrecedence(t *testing.T) {
	cases := map[string]string{
		"a + b * c":           "(a + (b * c))",
		"a * b + c":           "((a * b) + c)",
		"a - b - c":           "((a - b) - c)",
		"a << 1 + b":          "(a << (1 + b))",
		"a < b == c > d":      "((a < b) == (c > d))",
		"a & b == c":          "(a & (b == c))",
		"a | b ^ c & d":       "(a | (b ^ (c & d)))",
		"a || b && c":         "(a || (b && c))",
		"-a * b":              "((-a) * b)",
		"!a && ~b":            "((!a) && (~b))",
		"*p + &x":             "((*p) + (&x))",
		"(a + b) * c":         "((a + b) * c)",
		"f(a, b)[i].x":        "f(a, b)[i].x",
		"u16(a) + u16(b)":     "(u16(a) + u16(b))",
		"far *u8(p)":          "far *u8(p)",
		"ppu.mode(0)":         "ppu.mode(0)",
		"'A' + 1":             "('A' + 1)",
		"[1, 2, 3]":           "[1, 2, 3]",
		"embed \"font.2bpp\"": "embed \"font.2bpp\"",
	}
	for src, want := range cases {
		if got := exprOf(t, src); got != want {
			t.Errorf("%s\n got:  %s\n want: %s", src, got, want)
		}
	}
}

func TestIntLiteralValues(t *testing.T) {
	f := parseOK(t, "const u16 A = 0x2100\nconst u8 B = 0b1010\nconst u24 C = 0xFFFFFF\n")
	want := []uint64{0x2100, 10, 0xFFFFFF}
	for i, w := range want {
		v := f.Decls[i].(*ast.ConstDecl).Value.(*ast.IntLit).Value
		if v != w {
			t.Errorf("%d: got %d want %d", i, v, w)
		}
	}
}

func TestTopLevelDeclarations(t *testing.T) {
	f := parseOK(t, `
use ppu, dma

const u8 SPEED = 2
reg u8 INIDISP @ 0x2100
zp u16 frame
wram u8[256] buf
wram far u8[0x4000] big
rom u8[] msg = "HELLO"

@bank(2)
rom u8[] level = embed "level1.bin"

struct Sprite {
  u8 x
  u8 y
}

on vblank { frame += 1 }
`)
	if len(f.Decls) != 10 {
		t.Fatalf("宣言の数: %d", len(f.Decls))
	}
	if u := f.Decls[0].(*ast.UseDecl); len(u.Names) != 2 || u.Names[1].Name != "dma" {
		t.Errorf("use: %+v", u)
	}
	places := []ast.Placement{ast.PlaceZP, ast.PlaceWRAM, ast.PlaceWRAMFar, ast.PlaceROM}
	for i, pl := range places {
		g := f.Decls[3+i].(*ast.GlobalVar)
		if g.Place != pl {
			t.Errorf("%s: 配置 %v, want %v", g.Name.Name, g.Place, pl)
		}
	}
	lv := f.Decls[7].(*ast.GlobalVar)
	if len(lv.Attrs) != 1 || lv.Attrs[0].Name != "bank" {
		t.Errorf("@bank が付いていません: %+v", lv.Attrs)
	}
	if ast.TypeString(lv.Type) != "u8[]" {
		t.Errorf("型: %s", ast.TypeString(lv.Type))
	}
	st := f.Decls[8].(*ast.StructDecl)
	if len(st.Fields) != 2 || st.Fields[1].Name.Name != "y" {
		t.Errorf("struct: %+v", st)
	}
	if h := f.Decls[9].(*ast.HandlerDecl); h.Event.Name != "vblank" {
		t.Errorf("on: %s", h.Event.Name)
	}
}

func TestFunctions(t *testing.T) {
	f := parseOK(t, `
fn add(u8 a, u8 b) -> u16 {
  return u16(a) + u16(b)
}

rec fn fib(u16 n) -> u16 {
  if n < 2 { return n }
  return fib(n - 1) + fib(n - 2)
}

@bank(3)
fn far_work(far *u8 src, u16 len) {
}
`)
	add := f.Decls[0].(*ast.FuncDecl)
	if add.Rec || len(add.Params) != 2 || ast.TypeString(add.Result) != "u16" {
		t.Errorf("add: %+v", add)
	}
	if fib := f.Decls[1].(*ast.FuncDecl); !fib.Rec {
		t.Error("fib に rec が付いていません")
	}
	fw := f.Decls[2].(*ast.FuncDecl)
	if fw.Result != nil || ast.TypeString(fw.Params[0].Type) != "far *u8" || len(fw.Attrs) != 1 {
		t.Errorf("far_work: %+v", fw)
	}
}

func TestLocalVarVersusExpression(t *testing.T) {
	f := parseOK(t, `
fn f() {
  u8 i = 0
  Sprite s
  u8[16] tmp
  Sprite[4] ss
  *u8 p = &buf[0]
  far *u8 q
  *p = 3
  arr[i] = 1
  arr[i].x = 2
  u16(a)
  s.x = 1
  i += 1
}
`)
	stmts := f.Decls[0].(*ast.FuncDecl).Body.Stmts
	wantVar := []bool{true, true, true, true, true, true, false, false, false, false, false, false}
	for i, w := range wantVar {
		_, isVar := stmts[i].(*ast.LocalVar)
		if isVar != w {
			t.Errorf("文 %d: LocalVar=%v, want %v (%T)", i, isVar, w, stmts[i])
		}
	}
	if as := stmts[11].(*ast.AssignStmt); as.Op.String() != "+=" {
		t.Errorf("複合代入: %v", as.Op)
	}
}

func TestControlFlow(t *testing.T) {
	f := parseOK(t, `
fn f() {
  if a {
    x = 1
  } else if b {
    x = 2
  }
  else {
    x = 3
  }
  while c { break }
  loop { continue }
  for i in 0..10 { }
  return
}
`)
	stmts := f.Decls[0].(*ast.FuncDecl).Body.Stmts
	ifs := stmts[0].(*ast.IfStmt)
	elif, ok := ifs.Else.(*ast.IfStmt)
	if !ok {
		t.Fatalf("else if になっていません: %T", ifs.Else)
	}
	if _, ok := elif.Else.(*ast.Block); !ok {
		t.Fatalf("次の行の else が読めていません: %T", elif.Else)
	}
	if _, ok := stmts[1].(*ast.WhileStmt); !ok {
		t.Errorf("while: %T", stmts[1])
	}
	fs := stmts[3].(*ast.ForStmt)
	if fs.Var.Name != "i" || ast.ExprString(fs.To) != "10" {
		t.Errorf("for: %+v", fs)
	}
	if r := stmts[4].(*ast.ReturnStmt); r.Value != nil {
		t.Error("値なしの return に値があります")
	}
}

func TestMultilineArguments(t *testing.T) {
	f := parseOK(t, `
rom u8[] table = [
  0, 1, 2,
  3, 4, 5,
]

fn f() {
  dma.vram(
    0x0000,
    &font,
  )
}
`)
	arr := f.Decls[0].(*ast.GlobalVar).Value.(*ast.ArrayLit)
	if len(arr.Elems) != 6 {
		t.Errorf("配列の要素数: %d", len(arr.Elems))
	}
	call := f.Decls[1].(*ast.FuncDecl).Body.Stmts[0].(*ast.ExprStmt).X.(*ast.CallExpr)
	if len(call.Args) != 2 {
		t.Errorf("引数の数: %d", len(call.Args))
	}
}

func TestAsmStatement(t *testing.T) {
	f := parseOK(t, "fn f() {\n  asm {\n    sep #$20\n  }\n  x = 1\n}\n")
	stmts := f.Decls[0].(*ast.FuncDecl).Body.Stmts
	a, ok := stmts[0].(*ast.AsmStmt)
	if !ok || !strings.Contains(a.Text, "sep #$20") {
		t.Fatalf("asm: %#v", stmts[0])
	}
	if len(stmts) != 2 {
		t.Errorf("asm の後の文が読めていません: %d", len(stmts))
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{"u8 x\n", "配置指定"},
		{"rom u8[] x\n", "初期値が必要"},
		{"@bank(1)\nzp u8 x\n", "関数と rom データ"},
		{"@bank(1)\nconst u8 A = 1\n", "関数と rom データ"},
		{"on reset { }\n", "不明な割り込み"},
		{"fn f() {\n  wram u8 x\n}\n", "配置指定"},
		{"fn f() {\n  fn g() { }\n}\n", "関数の中には書けません"},
		{"fn f() {\n  x = 1 2\n}\n", "余分な"},
		{"fn f() {\n  x = u16\n}\n", "キャスト"},
		{"const u8 A = 0x1000000\n", "大きすぎます"},
		{"fn f() {\n", "閉じられていません"},
		{"fn (u8 a) { }\n", "関数名"},
		{"zp u8 fn\n", "予約語"},
		{"fn f() { x = far u8(p) }\n", "far の後には *"},
	}
	for _, c := range cases {
		_, errs := ParseFile("e.blc", []byte(c.src))
		if len(errs) == 0 {
			t.Errorf("%q: エラーになりませんでした", c.src)
			continue
		}
		if !strings.Contains(errs[0].Error(), c.want) {
			t.Errorf("%q:\n got:  %v\n want: %q を含む", c.src, errs[0], c.want)
		}
	}
}

func TestErrorRecoveryReportsMultipleDecls(t *testing.T) {
	src := `
fn a() {
  x = = 1
}

zp u8 ok

fn b() {
  y = )
}

fn c() { }
`
	f, errs := ParseFile("r.blc", []byte(src))
	if len(errs) != 2 {
		t.Fatalf("エラー数: %d %v", len(errs), errs)
	}
	if !strings.Contains(errs[0].Error(), "r.blc:3:") || !strings.Contains(errs[1].Error(), "r.blc:9:") {
		t.Errorf("位置: %v", errs)
	}
	// エラーのない宣言は構文木に残る
	if len(f.Decls) != 2 {
		t.Errorf("残った宣言の数: %d", len(f.Decls))
	}
}
