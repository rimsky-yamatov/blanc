package lexer

import (
	"strings"
	"testing"

	"github.com/rimsky-yamatov/blanc/internal/token"
)

// kinds はトークン列を種類だけの列にする(末尾の EOF を除く)。
func kinds(t *testing.T, src string) []token.Kind {
	t.Helper()
	toks, errs := Tokenize("test.blc", []byte(src))
	for _, e := range errs {
		t.Fatalf("予期しないエラー: %v", e)
	}
	var ks []token.Kind
	for _, tk := range toks {
		if tk.Kind != token.EOF {
			ks = append(ks, tk.Kind)
		}
	}
	return ks
}

func expectKinds(t *testing.T, src string, want ...token.Kind) {
	t.Helper()
	got := kinds(t, src)
	if len(got) != len(want) {
		t.Fatalf("%q: トークン数が違います\n got:  %v\n want: %v", src, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%q: %d 番目が違います\n got:  %v\n want: %v", src, i, got, want)
		}
	}
}

func TestDeclaration(t *testing.T) {
	expectKinds(t, "zp u16 frame\n",
		token.ZP, token.TYPENAME, token.IDENT, token.NEWLINE)
}

func TestKeywordsAndTypes(t *testing.T) {
	expectKinds(t, "rec fn wram far rom reg const struct use on embed true false",
		token.REC, token.FN, token.WRAM, token.FAR, token.ROM, token.REG,
		token.CONST, token.STRUCT, token.USE, token.ON, token.EMBED,
		token.TRUE, token.FALSE, token.NEWLINE)
	expectKinds(t, "u8 i8 u16 i16 u24 bool fx8_8 Sprite",
		token.TYPENAME, token.TYPENAME, token.TYPENAME, token.TYPENAME,
		token.TYPENAME, token.TYPENAME, token.TYPENAME, token.IDENT, token.NEWLINE)
}

func TestNumbers(t *testing.T) {
	toks, errs := Tokenize("", []byte("10 0x1F 0b1010 1.5 0..128"))
	if len(errs) > 0 {
		t.Fatal(errs[0])
	}
	want := []struct {
		k   token.Kind
		lit string
	}{
		{token.INT, "10"}, {token.INT, "0x1F"}, {token.INT, "0b1010"},
		{token.FIXED, "1.5"}, {token.INT, "0"}, {token.DOTDOT, ".."}, {token.INT, "128"},
	}
	for i, w := range want {
		if toks[i].Kind != w.k || toks[i].Lit != w.lit {
			t.Errorf("%d: got %v %q, want %v %q", i, toks[i].Kind, toks[i].Lit, w.k, w.lit)
		}
	}
}

func TestOperatorsLongestMatch(t *testing.T) {
	expectKinds(t, "a <<= b >> c <= d && e -> f",
		token.IDENT, token.SHL_ASSIGN, token.IDENT, token.SHR, token.IDENT,
		token.LTE, token.IDENT, token.LAND, token.IDENT, token.ARROW, token.IDENT,
		token.NEWLINE)
}

func TestNewlineAfterBinaryOperatorContinues(t *testing.T) {
	expectKinds(t, "x = a +\n  b\n",
		token.IDENT, token.ASSIGN, token.IDENT, token.PLUS, token.IDENT, token.NEWLINE)
}

func TestNewlineInsideParensIgnored(t *testing.T) {
	expectKinds(t, "f(\n  a,\n  b\n)\n",
		token.IDENT, token.LPAREN, token.IDENT, token.COMMA, token.IDENT,
		token.RPAREN, token.NEWLINE)
}

func TestNewlineAfterBraceIgnored(t *testing.T) {
	expectKinds(t, "loop {\n  x\n}\n",
		token.LOOP, token.LBRACE, token.IDENT, token.NEWLINE, token.RBRACE, token.NEWLINE)
}

func TestConsecutiveNewlinesCollapse(t *testing.T) {
	expectKinds(t, "a\n\n\n// コメント\nb",
		token.IDENT, token.NEWLINE, token.IDENT, token.NEWLINE)
}

func TestBlockComment(t *testing.T) {
	expectKinds(t, "a /* 日本語の\nコメント */ b",
		token.IDENT, token.NEWLINE, token.IDENT, token.NEWLINE)
}

func TestStringAndCharEscapes(t *testing.T) {
	toks, errs := Tokenize("", []byte(`"A\n\"B\"\x41\0" 'Z' '\n' '\x7F'`))
	if len(errs) > 0 {
		t.Fatal(errs[0])
	}
	if toks[0].Kind != token.STRING || toks[0].Lit != "A\n\"B\"A\x00" {
		t.Errorf("文字列: %q", toks[0].Lit)
	}
	if toks[1].Lit != "Z" || toks[2].Lit != "\n" || toks[3].Lit != "\x7f" {
		t.Errorf("文字: %q %q %q", toks[1].Lit, toks[2].Lit, toks[3].Lit)
	}
}

func TestAsmBlockIsRaw(t *testing.T) {
	src := "fn f() {\n  asm {\n    sep #$20\n    lda #$0F ; コメント\n  }\n}\n"
	toks, errs := Tokenize("", []byte(src))
	if len(errs) > 0 {
		t.Fatal(errs[0])
	}
	var asm *token.Token
	for i := range toks {
		if toks[i].Kind == token.ASM {
			asm = &toks[i]
		}
	}
	if asm == nil {
		t.Fatal("ASM トークンがありません")
	}
	if !strings.Contains(asm.Lit, "sep #$20") || !strings.Contains(asm.Lit, "lda #$0F") {
		t.Errorf("asm 本文: %q", asm.Lit)
	}
	if asm.Pos.Line != 2 || asm.Pos.Col != 3 {
		t.Errorf("asm の位置: %v", asm.Pos)
	}
	// asm の後の } と改行が通常どおり読めていること
	last := toks[len(toks)-3]
	if last.Kind != token.RBRACE || last.Pos.Line != 6 {
		t.Errorf("asm 後のトークン: %v at %v", last, last.Pos)
	}
}

func TestPositions(t *testing.T) {
	toks, _ := Tokenize("main.blc", []byte("// 日本語\nzp u8  x"))
	x := toks[2]
	if x.Pos.Line != 2 || x.Pos.Col != 8 || x.Pos.File != "main.blc" {
		t.Errorf("位置: %v", x.Pos)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct{ src, want string }{
		{`"abc`, "閉じられていません"},
		{`'ab'`, "ちょうど 1 つ"},
		{`'あ'`, "1 バイト"},
		{`0x`, "16 進数"},
		{`12ab`, "不正な文字"},
		{`a $ b`, "不正な文字"},
		{`/* abc`, "閉じられていません"},
		{`asm x`, "{ が必要"},
		{`"\q"`, "不明なエスケープ"},
	}
	for _, c := range cases {
		_, errs := Tokenize("", []byte(c.src))
		if len(errs) == 0 {
			t.Errorf("%q: エラーになりませんでした", c.src)
			continue
		}
		if !strings.Contains(errs[0].Msg, c.want) {
			t.Errorf("%q: got %q, want contains %q", c.src, errs[0].Msg, c.want)
		}
	}
}
